package app

import (
	"context"
	"slices"
	"testing"

	"fly/internal/config"
	"fly/internal/doctor"
)

func TestNodeHostsAreUniqueNamesWithoutAddresses(t *testing.T) {
	proxies := []map[string]any{
		{"name": "香港 1", "server": "hk1.example.com"}, {"name": "IP 节点", "server": "1.2.3.4"},
		{"name": "香港 2", "server": "hk1.example.com"}, {"name": "IPv6 节点", "server": "2001:db8::1"},
		{"name": "没有地址"}, {"name": "空地址", "server": ""}, {"name": "日本 1", "server": "jp.example.com"},
	}
	want := []string{"hk1.example.com", "jp.example.com"}
	if got := nodeHosts(proxies); !slices.Equal(got, want) {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
	if got := nodeHosts(nil); got != nil {
		t.Fatalf("no nodes, yet hosts = %v", got)
	}
}

func TestDoctorSystemDescribesTheDaemonAndThePortsItMayTake(t *testing.T) {
	cfg := config.Default("")
	cfg.MixedPort = 17888
	a := &App{Dir: t.TempDir(), Cfg: cfg, env: []string{"HTTPS_PROXY=http://127.0.0.1:17888", "PATH=/usr/bin"}, proxies: []map[string]any{{"server": "hk1.example.com"}}}

	// The daemon's own view: it holds its ports, so none should be free.
	running := a.DoctorSystem()
	if running.ProxyPort != 17888 || len(running.Ports) != 0 || !slices.Equal(running.NodeHosts, []string{"hk1.example.com"}) || !slices.Equal(running.Env, a.env) {
		t.Fatalf("daemon's system = %+v", running)
	}
	if running.Proxy == nil || running.Lookup == nil || running.Holds == nil {
		t.Fatal("the checks would have nothing to look at")
	}
	findings := doctor.Run(context.Background(), running)
	if len(findings) != 3 || findings[0].Check != "system-proxy" || findings[1].Check != "env-proxy" || findings[1].Level != doctor.Warning || findings[2].Check != "fake-ip" {
		t.Fatalf("findings = %+v", findings)
	}

	// Before a start, the ports fly is about to take should be free.
	starting := a.DoctorSystem(17888, 17889)
	if !slices.Equal(starting.Ports, []int{17888, 17889}) || !slices.Equal(starting.NodeHosts, running.NodeHosts) {
		t.Fatalf("before start = %+v", starting)
	}
}
