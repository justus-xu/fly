package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/tunnel"
	"gopkg.in/yaml.v3"

	"fly/internal/assets"
	"fly/internal/sub"
)

const (
	GroupProxy = "🚀 Proxy"
	GroupAuto  = "♻️ 自动选择"
)

// Init 设置 mihomo 数据目录（必须在一切解析之前调用），并预置 geo 数据。
func Init(homeDir string) error {
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return err
	}
	constant.SetHomeDir(homeDir)
	return extractGeoFiles(homeDir)
}

// Options 生成 mihomo 配置所需的参数。
type Options struct {
	MixedPort int // 本地混合代理端口
	UserRules []string
}

type Routing struct {
	Rules     []string
	Providers map[string]map[string]any
	SubRules  map[string][]string
	// Groups are the proxy-groups of the subscription, already adapted. Hook names
	// the one that gets GroupProxy as its first member, so the choice made in fly is
	// what the subscription's own rules send traffic through. No group of the
	// subscription is a member of GroupProxy: that would close a loop as soon as
	// another group refers to the hooked one.
	Groups []map[string]any
	Hook   string
	// DNS and Hosts are adopted resolution blocks. They stay YAML nodes because
	// the order of their mappings carries matching precedence.
	DNS   *yaml.Node
	Hosts *yaml.Node
	// Report says what the subscription contributed; it never reaches the core.
	Report Report
}

// Report is what a subscription contributed beyond its nodes.
type Report struct {
	Ignored []string // settings fly left out
	Groups  int      // proxy-groups adopted
}

// BuildConfig 生成完整的 mihomo 配置，订阅无规则时使用内置分流。
func BuildConfig(proxies []map[string]any, routing Routing, opt Options) ([]byte, error) {
	if len(proxies) == 0 {
		return nil, fmt.Errorf("没有可用节点")
	}
	rules := routing.Rules
	if len(rules) == 0 {
		rules = []string{
			"GEOSITE,cn,DIRECT",
			"GEOIP,LAN,DIRECT,no-resolve",
			"GEOIP,CN,DIRECT",
			"MATCH," + GroupProxy,
		}
	}
	rules = append(append([]string{}, opt.UserRules...), rules...)
	names := make([]string, 0, len(proxies))
	for _, p := range proxies {
		names = append(names, p["name"].(string))
	}
	own, err := adaptGroups(routing, names)
	if err != nil {
		return nil, err
	}
	// GroupProxy lists nodes only. A subscription's groups sit below it (the hooked
	// one starts with GroupProxy), so listing them here too would close a loop
	// whenever one of them refers back to the hooked group.
	groups := append([]map[string]any{
		{
			"name":    GroupProxy,
			"type":    "select",
			"proxies": append([]string{GroupAuto, "DIRECT"}, names...),
		},
		{
			"name":            GroupAuto,
			"type":            "url-test",
			"url":             "https://www.gstatic.com/generate_204",
			"interval":        300,
			"timeout":         5000,
			"expected-status": "204",
			"lazy":            false,
			"tolerance":       50,
			"proxies":         names,
		},
	}, own...)
	cfg := map[string]any{
		"mixed-port":     opt.MixedPort,
		"allow-lan":      false,
		"bind-address":   "127.0.0.1",
		"mode":           "rule",
		"log-level":      "warning",
		"unified-delay":  true,
		"tcp-concurrent": true,
		"profile":        map[string]any{"store-selected": true},
		"proxies":        proxies,
		"proxy-groups":   groups,
		"rules":          rules,
	}
	if len(routing.Providers) > 0 {
		providers := map[string]map[string]any{}
		for name, source := range routing.Providers {
			provider := map[string]any{}
			for k, v := range source {
				provider[k] = v
			}
			switch provider["type"] {
			case "http":
				// Bootstrap rule downloads without depending on the selected node.
				provider["proxy"] = "DIRECT"
				// fly refreshes rule resources transactionally with the subscription.
				provider["interval"] = 0
				provider["path"] = RuleCachePath(name, provider)
			case "inline":
			default:
				return nil, fmt.Errorf("规则集 %s 的类型不受支持", name)
			}
			if proxy, ok := provider["proxy"].(string); ok && proxy != "DIRECT" {
				provider["proxy"] = GroupProxy
			}
			providers[name] = provider
		}
		cfg["rule-providers"] = providers
	}
	if len(routing.SubRules) > 0 {
		cfg["sub-rules"] = routing.SubRules
	}
	base, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	return sub.SpliceResolution(base, routing.DNS, routing.Hosts)
}

// adaptGroups copies the subscription's groups with every member accounted for: a
// kept node, a built-in policy or another of the groups. The hooked group lists
// GroupProxy first, so it follows the choice made in fly.
func adaptGroups(routing Routing, nodes []string) ([]map[string]any, error) {
	if len(routing.Groups) == 0 {
		return nil, nil
	}
	known := map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true}
	for _, name := range nodes {
		known[name] = true
	}
	for _, group := range routing.Groups {
		if name, _ := group["name"].(string); name != "" {
			known[name] = true
		}
	}
	out := make([]map[string]any, 0, len(routing.Groups))
	for _, group := range routing.Groups {
		name, _ := group["name"].(string)
		kind, _ := group["type"].(string)
		if name == "" || kind == "" {
			return nil, fmt.Errorf("订阅的代理分组缺少名称或类型")
		}
		adapted := map[string]any{}
		for k, v := range group {
			adapted[k] = v
		}
		var members []any
		if name == routing.Hook {
			members = append(members, GroupProxy)
		}
		if listed, ok := group["proxies"].([]any); ok {
			for _, member := range listed {
				if text, ok := member.(string); ok && text != GroupProxy && known[text] {
					members = append(members, text)
				}
			}
		}
		if len(members) == 0 {
			return nil, fmt.Errorf("订阅的代理分组「%s」没有可用成员", name)
		}
		adapted["proxies"] = members
		out = append(out, adapted)
	}
	return out, nil
}

// Start 启动或热重载内核，不开启独立控制端口。
func Start(cfgBytes []byte) error {
	Runtime.Lock()
	defer Runtime.Unlock()
	var expected struct {
		Port int `yaml:"mixed-port"`
	}
	if err := yaml.Unmarshal(cfgBytes, &expected); err != nil {
		return err
	}
	if err := hub.Parse(cfgBytes); err != nil {
		return err
	}
	if expected.Port > 0 && !ready(expected.Port) {
		return fmt.Errorf("代理端口 %d 监听失败，请检查端口占用", expected.Port)
	}
	return nil
}

func Ready(port int) bool {
	Runtime.RLock()
	defer Runtime.RUnlock()
	return ready(port)
}
func ready(port int) bool {
	if port <= 0 || tunnel.Status() != tunnel.Running || listener.GetPorts().MixedPort != port {
		return false
	}
	// mihomo may retain the listener object after closing TCP on a UDP bind failure.
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func extractGeoFiles(homeDir string) error {
	for name, data := range map[string][]byte{
		"geoip.metadb": assets.GeoMetadb,
		"GeoSite.dat":  assets.GeoSiteDat,
		"ASN.mmdb":     assets.ASNMMDB,
	} {
		if data == nil {
			continue
		}
		p := filepath.Join(homeDir, name)
		if st, err := os.Stat(p); err == nil && st.Size() == int64(len(data)) {
			continue
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return fmt.Errorf("释放 %s: %w", name, err)
		}
	}
	return nil
}

// RuleCachePath fingerprints every request header as well as its URL and parser settings.
// Credentials stay inside a one-way hash; header capitalization and map order are normalized.
func RuleCachePath(name string, provider map[string]any) string {
	identity := fmt.Sprint(name, "\x00", provider["url"], "\x00", provider["behavior"], "\x00", provider["format"])
	if raw := provider["header"]; raw != nil {
		data, _ := yaml.Marshal(raw)
		var fields map[string]any
		_ = yaml.Unmarshal(data, &fields)
		headers := http.Header{}
		for key, value := range fields {
			switch values := value.(type) {
			case string:
				headers.Set(key, values)
			case []any:
				for _, v := range values {
					headers.Add(key, fmt.Sprint(v))
				}
			}
		}
		if len(headers) > 0 {
			normalized, _ := json.Marshal(headers)
			identity += "\x00" + string(normalized)
		}
	}
	return fmt.Sprintf("./rules/%x", sha256.Sum256([]byte(identity)))
}
