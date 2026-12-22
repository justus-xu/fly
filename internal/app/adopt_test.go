package app

import (
	"context"
	"net"
	"strings"
	"testing"

	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/sub"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
)

// grouped is a configuration in the shape airports ship: fixed listeners and a
// controller of its own, groups that route traffic and a DNS block with a listener.
const grouped = `mixed-port: 7890
allow-lan: true
tun: {enable: true}
proxies:
  - {name: hk, type: http, server: 127.0.0.1, port: 1}
  - {name: jp, type: http, server: 127.0.0.1, port: 1}
  - {name: broken, type: ss, server: 127.0.0.1, port: 1, cipher: nope, password: x}
proxy-groups:
  - {name: 🚀 节点选择, type: select, proxies: [自动, hk, DIRECT, broken]}
  - {name: 自动, type: url-test, proxies: [hk, jp], url: 'http://127.0.0.1:1', interval: 3600}
  - {name: 奈飞, type: select, proxies: [🚀 节点选择, jp]}
rules:
  - GEOSITE,netflix,奈飞
  - DOMAIN,unknown.example,Nowhere
  - MATCH,🚀 节点选择
dns:
  enable: true
  listen: 127.0.0.1:15353
  nameserver: [223.5.5.5]
  default-nameserver: [223.5.5.5]
  nameserver-policy:
    "+.z.example": 10.0.0.1
    "+.a.example": 10.0.0.2
hosts:
  "internal.example": 127.0.0.1
`

func current(t *testing.T, group string) string {
	t.Helper()
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	p := tunnel.Proxies()[group]
	if p == nil {
		t.Fatalf("group %s is not loaded", group)
	}
	g, ok := p.Adapter().(interface{ Now() string })
	if !ok {
		t.Fatalf("%s is not a group", group)
	}
	return g.Now()
}

func members(t *testing.T, group string) []string {
	t.Helper()
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	g, ok := tunnel.Proxies()[group].Adapter().(interface{ Proxies() []C.Proxy })
	if !ok {
		t.Fatalf("%s has no members", group)
	}
	var out []string
	for _, p := range g.Proxies() {
		out = append(out, p.Name())
	}
	return out
}

func TestSubscriptionGroupsAndDNSAreAdopted(t *testing.T) {
	a := newTestApp(t)
	p, err := a.AddProfile(context.Background(), config.Profile{Name: "Grouped", RefreshHours: 24}, []byte(grouped))
	if err != nil {
		t.Fatal(err)
	}
	if a.Nodes != 2 || a.Skipped != 1 {
		t.Fatalf("nodes = %d skipped = %d", a.Nodes, a.Skipped)
	}
	// The subscription's choice group follows fly's selection, and nothing else changed in it.
	if got := current(t, "🚀 节点选择"); got != core.GroupProxy {
		t.Fatalf("subscription choice group points at %q", got)
	}
	if got := strings.Join(members(t, "🚀 节点选择"), ","); got != "🚀 Proxy,自动,hk,DIRECT" {
		t.Fatalf("choice group members = %s", got)
	}
	if got := strings.Join(members(t, core.GroupProxy), ","); got != core.GroupAuto+",DIRECT,hk,jp" {
		t.Fatalf("fly selection members = %s", got)
	}
	if got := strings.Join(members(t, "奈飞"), ","); got != "🚀 节点选择,jp" {
		t.Fatalf("奈飞 members = %s", got)
	}
	// Rules keep their targets; one that names nothing fly has goes to fly's selection.
	core.Runtime.RLock()
	var targets []string
	for _, rule := range tunnel.Rules() {
		targets = append(targets, rule.Adapter())
	}
	core.Runtime.RUnlock()
	if strings.Join(targets, ",") != "奈飞,"+core.GroupProxy+",🚀 节点选择" {
		t.Fatalf("rule targets = %v", targets)
	}
	info := a.Info
	if info == nil || !info.DNS || info.Groups != 3 || strings.Join(info.Ignored, ",") != "allow-lan,mixed-port,tun" {
		t.Fatalf("report = %+v", info)
	}
	// fly keeps exactly the listeners it had: none for DNS.
	if l, err := net.Listen("tcp", "127.0.0.1:15353"); err != nil {
		t.Fatalf("the subscription's DNS listener was opened: %v", err)
	} else {
		l.Close()
	}
	cfg := string(a.cfgBytes)
	if !strings.Contains(cfg, "nameserver-policy:") || strings.Contains(cfg, "listen:") {
		t.Fatalf("resolution block = %s", cfg[strings.Index(cfg, "dns:"):])
	}
	if strings.Index(cfg, "+.z.example") > strings.Index(cfg, "+.a.example") {
		t.Fatal("policy order lost in the running configuration")
	}
	// A restart from the cache runs the same thing.
	loaded, err := config.Load(a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Active().ID != p.ID {
		t.Fatal("profile not saved")
	}
	b := &App{Dir: a.Dir, Cfg: loaded}
	if err = b.Initialize(); err != nil {
		t.Fatal(err)
	}
	if b.Info == nil || !b.Info.DNS || b.Info.Groups != 3 || current(t, "🚀 节点选择") != core.GroupProxy {
		t.Fatalf("restart lost the adopted settings: %+v", b.Info)
	}
}

func TestInvalidDNSIsLeftOutWithAWarning(t *testing.T) {
	a := newTestApp(t)
	body := strings.Replace(grouped, "  enable: true\n", "  enable: true\n  fake-ip-range: not-a-range\n", 1)
	p, err := a.AddProfile(context.Background(), config.Profile{Name: "Grouped", RefreshHours: 24}, []byte(body))
	if err != nil {
		t.Fatalf("nodes were refused because of the DNS block: %v", err)
	}
	if runningNode(t) == "" || current(t, "🚀 节点选择") != core.GroupProxy {
		t.Fatal("the proxy did not come up without the DNS block")
	}
	if !strings.Contains(a.LastErr, "DNS / hosts") {
		t.Fatalf("no warning about the ignored block: %q", a.LastErr)
	}
	if a.Info == nil || a.Info.DNS || strings.Contains(string(a.cfgBytes), "nameserver-policy:") {
		t.Fatalf("the invalid block is still in use: %+v", a.Info)
	}
	_, cached, ok := sub.LoadSourceCache(a.Dir, p.Source())
	if !ok || cached == nil || cached.DNS || strings.Join(cached.Ignored, ",") != "allow-lan,dns,hosts,mixed-port,tun" {
		t.Fatalf("the cache does not record what was left out: %+v", cached)
	}
}

func TestDNSPolicyOrderSurvivesRuleEdits(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.AddProfile(context.Background(), config.Profile{Name: "Grouped", RefreshHours: 24}, []byte(grouped)); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveUserRules([]config.UserRule{{Match: "domain", Value: "example.org", Action: "direct"}}); err != nil {
		t.Fatal(err)
	}
	cfg := string(a.cfgBytes)
	if strings.Index(cfg, "+.z.example") > strings.Index(cfg, "+.a.example") {
		t.Fatal("editing the rules reordered the DNS policies")
	}
	if !strings.Contains(cfg, "DOMAIN,example.org,DIRECT") || current(t, "🚀 节点选择") != core.GroupProxy {
		t.Fatal("editing the rules lost the rules or the groups")
	}
}

func TestLinkSourcesKeepTheTwoGroups(t *testing.T) {
	proxies, routing, skipped, err := parseBody([]byte("ss://YWVzLTEyOC1nY206dGVzdA@127.0.0.1:1#node\n"))
	if err != nil || len(proxies) != 1 || skipped != 0 || len(routing.Groups) != 0 || routing.Hook != "" || routing.DNS != nil || len(routing.Report.Ignored) != 0 {
		t.Fatalf("link source: %+v %v %d %v", routing, proxies, skipped, err)
	}
}
