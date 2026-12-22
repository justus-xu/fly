package server

import (
	"context"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"fly/internal/app"
	"fly/internal/checks"
	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/doctor"
	"fly/internal/upgrade"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/component/profile/cachefile"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
)

//go:embed all:ui
var content embed.FS

type Server struct {
	app          *app.App
	version      string
	checks       *checks.Manager
	http         *http.Server
	updating     atomic.Bool
	updateEr     atomic.Value // string
	examine      examiner
	started      time.Time
	checkVersion func(context.Context) (*upgrade.Status, error)
}

func New(a *app.App, version string) *Server {
	s := &Server{app: a, version: version, checks: checks.New(8, 90*time.Second), examine: doctor.Run, started: time.Now(), checkVersion: (upgrade.Options{}).Check}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleStatic)
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/subscription", s.handleGetSubscription)
	mux.HandleFunc("POST /api/subscription", s.handleSetSubscription)
	mux.HandleFunc("POST /api/update", s.handleUpdate)
	mux.HandleFunc("GET /api/profiles", s.handleProfiles)
	mux.HandleFunc("POST /api/profiles", s.handleAddProfile)
	mux.HandleFunc("PUT /api/profiles/current", s.handleActivateProfile)
	mux.HandleFunc("PATCH /api/profiles/{id}", s.handleUpdateProfile)
	mux.HandleFunc("DELETE /api/profiles/{id}", s.handleRemoveProfile)
	mux.HandleFunc("POST /api/profiles/{id}/update", s.handleRefreshProfile)
	mux.HandleFunc("GET /api/connections", s.handleConnections)
	mux.HandleFunc("DELETE /api/connections", s.handleCloseConnections)
	mux.HandleFunc("DELETE /api/connections/{id}", s.handleCloseConnection)
	mux.HandleFunc("GET /api/doctor", s.handleDoctor)
	mux.HandleFunc("GET /api/version/check", s.handleVersionCheck)
	mux.HandleFunc("GET /panel", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusSeeOther) })
	mux.HandleFunc("GET /panel/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusSeeOther) })
	mux.HandleFunc("GET /api/proxies", s.handleProxies)
	mux.HandleFunc("PUT /api/select", s.handleSelect)
	mux.HandleFunc("POST /api/test", s.handleTest)
	mux.HandleFunc("GET /api/checks", s.handleChecks)
	mux.HandleFunc("POST /api/checks", s.handleStartChecks)
	mux.HandleFunc("DELETE /api/checks", s.handleCancelChecks)
	mux.HandleFunc("GET /api/rules", s.handleRules)
	mux.HandleFunc("GET /api/routing", s.handleRouting)
	mux.HandleFunc("PUT /api/routing", s.handleSaveRouting)
	mux.HandleFunc("GET /api/rule-providers/{name}", s.handleProviderRules)
	s.http = &http.Server{
		Addr:              a.Cfg.AdminAddr,
		Handler:           sameOrigin(mux, a.Cfg.AdminAddr),
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s
}

func (s *Server) Start() error {
	listener, err := net.Listen("tcp", s.http.Addr)
	if err != nil {
		return err
	}
	go func() {
		if err := s.http.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("管理网页服务退出: %v", err)
		}
	}()
	return nil
}

func sameOrigin(next http.Handler, addr string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, err := net.SplitHostPort(r.Host)
		_, expectedPort, _ := net.SplitHostPort(addr)
		ip := net.ParseIP(host)
		if err != nil || port != expectedPort || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
			http.Error(w, "仅允许本机管理地址", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host || u.Scheme != "http" {
				http.Error(w, "不允许跨站访问", 403)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	root, err := fs.Sub(content, "ui")
	if err != nil {
		http.Error(w, "管理网页资源缺失", 500)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/_next/static/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.FileServer(http.FS(root)).ServeHTTP(w, r)
}
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	info, nodes, skipped, lastErr := s.app.Snapshot()
	cfg := s.app.ConfigSnapshot()
	profile := cfg.Active()
	current, auto := s.queryCurrent()
	resp := map[string]any{"version": s.version, "commit": upgrade.Short(upgrade.Built().Revision), "proxy_port": cfg.MixedPort, "admin_addr": cfg.AdminAddr, "nodes": nodes, "skipped": skipped, "last_err": lastErr, "updating": s.updating.Load(), "ready": core.Ready(cfg.MixedPort), "needs_subscription": !s.app.HasSubscription(), "starting": s.app.Starting(), "current": current, "auto_now": auto}
	imported, route := s.app.SourceStatus()
	resp["imported"] = imported
	resp["download_route"] = route
	resp["generation"] = s.app.Generation()
	resp["capabilities"] = []string{"profiles", "connections", "disconnect", "doctor", "version_check"}
	resp["uptime_seconds"] = int64(time.Since(s.started).Seconds())
	if stamp := upgrade.Built(); stamp.Time != "" {
		resp["built_at"] = stamp.Time
	}
	if dir, err := upgrade.SourceDir(""); err == nil {
		resp["source_dir"] = dir
	}
	if profile.ID != "" {
		resp["profile"] = map[string]any{"id": profile.ID, "name": profile.Name, "host": profile.Host(), "imported": profile.Imported}
	}
	if nodes > 0 {
		resp["node_health"] = s.nodeHealth()
	}
	// Programs other than browsers that used fly recently; reported, never stopped.
	resp["other_clients"] = core.OtherClients()
	if e, ok := s.updateEr.Load().(string); ok {
		resp["update_err"] = e
	}
	if info != nil {
		resp["subscription"] = map[string]any{"used": info.Used(), "total": info.Total, "expire": info.Expire, "fetched_at": info.FetchedAt.Unix()}
		// What the configuration contributed beyond its nodes, and what fly left out.
		resp["adopted"] = map[string]any{"dns": info.DNS, "groups": info.Groups, "ignored": append([]string{}, info.Ignored...)}
	}
	writeJSON(w, resp)
}
func (s *Server) queryCurrent() (string, string) {
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	get := func(name string) string {
		if p := tunnel.Proxies()[name]; p != nil {
			if g, ok := p.Adapter().(interface{ Now() string }); ok {
				return g.Now()
			}
		}
		return ""
	}
	return get(core.GroupProxy), get(core.GroupAuto)
}
func (s *Server) handleProxies(w http.ResponseWriter, r *http.Request) {
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	proxies := map[string]any{}
	for name, p := range tunnel.Proxies() {
		history := []C.DelayHistory{}
		view := map[string]any{"type": p.Type().String()}
		if state, ok := p.ExtraDelayHistories()[checks.LatencyURL]; ok {
			history = state.History
			view["alive"] = state.Alive
		}
		view["history"] = history
		if g, ok := p.Adapter().(interface{ Now() string }); ok {
			view["now"] = g.Now()
		}
		if g, ok := p.Adapter().(interface{ Proxies() []C.Proxy }); ok {
			names := []string{}
			for _, child := range g.Proxies() {
				names = append(names, child.Name())
			}
			view["all"] = names
		}
		proxies[name] = view
	}
	writeJSON(w, map[string]any{"proxies": proxies})
}
func (s *Server) handleSelect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		// Group names one of the subscription's groups. Without it the choice is
		// fly's own, which is what the page's node picker sets.
		Group string `json:"group"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body) != nil {
		http.Error(w, "节点无效", 400)
		return
	}
	group := body.Group
	if group == "" {
		group = core.GroupProxy
	}
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	p := tunnel.Proxies()[group]
	if p == nil {
		http.Error(w, "代理正在启动", 503)
		return
	}
	selector, ok := p.Adapter().(outboundgroup.SelectAble)
	if !ok {
		http.Error(w, "该分组不支持手动选择", 503)
		return
	}
	if err := selector.Set(body.Name); err != nil {
		http.Error(w, "该成员不在此分组里", 400)
		return
	}
	if group == core.GroupProxy {
		if job := s.checks.Snapshot(s.app.Generation()); job != nil && job.Route == "browser" && !job.Done {
			_ = s.checks.Cancel(job.ID, "所选节点已变更，请重新测试分流")
		}
	}
	cachefile.Cache().SetSelected(group, body.Name)
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	rules := []map[string]any{}
	for _, rule := range tunnel.Rules() {
		rules = append(rules, map[string]any{"type": rule.RuleType().String(), "payload": rule.Payload(), "target": rule.Adapter()})
	}
	providers := []map[string]any{}
	for name, p := range tunnel.RuleProviders() {
		providers = append(providers, map[string]any{"name": name, "count": p.Count()})
	}
	writeJSON(w, map[string]any{"rules": rules, "providers": providers})
}

// handleGetSubscription keeps the single-subscription shape of earlier versions:
// it describes the current profile.
func (s *Server) handleGetSubscription(w http.ResponseWriter, r *http.Request) {
	p := s.app.ConfigSnapshot().Active()
	writeJSON(w, map[string]any{"url": p.URL, "download_proxy": p.DownloadProxy, "imported": p.Imported, "id": p.ID, "name": p.Name})
}

// handleSetSubscription is the alias earlier pages used: the current profile is
// replaced, keeping its name and options.
func (s *Server) handleSetSubscription(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeProfile(w, r)
	if !ok {
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.updating.Store(false)
	_, content := body.apply(config.Profile{})
	if err := s.app.ChangeSubscription(r.Context(), body.URL, body.DownloadProxy, content); err != nil {
		s.profileError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "订阅已验证并启用"})
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	s.startRefresh(w)
}

// startRefresh reloads the running profile in the background; the page polls /api/info.
func (s *Server) startRefresh(w http.ResponseWriter) {
	if !s.app.HasSubscription() {
		http.Error(w, "请先在管理网页填写订阅地址", 400)
		return
	}
	if s.app.Starting() {
		http.Error(w, "正在启动，请稍后更新", 409)
		return
	}
	if !s.updating.CompareAndSwap(false, true) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true,"message":"已在刷新中"}`))
		return
	}
	s.updateEr.Store("")
	go func() {
		defer s.updating.Store(false)
		if err := s.app.Refresh(); err != nil {
			s.updateEr.Store(err.Error())
		}
	}()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true,"message":"已开始刷新"}`))
}
