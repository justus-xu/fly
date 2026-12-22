package server

import (
	"context"
	"encoding/json"
	"fly/internal/app"
	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/doctor"
	"fly/internal/upgrade"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

// trackedConnection is a connection as the core's statistics show it, opened from
// a socket this process owns.
type trackedConnection struct{ info statistic.TrackerInfo }

func (t *trackedConnection) ID() string                    { return t.info.UUID.String() }
func (t *trackedConnection) Close() error                  { statistic.DefaultManager.Leave(t); return nil }
func (t *trackedConnection) Info() *statistic.TrackerInfo  { return &t.info }
func (t *trackedConnection) Chains() C.Chain               { return t.info.Chain }
func (t *trackedConnection) ProviderChains() C.Chain       { return t.info.ProviderChain }
func (t *trackedConnection) AppendToChains(C.ProxyAdapter) {}
func (t *trackedConnection) RemoteDestination() string     { return "example.com:443" }

func TestConnectionsAPIReportsProgramsAndClosesOnRequest(t *testing.T) {
	if err := core.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer core.StopMixed()
	cfg := config.Default("")
	a := &app.App{Dir: t.TempDir(), Cfg: cfg}
	s := New(a, "test")
	connections := func() core.Connections {
		t.Helper()
		w := call(s, "GET", "/api/connections", "")
		var out core.Connections
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("connections = %d %s", w.Code, w.Body.String())
		}
		// Empty lists, never null: the page iterates them.
		if out.Connections == nil || out.Clients == nil {
			t.Fatalf("null lists: %s", w.Body.String())
		}
		return out
	}
	otherClients := func() []string {
		t.Helper()
		w := call(s, "GET", "/api/info", "")
		var info struct {
			OtherClients []string `json:"other_clients"`
			Capabilities []string `json:"capabilities"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &info) != nil {
			t.Fatalf("info = %d %s", w.Code, w.Body.String())
		}
		if strings.Join(info.Capabilities, ",") != "profiles,connections,disconnect,doctor,version_check" {
			t.Fatalf("unexpected capabilities: %v", info.Capabilities)
		}
		if info.OtherClients == nil {
			t.Fatalf("other_clients is null: %s", w.Body.String())
		}
		return info.OtherClients
	}

	// Nothing has gone through fly yet.
	if out := connections(); out.Active != 0 || len(out.Connections) != 0 || len(out.Clients) != 0 || len(otherClients()) != 0 {
		t.Fatalf("a fresh fly already reports use: %+v", out)
	}

	// A connection from a socket this process owns is attributed to the test
	// binary once the monitor samples.
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	source := socket.Addr().(*net.TCPAddr).AddrPort()
	tracker := &trackedConnection{info: statistic.TrackerInfo{
		UUID: uuid.Must(uuid.NewV4()), Metadata: &C.Metadata{NetWork: C.TCP, SrcIP: source.Addr(), SrcPort: source.Port(), Host: "example.com", DstPort: 443},
		Start: time.Now().Add(-2 * time.Second), Chain: C.Chain{"香港 1", core.GroupAuto, core.GroupProxy}, Rule: "RuleSet", RulePayload: "Google",
	}}
	tracker.info.UploadTotal.Store(4096)
	tracker.info.DownloadTotal.Store(8192)
	statistic.DefaultManager.Join(tracker)
	defer statistic.DefaultManager.Leave(tracker)
	watch, stop := context.WithCancel(context.Background())
	defer stop()
	go core.WatchConnections(watch)

	executable, _ := os.Executable()
	own := filepath.Base(executable)
	var out core.Connections
	for until := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if out = connections(); out.Active == 1 && out.Connections[0].Process != "未知程序" || time.Now().After(until) {
			break
		}
	}
	if out.Active != 1 || len(out.Clients) != 1 {
		t.Fatalf("connections = %+v", out)
	}
	if c := out.Connections[0]; c.Process != own || c.Browser || c.Host != "example.com" || c.Rule != "RuleSet (Google)" || strings.Join(c.Chain, ",") != "香港 1,"+core.GroupAuto+","+core.GroupProxy || c.Upload != 4096 || c.Download != 8192 || c.Source != socket.Addr().String() || c.ID == "" || c.Start.IsZero() {
		t.Fatalf("connection = %+v", c)
	}
	if c := out.Clients[0]; c.Process != own || c.Browser || c.Connections != 1 || c.Peak != 1 || c.Traffic != 12288 || c.Hosts[0] != "example.com" || c.LastSeen.IsZero() {
		t.Fatalf("client = %+v", c)
	}
	if others := otherClients(); len(others) != 1 || others[0] != own {
		t.Fatalf("other clients = %v, want %s", others, own)
	}

	// A stale or different ID must not accidentally close every connection.
	missing := call(s, "DELETE", "/api/connections/missing", "")
	if missing.Code != 404 || connections().Active != 1 {
		t.Fatal("missing ID must not disconnect other connections")
	}
	second := &trackedConnection{info: statistic.TrackerInfo{
		UUID: uuid.Must(uuid.NewV4()), Metadata: &C.Metadata{NetWork: C.TCP, SrcIP: source.Addr(), SrcPort: source.Port(), Host: "second.example.com", DstPort: 443},
		Start: time.Now(),
	}}
	statistic.DefaultManager.Join(second)
	defer statistic.DefaultManager.Leave(second)
	one := call(s, "DELETE", "/api/connections/"+second.ID(), "")
	if one.Code != 200 || connections().Active != 1 || connections().Connections[0].ID != tracker.ID() {
		t.Fatal("one connection must close without killing the other")
	}
	// Closing all clears the window.
	w := call(s, "DELETE", "/api/connections", "")
	var closed struct {
		OK     bool `json:"ok"`
		Closed int  `json:"closed"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &closed) != nil || !closed.OK || closed.Closed != 1 {
		t.Fatalf("close = %d %s", w.Code, w.Body.String())
	}
	if out := connections(); out.Active != 0 || len(out.Connections) != 0 || len(out.Clients) != 0 || len(otherClients()) != 0 {
		t.Fatalf("a closed connection is still reported: %+v", out)
	}
	// Nothing left to close is not an error.
	w = call(s, "DELETE", "/api/connections", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"closed":0`) {
		t.Fatalf("closing again = %d %s", w.Code, w.Body.String())
	}
}

func TestDoctorAPIRunsTheChecksForTheDaemon(t *testing.T) {
	a := &app.App{Dir: t.TempDir(), Cfg: config.Default("")}
	a.Cfg.MixedPort = 17888
	s := New(a, "test")

	var seen doctor.System
	s.examine = func(ctx context.Context, system doctor.System) []doctor.Finding {
		seen = system
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the checks run without a time limit")
		}
		return []doctor.Finding{
			{Check: "system-proxy", Level: doctor.Warning, Title: "系统代理指向 fly", Detail: "HTTP 代理设成了 127.0.0.1:17888。", Advice: "关掉它。"},
			{Check: "ports", Level: doctor.OK, Title: "配置的端口都空闲"},
		}
	}
	w := call(s, "GET", "/api/doctor", "")
	want := `{"findings":[{"check":"system-proxy","level":"warning","title":"系统代理指向 fly","detail":"HTTP 代理设成了 127.0.0.1:17888。","advice":"关掉它。"},{"check":"ports","level":"ok","title":"配置的端口都空闲","detail":""}]}` + "\n"
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("doctor = %d %q", w.Code, w.Body.String())
	}
	// The daemon holds its own ports, so they are not among those expected to be
	// free, and it is compared against its configured proxy port.
	if seen.ProxyPort != 17888 || len(seen.Ports) != 0 {
		t.Fatalf("system = %+v", seen)
	}

	// With the real checks, whatever this machine looks like, every finding is complete.
	s.examine = doctor.Run
	w = call(s, "GET", "/api/doctor", "")
	var view struct {
		Findings []doctor.Finding `json:"findings"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || len(view.Findings) != 3 {
		t.Fatalf("doctor = %d %s", w.Code, w.Body.String())
	}
	for _, f := range view.Findings {
		if f.Check == "" || f.Title == "" || (f.Level != doctor.OK && f.Level != doctor.Info && f.Level != doctor.Warning) {
			t.Errorf("incomplete finding %+v", f)
		}
	}
	// The console is served to the page only.
	if w = call(s, "POST", "/api/doctor", ""); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/doctor = %d", w.Code)
	}
}

func TestVersionCheckUsesConfiguredUpstreamOnly(t *testing.T) {
	s := New(&app.App{Dir: t.TempDir(), Cfg: config.Default("")}, "test")
	called := false
	s.checkVersion = func(ctx context.Context) (*upgrade.Status, error) {
		called = true
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("version check has no deadline")
		}
		return &upgrade.Status{Head: "aaaaaaaa", UpstreamRef: "bbbbbbbb", Behind: 1, Built: upgrade.Stamp{Revision: "aaaaaaaa"}}, nil
	}
	w := call(s, "GET", "/api/version/check", "")
	if !called || w.Code != 200 || !strings.Contains(w.Body.String(), `"latest":"bbbbbbbb"`) || !strings.Contains(w.Body.String(), `"up_to_date":false`) {
		t.Fatalf("version = %d %s", w.Code, w.Body.String())
	}
	if w = call(s, "POST", "/api/version/check", ""); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST version = %d", w.Code)
	}
}
