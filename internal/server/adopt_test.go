package server

import (
	"context"
	"encoding/json"
	"fly/internal/app"
	"fly/internal/config"
	"fly/internal/core"
	"net"
	"sort"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/tunnel"
)

func nowOf(name string) string {
	core.Runtime.RLock()
	defer core.Runtime.RUnlock()
	g, ok := tunnel.Proxies()[name].Adapter().(interface{ Now() string })
	if !ok {
		return ""
	}
	return g.Now()
}

func TestConsoleReportsAdoptedSettingsAndSelectsInsideGroups(t *testing.T) {
	if err := core.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer core.StopMixed()
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default("")
	cfg.MixedPort = holder.Addr().(*net.TCPAddr).Port
	holder.Close()
	a := &app.App{Dir: t.TempDir(), Cfg: cfg}
	body := []byte(`tun: {enable: true}
proxies:
  - {name: hk, type: http, server: 127.0.0.1, port: 1}
  - {name: jp, type: http, server: 127.0.0.1, port: 1}
proxy-groups:
  - {name: 🚀 节点选择, type: select, proxies: [自动, hk, DIRECT]}
  - {name: 自动, type: url-test, proxies: [hk, jp], url: 'http://127.0.0.1:1'}
  - {name: 奈飞, type: select, proxies: [🚀 节点选择, jp]}
rules:
  - GEOSITE,netflix,奈飞
  - MATCH,🚀 节点选择
dns:
  enable: true
  listen: 0.0.0.0:1053
  nameserver: [223.5.5.5]
`)
	if _, err = a.AddProfile(context.Background(), config.Profile{Name: "Grouped", RefreshHours: 24}, body); err != nil {
		t.Fatal(err)
	}
	s := New(a, "test")

	// The page learns what was taken from the configuration and what was not.
	w := call(s, "GET", "/api/info", "")
	var info struct {
		Adopted struct {
			DNS     bool     `json:"dns"`
			Groups  int      `json:"groups"`
			Ignored []string `json:"ignored"`
		} `json:"adopted"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &info); err != nil || !info.Adopted.DNS || info.Adopted.Groups != 3 || strings.Join(info.Adopted.Ignored, ",") != "tun" {
		t.Fatalf("adopted = %+v %v (%s)", info.Adopted, err, w.Body.String())
	}

	// A choice inside one of the subscription's groups leaves fly's own selection alone.
	if w = call(s, "PUT", "/api/select", `{"group":"奈飞","name":"jp"}`); w.Code != 200 || nowOf("奈飞") != "jp" {
		t.Fatalf("nested select = %d now=%s %s", w.Code, nowOf("奈飞"), w.Body.String())
	}
	if nowOf(core.GroupProxy) != core.GroupAuto || nowOf("🚀 节点选择") != core.GroupProxy {
		t.Fatalf("fly selection = %s, choice group = %s", nowOf(core.GroupProxy), nowOf("🚀 节点选择"))
	}
	if w = call(s, "PUT", "/api/select", `{"group":"missing","name":"jp"}`); w.Code != 503 {
		t.Fatalf("unknown group = %d", w.Code)
	}
	if w = call(s, "PUT", "/api/select", `{"group":"奈飞","name":"hk"}`); w.Code != 400 {
		t.Fatalf("a member outside the group = %d", w.Code)
	}

	// Latency checks list nodes; the subscription's groups are not nodes. Asking
	// the check itself would leave a probe running past this test.
	available := latencyTargets()
	var targets []string
	for name := range available {
		targets = append(targets, name)
	}
	sort.Strings(targets)
	if strings.Join(targets, ",") != "hk,jp" {
		t.Fatalf("latency targets = %v", targets)
	}

	// Every group is visible with its members and current choice.
	w = call(s, "GET", "/api/proxies", "")
	var view struct {
		Proxies map[string]struct {
			Type string   `json:"type"`
			Now  string   `json:"now"`
			All  []string `json:"all"`
		} `json:"proxies"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	netflix, choice := view.Proxies["奈飞"], view.Proxies["🚀 节点选择"]
	if netflix.Type != "Selector" || netflix.Now != "jp" || strings.Join(netflix.All, ",") != "🚀 节点选择,jp" || choice.Now != core.GroupProxy {
		t.Fatalf("groups = %+v / %+v", netflix, choice)
	}
	if strings.Join(view.Proxies[core.GroupProxy].All, ",") != core.GroupAuto+",DIRECT,hk,jp" {
		t.Fatalf("fly selection lists more than nodes: %v", view.Proxies[core.GroupProxy].All)
	}
}
