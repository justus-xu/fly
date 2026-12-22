package app

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/doctor"
	"fly/internal/sub"
)

// App 聚合运行时状态，供 CLI 与管理 API 共用。
type App struct {
	Dir string
	Cfg *config.Config

	refreshMu         sync.Mutex
	mu                sync.Mutex
	Info              *sub.Info
	Nodes             int
	Skipped           int
	LastErr           string
	cacheBody         []byte
	cfgBytes          []byte
	resourcesPrepared bool
	resourceRefresh   bool
	DownloadRoute     string
	generation        uint64
	starting          bool                 // 订阅尚未加载完成（控制台已可访问，代理未就绪）
	profileErr        map[string]string    // 最近一次后台刷新失败的订阅，按 id
	profileInfo       map[string]*sub.Info // 各订阅最近一次接受的内容记录
	lastAttempt       map[string]time.Time // 非当前订阅最近一次后台刷新的时间
	proxies           []map[string]any     // 当前配置保留的节点
	routing           core.Routing         // 当前配置采用的规则、分组与解析设置
	env               []string             // 进程启动时的环境，供环境检查使用
}

func (a *App) SetStarting(b bool) {
	a.mu.Lock()
	a.starting = b
	a.mu.Unlock()
}

func (a *App) Starting() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.starting
}

func New() (*App, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".fly")
	if custom := os.Getenv("FLY_HOME"); custom != "" {
		if !filepath.IsAbs(custom) {
			return nil, fmt.Errorf("FLY_HOME 须为绝对路径")
		}
		dir = filepath.Clean(custom)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	return &App{Dir: dir, Cfg: cfg, env: os.Environ()}, nil
}

// DoctorSystem describes the surroundings of this process for the environment
// checks: the environment it started in, the nodes' hostnames and, when fly is
// not the one holding them, the ports that should be free.
func (a *App) DoctorSystem(ports ...int) doctor.System {
	a.mu.Lock()
	env, hosts := a.env, nodeHosts(a.proxies)
	a.mu.Unlock()
	system := doctor.LocalSystem(env)
	system.ProxyPort = a.ConfigSnapshot().MixedPort
	system.NodeHosts, system.Ports = hosts, ports
	return system
}

// nodeHosts lists the hostnames the nodes are reached by, IPs left out.
func nodeHosts(proxies []map[string]any) []string {
	var hosts []string
	seen := map[string]bool{}
	for _, p := range proxies {
		server, _ := p["server"].(string)
		if server == "" || seen[server] {
			continue
		}
		if _, err := netip.ParseAddr(server); err == nil {
			continue
		}
		seen[server] = true
		hosts = append(hosts, server)
	}
	return hosts
}

func (a *App) ConfigSnapshot() config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Cfg.Clone()
}

// Active returns the running profile, or a zero Profile before any subscription exists.
func (a *App) Active() config.Profile { return a.ConfigSnapshot().Active() }

// nextConfig returns an editable copy of the configuration for one transaction.
func (a *App) nextConfig() *config.Config {
	cfg := a.ConfigSnapshot()
	return &cfg
}
func (a *App) HasSubscription() bool {
	return a.ConfigSnapshot().Current != ""
}
func (a *App) Generation() uint64 { a.mu.Lock(); defer a.mu.Unlock(); return a.generation }
func (a *App) SourceStatus() (bool, string) {
	cfg := a.ConfigSnapshot()
	a.mu.Lock()
	defer a.mu.Unlock()
	return cfg.Active().Imported, a.DownloadRoute
}

// ProfileErrors reports the last failed background refresh per profile id.
func (a *App) ProfileErrors() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]string{}
	for id, err := range a.profileErr {
		out[id] = err
	}
	return out
}
func (a *App) setProfileErr(id, message string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.profileErr == nil {
		a.profileErr = map[string]string{}
	}
	if message == "" {
		delete(a.profileErr, id)
		return
	}
	a.profileErr[id] = message
}

func (a *App) fetchOptions() sub.FetchOptions { return optionsFor(a.Active()) }
func (a *App) sourceKey() string              { return a.Active().Source() }

// LoadSubscription prepares a candidate. Cache fallback is only for its accepted source.
func (a *App) LoadSubscription() error {
	if !a.HasSubscription() {
		return fmt.Errorf("请先在管理网页填写订阅地址或导入订阅文件")
	}
	if a.Active().Imported {
		return a.loadFromCache()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	body, info, route, err := sub.FetchWithOptions(ctx, a.Active().URL, a.fetchOptions())
	if err == nil {
		body, err = sub.ExpandProviders(ctx, body, a.fetchOptions())
	}
	if err == nil {
		err = a.prepare(body, info)
		a.DownloadRoute = route
		a.resourceRefresh = true
	}
	if err == nil {
		return nil
	}
	a.setLastErr(sub.Redact(err.Error()))
	if cacheErr := a.loadFromCache(); cacheErr != nil {
		return fmt.Errorf("%s（此订阅无可用缓存）", sub.Redact(err.Error()))
	}
	return nil
}
func (a *App) prepare(body []byte, info *sub.Info) error {
	if len(body) > sub.MaxBody {
		return fmt.Errorf("订阅文件超过 8 MiB")
	}
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		return fmt.Errorf("收到的是网页而非订阅，请复制服务商提供的 Clash/Mihomo 订阅链接")
	}
	proxies, rules, skipped, err := parseBody(body)
	if err != nil {
		return err
	}
	if err = a.applyResult(proxies, rules, skipped, info); err != nil {
		return err
	}
	a.cacheBody = body
	return nil
}

func parseBody(body []byte) (proxies []map[string]any, rules core.Routing, skipped int, err error) {
	parsed, err := sub.ParseSubscription(body)
	if err != nil {
		return nil, core.Routing{}, 0, err
	}
	if parsed == nil {
		// Not a configuration: a list of sharing links, plain or base64 encoded.
		links, _, _ := sub.BodyToLinks(body)
		proxies, skipped = sub.ParseLinks(links)
	} else {
		proxies = sub.FilterProxies(parsed.Proxies)
		skipped = len(parsed.Proxies) - len(proxies)
		if rules, err = adoptRouting(parsed, proxies); err != nil {
			return nil, core.Routing{}, 0, err
		}
	}
	if len(proxies) > 2000 {
		return nil, core.Routing{}, 0, fmt.Errorf("最多支持 2000 个节点，请精简订阅")
	}
	if len(proxies) == 0 {
		return nil, core.Routing{}, 0, fmt.Errorf("没有受支持的有效节点：请使用含 proxies 的 Clash/Mihomo YAML，或 SS/VLESS/VMess/Trojan/Hysteria2 分享链接列表；不要填写服务商登录页")
	}
	return proxies, rules, skipped, nil
}

// adoptRouting takes the rules, groups and resolution settings of a configuration.
// A rule keeps its target when it names a kept node, a built-in policy or one of
// the subscription's groups; anything else goes to fly's own selection.
func adoptRouting(parsed *sub.Subscription, proxies []map[string]any) (core.Routing, error) {
	names := make([]string, 0, len(proxies))
	nodes := map[string]bool{}
	for _, p := range proxies {
		name := p["name"].(string)
		names = append(names, name)
		nodes[name] = true
	}
	groups, err := sub.ResolveGroups(parsed.Groups, names, []string{core.GroupProxy, core.GroupAuto}, parsed.Rules)
	if err != nil {
		return core.Routing{}, err
	}
	resolve := func(target string) (string, bool) { return groups.Target(target, nodes) }
	routing := core.Routing{
		Rules:     sub.AdoptRules(parsed.Rules, resolve, core.GroupProxy, true),
		Providers: parsed.Providers,
		Groups:    groups.List,
		Report:    core.Report{Ignored: parsed.Ignored, Groups: len(groups.List)},
	}
	if groups.Selectable {
		routing.Hook = groups.Main
	}
	for name, list := range parsed.SubRules {
		for i, line := range list {
			if !completeRule(line) {
				return core.Routing{}, fmt.Errorf("订阅子规则 %s 第 %d 条格式不完整，请修正规则源", name, i+1)
			}
		}
		if routing.SubRules == nil {
			routing.SubRules = map[string][]string{}
		}
		routing.SubRules[name] = sub.AdoptRules(list, resolve, core.GroupProxy, false)
	}
	for i, line := range parsed.Rules {
		if !completeRule(line) {
			return core.Routing{}, fmt.Errorf("订阅第 %d 条分流规则格式不完整，请修正规则源", i+1)
		}
	}
	// A server routed through a proxy may only name one the configuration kept.
	dns, notes := sub.SanitizeDNS(parsed.DNS, func(name string) bool {
		_, ok := resolve(name)
		return ok
	})
	routing.DNS, routing.Hosts = dns, parsed.Hosts
	routing.Report.Ignored = append(routing.Report.Ignored, notes...)
	sort.Strings(routing.Report.Ignored)
	return routing, nil
}

// completeRule reports whether a rule line carries a target.
func completeRule(line string) bool {
	parts := strings.Split(line, ",")
	return len(parts) >= 3 || len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH")
}

func (a *App) loadFromCache() error {
	body, info, ok := sub.LoadSourceCache(a.Dir, a.sourceKey())
	if !ok && !a.Active().Imported {
		// One-time compatibility path: only a cold start of the accepted URL may migrate legacy data.
		if !sub.HasSourceCaches(a.Dir) {
			body, info, ok = sub.LoadCache(a.Dir)
		}
	}
	if !ok {
		return fmt.Errorf("此订阅无可用缓存")
	}
	if err := a.prepare(body, info); err != nil {
		return fmt.Errorf("缓存无效：%w", err)
	}
	a.resourceRefresh = false
	a.DownloadRoute = "本地文件"
	if !a.Active().Imported {
		a.DownloadRoute = "缓存"
	}
	if info.LegacyCache {
		a.DownloadRoute = "旧缓存（来源未核实）"
		a.setLastErr(a.LastErr + "；升级前旧缓存未记录来源，请联网更新订阅后确认节点")
	}
	return nil
}

func (a *App) applyResult(proxies []map[string]any, rules core.Routing, skipped int, info *sub.Info) error {
	cfgBytes, err := a.buildConfig(proxies, rules)
	if err != nil {
		return err
	}
	if info != nil {
		info.Nodes, info.Skipped = len(proxies), skipped
		info.Ignored, info.Groups, info.DNS = rules.Report.Ignored, rules.Report.Groups, rules.DNS != nil
	}
	a.mu.Lock()
	a.Info = info
	a.Nodes = len(proxies)
	a.Skipped = skipped
	a.cfgBytes = cfgBytes
	a.proxies, a.routing = proxies, rules
	a.mu.Unlock()
	return nil
}

// buildConfig renders the running configuration for a set of nodes and routing.
func (a *App) buildConfig(proxies []map[string]any, routing core.Routing) ([]byte, error) {
	overrides, err := config.LoadRules(a.Dir)
	if err != nil {
		return nil, err
	}
	return core.BuildConfig(proxies, routing, core.Options{
		UserRules: config.RuleLines(overrides, core.GroupProxy),
		MixedPort: a.Cfg.MixedPort,
	})
}

// StartCore activates a prepared candidate. Persistence belongs to the transaction below.
func (a *App) StartCore() error {
	a.mu.Lock()
	data := a.cfgBytes
	a.mu.Unlock()
	if len(data) == 0 {
		return fmt.Errorf("尚未加载订阅")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if !a.resourcesPrepared {
		if err := a.prepareRuleResources(ctx); err != nil {
			return err
		}
	}
	a.mu.Lock()
	data = a.cfgBytes // preparation binds immutable rule snapshot paths.
	routing := a.routing
	a.mu.Unlock()
	err := core.Start(data)
	if err != nil && (routing.DNS != nil || routing.Hosts != nil) {
		// The subscription's resolution settings do not load in this core. The nodes
		// stay usable without them, and the console keeps saying they were left out.
		if plain, buildErr := a.withoutResolution(routing); buildErr == nil {
			if retryErr := core.Start(plain); retryErr == nil {
				a.mu.Lock()
				a.cfgBytes = plain
				a.mu.Unlock()
				a.setLastErr("订阅的 DNS / hosts 配置无法启用，已忽略：" + sub.Redact(err.Error()))
				return nil
			}
		}
	}
	if err != nil {
		return fmt.Errorf("订阅内核配置无效：%s", sub.Redact(err.Error()))
	}
	return nil
}

// withoutResolution renders the current configuration without its DNS and hosts
// blocks, keeping the rule snapshot paths preparation already bound.
func (a *App) withoutResolution(routing core.Routing) ([]byte, error) {
	a.mu.Lock()
	proxies, info := a.proxies, a.Info
	a.mu.Unlock()
	plain := routing
	plain.DNS, plain.Hosts = nil, nil
	plain.Report.Ignored = append(append([]string{}, routing.Report.Ignored...), "dns", "hosts")
	sort.Strings(plain.Report.Ignored)
	data, err := a.buildConfig(proxies, plain)
	if err != nil {
		return nil, err
	}
	data, err = bindRuleSnapshots(data, info)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.routing = plain
	if a.Info != nil {
		a.Info.DNS = false
		a.Info.Ignored = plain.Report.Ignored
	}
	a.mu.Unlock()
	return data, nil
}

// Refresh never replaces a working runtime with a failed download or unrelated cache.
func (a *App) Refresh() error {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()
	cfg := a.ConfigSnapshot()
	candidate := &App{Dir: a.Dir, Cfg: &cfg}
	err := candidate.LoadSubscription()
	a.mu.Lock()
	hasRuntime := len(a.cfgBytes) > 0
	a.mu.Unlock()
	if err == nil && candidate.LastErr != "" && hasRuntime {
		err = fmt.Errorf("%s；继续保留当前配置", candidate.LastErr)
	}
	activationAttempted := err == nil
	if err == nil {
		err = candidate.StartCore()
	}
	if err != nil && !hasRuntime && a.HasSubscription() {
		cached := &App{Dir: a.Dir, Cfg: &cfg}
		if cacheErr := cached.loadFromCache(); cacheErr == nil {
			if cacheErr = cached.StartCore(); cacheErr == nil {
				cached.LastErr = sub.Redact(err.Error())
				candidate = cached
				err = nil
			}
		}
	}
	if err != nil {
		if hasRuntime && activationAttempted {
			if restoreErr := a.rollbackCore(); restoreErr != nil {
				err = fmt.Errorf("更新失败，旧配置恢复失败，请检查端口后重新启动")
			}
		}
		a.setLastErr(sub.Redact(err.Error()))
		return err
	}
	if err = sub.SaveSourceCache(a.Dir, candidate.sourceKey(), candidate.cacheBody, candidate.Info); err != nil {
		if restoreErr := a.rollbackCore(); restoreErr != nil {
			a.setLastErr("缓存保存失败，旧配置恢复失败，请检查端口并重新启动")
			return fmt.Errorf("缓存保存失败，旧配置恢复失败，请检查端口并重新启动")
		}
		a.setLastErr("缓存保存失败，原配置已保留，请检查数据目录权限/磁盘空间")
		return fmt.Errorf("缓存保存失败，原配置已保留，请检查数据目录权限/磁盘空间")
	}
	candidate.Cfg.Touch(cfg.Current, time.Now())
	a.adopt(candidate)
	return nil
}
func (a *App) adopt(candidate *App) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Info, a.Nodes, a.Skipped, a.LastErr, a.cfgBytes, a.cacheBody = candidate.Info, candidate.Nodes, candidate.Skipped, candidate.LastErr, candidate.cfgBytes, candidate.cacheBody
	a.Cfg = candidate.Cfg
	a.DownloadRoute = candidate.DownloadRoute
	a.proxies, a.routing = candidate.proxies, candidate.routing
	a.generation++
	if candidate.Cfg != nil {
		a.rememberLocked(candidate.Cfg.Current, candidate.Info)
	}
}

// rollbackCore restores the previous runtime after an activation/persistence failure.
func (a *App) rollbackCore() error {
	a.mu.Lock()
	previous := a.cfgBytes
	a.mu.Unlock()
	if len(previous) > 0 {
		return core.Start(previous)
	} else {
		core.StopMixed()
	}
	return nil
}

func (a *App) setLastErr(s string) {
	a.mu.Lock()
	a.LastErr = s
	a.mu.Unlock()
}

func (a *App) Snapshot() (info *sub.Info, nodes, skipped int, lastErr string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Info, a.Nodes, a.Skipped, a.LastErr
}

// SubscriptionURL is the address of the running profile; empty for local imports.
func (a *App) SubscriptionURL() string { return a.Active().URL }

// Initialize keeps the management page available even if a subscription is absent or invalid.
func (a *App) Initialize() error {
	a.SetStarting(a.HasSubscription())
	defer a.SetStarting(false)
	if !a.HasSubscription() {
		return nil
	}
	if err := a.Refresh(); err != nil {
		a.setLastErr(err.Error())
		return err
	}
	return nil
}
