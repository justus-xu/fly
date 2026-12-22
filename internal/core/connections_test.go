package core

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

// fakeTracker is a tracked connection as the core's statistics show it.
type fakeTracker struct {
	info statistic.TrackerInfo
}

func (f *fakeTracker) ID() string                    { return f.info.UUID.String() }
func (f *fakeTracker) Close() error                  { statistic.DefaultManager.Leave(f); return nil }
func (f *fakeTracker) Info() *statistic.TrackerInfo  { return &f.info }
func (f *fakeTracker) Chains() C.Chain               { return f.info.Chain }
func (f *fakeTracker) ProviderChains() C.Chain       { return f.info.ProviderChain }
func (f *fakeTracker) AppendToChains(C.ProxyAdapter) {}
func (f *fakeTracker) RemoteDestination() string     { return "example.com:443" }

func tracked(source string, upload int64, start time.Time) *fakeTracker {
	host, port, _ := net.SplitHostPort(source)
	n, _ := netip.ParseAddrPort(net.JoinHostPort(host, port))
	tracker := &fakeTracker{info: statistic.TrackerInfo{
		UUID: uuid.Must(uuid.NewV4()), Metadata: &C.Metadata{NetWork: C.TCP, SrcIP: n.Addr(), SrcPort: n.Port(), Host: "example.com", DstPort: 443},
		Start: start, Chain: C.Chain{"香港 1", "♻️ 自动选择", GroupProxy}, Rule: "RuleSet", RulePayload: "Google",
	}}
	tracker.info.UploadTotal.Store(upload) // stored in place: the counter must not be copied
	return tracker
}

func join(t *testing.T, tracker statistic.Tracker) {
	t.Helper()
	statistic.DefaultManager.Join(tracker)
	t.Cleanup(func() { statistic.DefaultManager.Leave(tracker) })
}

func processNames(snapshot Connections) []string {
	var out []string
	for _, c := range snapshot.Clients {
		out = append(out, c.Process)
	}
	return out
}

func TestCleanProgramNamesBrowsersAndHelpers(t *testing.T) {
	for path, want := range map[string][2]any{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome": {"Google Chrome", true},
		"/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Versions/Current/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)": {"Google Chrome", true},
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge Helper (GPU).app/Contents/MacOS/Microsoft Edge Helper (GPU)":                                                                        {"Microsoft Edge", true},
		"/System/Library/Frameworks/WebKit.framework/Versions/A/XPCServices/com.apple.WebKit.Networking.xpc/Contents/MacOS/com.apple.WebKit.Networking":                                                     {"Safari", true},
		"/Applications/Firefox.app/Contents/MacOS/firefox":         {"firefox", true},
		"/opt/homebrew/bin/opencode":                               {"opencode", false},
		"/usr/bin/curl":                                            {"curl", false},
		"/Applications/Clash Verge.app/Contents/MacOS/clash-verge": {"clash-verge", false},
	} {
		name, browser := cleanProgram(path)
		if name != want[0] || browser != want[1] {
			t.Errorf("%s → %q %v, want %q %v", filepath.Base(path), name, browser, want[0], want[1])
		}
	}
	for _, path := range []string{"/", "", "."} {
		if name, ok := cleanProgram(path); name != "" || ok {
			t.Errorf("%q was accepted as %q", path, name)
		}
	}
}

func TestMonitorAttributesTrafficToPrograms(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("process lookup is only exercised on macOS and Linux")
	}
	connections.reset()
	t.Cleanup(connections.reset)
	// A socket this test process owns: its program is the test binary itself.
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	executable, _ := os.Executable()
	own := filepath.Base(executable)

	now := time.Now()
	mine := tracked(holder.Addr().String(), 100, now.Add(-3*time.Second))
	unknown := tracked("127.0.0.1:1", 50, now.Add(-time.Second))
	join(t, mine)
	join(t, unknown)

	connections.sample(now)
	first := connections.snapshot()
	if first.Active != 2 || len(first.Connections) != 2 {
		t.Fatalf("snapshot = %+v", first)
	}
	if names := processNames(first); strings.Join(names, "|") != own+"|未知程序" {
		t.Fatalf("clients = %v, want %s first", names, own)
	}
	if c := first.Clients[0]; c.Traffic != 100 || c.Connections != 1 || c.Peak != 1 || c.Hosts[0] != "example.com" || c.Browser {
		t.Fatalf("own client = %+v", c)
	}
	if c := first.Clients[1]; c.Traffic != 50 || c.Process != "未知程序" {
		t.Fatalf("unknown client = %+v", c)
	}
	if len(first.Connections) != 2 || first.Connections[1].Process != own || first.Connections[0].Process != "未知程序" {
		t.Fatalf("connections = %+v", first.Connections)
	}
	if c := first.Connections[0]; c.Rule != "RuleSet (Google)" || strings.Join(c.Chain, ",") != "香港 1,♻️ 自动选择,"+GroupProxy || c.Network != "tcp" || c.Host != "example.com" || c.Destination == "" {
		t.Fatalf("connection detail = %+v", c)
	}
	if others := OtherClients(); len(others) != 1 || others[0] != own {
		t.Fatalf("other clients = %v", others)
	}

	// Only new bytes are counted. A connection that ends between two samples
	// still has its last bytes counted, and its program stays in the window
	// until it has been quiet for ten minutes.
	mine.info.UploadTotal.Add(30)
	connections.sample(now.Add(time.Second))
	unknown.info.UploadTotal.Add(25)
	statistic.DefaultManager.Leave(unknown)
	connections.sample(now.Add(2 * time.Second))
	second := connections.snapshot()
	if second.Active != 1 || second.Connections[0].Process != own || len(second.Clients) != 2 {
		t.Fatalf("after more traffic = %+v", second)
	}
	if ownClient, other := second.Clients[0], second.Clients[1]; ownClient.Process != own || ownClient.Traffic != 130 || ownClient.Connections != 1 || other.Process != "未知程序" || other.Traffic != 75 || other.Connections != 0 {
		t.Fatalf("clients after one connection ended = %+v", second.Clients)
	}
	connections.sample(now.Add(3 * time.Second))
	if second = connections.snapshot(); second.Clients[1].Traffic != 75 {
		t.Fatalf("an ended connection was counted twice: %+v", second.Clients)
	}
	mine.info.UploadTotal.Add(30)
	statistic.DefaultManager.Leave(mine)
	connections.sample(now.Add(4 * time.Second))
	third := connections.snapshot()
	if third.Active != 0 || len(third.Clients) != 2 || third.Clients[0].Traffic != 160 {
		t.Fatalf("the last bytes of an ended connection were lost: %+v", third)
	}
	connections.sample(now.Add(clientWindow + time.Minute))
	if names := processNames(connections.snapshot()); len(names) != 0 {
		t.Fatalf("quiet programs stayed in the window: %v", names)
	}

	closed := CloseConnections()
	final := connections.snapshot()
	if closed != 0 || final.Active != 0 || len(final.Clients) != 0 || len(final.Connections) != 0 {
		t.Fatalf("closing left %d open; snapshot = %+v", closed, final)
	}
	if others := OtherClients(); len(others) != 0 {
		t.Fatalf("other clients survived a reset: %v", others)
	}
}

func TestMonitorRetriesALookupOnlyWhileItMayStillSucceed(t *testing.T) {
	connections.reset()
	t.Cleanup(func() {
		connections.reset()
		connections.lookup = programOf
	})
	calls := map[string]int{}
	connections.lookup = func(_, source string) (string, bool) {
		calls[source]++
		// Found on the third look; never found; found at once.
		if source == "127.0.0.1:1" && calls[source] < 3 || source == "127.0.0.1:2" {
			return "", false
		}
		return map[string]string{"127.0.0.1:1": "late", "127.0.0.1:3": "app"}[source], false
	}
	now := time.Now()
	for _, source := range []string{"127.0.0.1:1", "127.0.0.1:2", "127.0.0.1:3"} {
		join(t, tracked(source, 0, now))
	}
	for i := 1; i <= 4; i++ {
		connections.sample(now.Add(time.Duration(i) * sampleInterval))
	}
	if calls["127.0.0.1:1"] != 3 || calls["127.0.0.1:2"] != maxAttempts || calls["127.0.0.1:3"] != 1 {
		t.Fatalf("lookups = %v, want 3, %d and 1", calls, maxAttempts)
	}
	if names := processNames(connections.snapshot()); strings.Join(names, "|") != "app|late|未知程序" {
		t.Fatalf("programs = %v", names)
	}
}

func TestMonitorBoundsLookupsPerSample(t *testing.T) {
	connections.reset()
	t.Cleanup(func() {
		connections.reset()
		connections.lookup = programOf
	})
	looked := 0
	connections.lookup = func(_, _ string) (string, bool) {
		looked++
		return "app", false
	}
	now := time.Now()
	for port := 2000; port < 2000+resolveBatch+8; port++ {
		join(t, tracked(fmt.Sprintf("127.0.0.1:%d", port), 0, now))
	}
	connections.sample(now)
	if looked != resolveBatch {
		t.Fatalf("%d lookups in one sample, want %d", looked, resolveBatch)
	}
	connections.sample(now.Add(sampleInterval))
	if looked != resolveBatch+8 {
		t.Fatalf("%d lookups after two samples, want %d", looked, resolveBatch+8)
	}
}

func TestProgramOfRejectsUnusableAddresses(t *testing.T) {
	for _, source := range []string{"", "127.0.0.1", "127.0.0.1:http", "example.com:80", "127.0.0.1:-1"} {
		if name, _ := programOf("tcp", source); name != "" {
			t.Errorf("%q resolved to %q", source, name)
		}
	}
	if name, _ := programOf("icmp", "127.0.0.1:80"); name != "" {
		t.Errorf("an unsupported network resolved to %q", name)
	}
	// A port nothing listens on has no program.
	if name, _ := programOf("tcp", "127.0.0.1:1"); name != "" {
		t.Errorf("a closed port resolved to %q", name)
	}
}

func TestSnapshotStaysSortedAndBounded(t *testing.T) {
	connections.reset()
	t.Cleanup(connections.reset)
	base := time.Now()
	for i := 0; i < maxConnections+20; i++ {
		join(t, tracked("127.0.0.1:1", int64(maxConnections-i), base.Add(-time.Duration(i)*time.Second)))
	}
	snapshot := connections.snapshot()
	if snapshot.Active != maxConnections+20 || len(snapshot.Connections) != maxConnections {
		t.Fatalf("active = %d listed = %d", snapshot.Active, len(snapshot.Connections))
	}
	if !sort.SliceIsSorted(snapshot.Connections, func(i, j int) bool { return snapshot.Connections[i].Start.After(snapshot.Connections[j].Start) }) {
		t.Fatal("connections are not newest first")
	}
}
