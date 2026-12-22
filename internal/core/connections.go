package core

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/component/process"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

const (
	// A program stays in the summary this long after its last byte through fly.
	clientWindow = 10 * time.Minute
	// How often live connections are looked at. Most connections last a few
	// hundred milliseconds, so a slower look would miss many of them; looking
	// costs a pass over the core's own table, nothing more.
	sampleInterval = 100 * time.Millisecond
	// Looking a connection's program up reads the system's socket table, so only
	// this many new connections are attributed per sample, whatever a browser opens.
	resolveBatch = 32
	// A connection whose program cannot be found is tried this many times: it
	// may have been seen in the moment its socket was already gone.
	maxAttempts = 3
	// One snapshot reports at most this many connections.
	maxConnections = 300
)

// Connection is one live connection through the proxy, as the console lists it.
type Connection struct {
	ID          string    `json:"id"`
	Process     string    `json:"process"`
	Browser     bool      `json:"browser"`
	Network     string    `json:"network"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Host        string    `json:"host"`
	Rule        string    `json:"rule"`
	Chain       []string  `json:"chain"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	Start       time.Time `json:"start"`
}

// Client is one program that sent traffic through fly inside the summary window.
type Client struct {
	Process     string    `json:"process"`
	Browser     bool      `json:"browser"`
	Connections int       `json:"connections"` // live right now
	Peak        int       `json:"peak"`        // the most at any one sample
	Traffic     int64     `json:"traffic"`     // bytes inside the window
	LastSeen    time.Time `json:"last_seen"`
	Hosts       []string  `json:"hosts"` // the latest destinations, at most three
}

// Connections is what the console shows about who is using fly.
type Connections struct {
	Connections []Connection `json:"connections"`
	Clients     []Client     `json:"clients"`
	Active      int          `json:"active"`
	Upload      int64        `json:"upload_total"`
	Download    int64        `json:"download_total"`
}

// watched is what the monitor remembers about one connection it has seen.
type watched struct {
	tracker  statistic.Tracker // kept to read the final byte counts after it ends
	process  string            // the program's name as shown; empty while unknown
	browser  bool
	attempts int   // lookups made so far
	resolved bool  // the program is known
	upload   int64 // bytes counted so far
	download int64
	source   string // the local socket, which identifies the program
	network  string
}

type clientState struct {
	client Client
	hosts  []string
}

// monitor attributes live connections to programs and keeps a window of who used
// the proxy. It only reads the core's own statistics.
type monitor struct {
	mu      sync.Mutex
	watched map[string]*watched
	clients map[string]*clientState // by program name; "" is an unknown program
	lookup  func(network, source string) (string, bool)
}

var connections = newMonitor()

func newMonitor() *monitor {
	return &monitor{watched: map[string]*watched{}, clients: map[string]*clientState{}, lookup: programOf}
}

// WatchConnections starts the sampling; it returns when ctx ends.
func WatchConnections(ctx context.Context) {
	connections.sample(time.Now())
	tick := time.NewTicker(sampleInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			connections.sample(now)
		}
	}
}

// ConnectionsSnapshot reports the live connections and the summary window.
func ConnectionsSnapshot() Connections { return connections.snapshot() }

// OtherClients names the programs in the window that are not browsers, busiest
// first. fly never stops them; the list only lets the user see them.
func OtherClients() []string { return connections.others() }

// CloseConnections closes every live connection and starts an empty summary
// window. It returns how many were open.
func CloseConnections() int {
	Runtime.RLock()
	defer Runtime.RUnlock()
	closed := 0
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		_ = c.Close()
		closed++
		return true
	})
	connections.reset()
	return closed
}

// CloseConnection closes exactly one matching tracker. A stale ID never
// falls back to closing all connections.
func CloseConnection(id string) bool {
	Runtime.RLock()
	defer Runtime.RUnlock()
	closed := false
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		if c.ID() != id {
			return true
		}
		closed = c.Close() == nil
		return false
	})
	return closed
}

type liveEntry struct {
	info *statistic.TrackerInfo
	w    *watched
}

// sample looks at the live connections once: new ones learn their program,
// everyone's new bytes go to their program, and the ones that ended since the
// last sample have their last bytes counted before being forgotten.
func (m *monitor) sample(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries := make([]liveEntry, 0, 64)
	present := map[string]bool{}
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		info := c.Info()
		if info == nil || info.Metadata == nil {
			return true
		}
		id := info.UUID.String()
		present[id] = true
		w := m.watched[id]
		if w == nil {
			w = &watched{tracker: c, source: info.Metadata.SourceAddress(), network: networkOf(info.Metadata)}
			m.watched[id] = w
		}
		entries = append(entries, liveEntry{info, w})
		return true
	})
	live := map[string]int{}
	traffic := map[string]int64{}
	hosts := map[string]string{}
	for id, w := range m.watched {
		if !present[id] {
			m.count(w, traffic)
			delete(m.watched, id)
		}
	}
	// A new connection learns its program first, so its bytes count for it at once.
	for resolved, i := 0, 0; i < len(entries) && resolved < resolveBatch; i++ {
		w := entries[i].w
		if !w.resolved && w.attempts < maxAttempts {
			w.attempts++
			w.resolve(m.lookup)
			resolved++
		}
	}
	for _, e := range entries {
		w := e.w
		up, down := e.info.UploadTotal.Load(), e.info.DownloadTotal.Load()
		if delta := up - w.upload + down - w.download; delta > 0 {
			traffic[w.process] += delta
		}
		w.upload, w.download = up, down
		live[w.process]++
		hosts[w.process] = destinationHost(e.info.Metadata)
	}
	m.summarise(now, live, traffic, hosts)
}

// count books the bytes a connection moved since it was last looked at.
func (m *monitor) count(w *watched, traffic map[string]int64) {
	info := w.tracker.Info()
	if info == nil {
		return
	}
	if delta := info.UploadTotal.Load() - w.upload + info.DownloadTotal.Load() - w.download; delta > 0 {
		traffic[w.process] += delta
	}
}

func (m *monitor) summarise(now time.Time, live map[string]int, traffic map[string]int64, hosts map[string]string) {
	for name, state := range m.clients {
		state.client.Connections = live[name]
	}
	for name, count := range live {
		state := m.client(name)
		state.client.Connections = count
		if count > state.client.Peak {
			state.client.Peak = count
		}
		state.client.LastSeen = now
	}
	for name, delta := range traffic {
		state := m.client(name)
		state.client.Traffic += delta
		state.client.LastSeen = now
	}
	for name, host := range hosts {
		if host != "" {
			m.client(name).noteHost(host)
		}
	}
	for name, state := range m.clients {
		if live[name] == 0 && now.Sub(state.client.LastSeen) > clientWindow {
			delete(m.clients, name)
		}
	}
}

func (m *monitor) snapshot() Connections {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Connections{Connections: []Connection{}, Clients: []Client{}}
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		info := c.Info()
		if info == nil || info.Metadata == nil {
			return true
		}
		out.Active++
		if len(out.Connections) >= maxConnections {
			return true
		}
		conn := Connection{
			ID: info.UUID.String(), Process: "未知程序", Network: networkOf(info.Metadata),
			Source: info.Metadata.SourceAddress(), Destination: info.Metadata.RemoteAddress(),
			Host: destinationHost(info.Metadata), Rule: ruleName(info), Chain: chainOf(info),
			Upload: info.UploadTotal.Load(), Download: info.DownloadTotal.Load(), Start: info.Start,
		}
		if w := m.watched[info.UUID.String()]; w != nil && w.process != "" {
			conn.Process, conn.Browser = w.process, w.browser
		}
		out.Connections = append(out.Connections, conn)
		return true
	})
	sort.SliceStable(out.Connections, func(i, j int) bool { return out.Connections[i].Start.After(out.Connections[j].Start) })
	for _, state := range m.clients {
		client := state.client
		client.Hosts = append([]string{}, state.hosts...)
		out.Clients = append(out.Clients, client)
	}
	sort.SliceStable(out.Clients, func(i, j int) bool {
		if out.Clients[i].Traffic != out.Clients[j].Traffic {
			return out.Clients[i].Traffic > out.Clients[j].Traffic
		}
		return out.Clients[i].Process < out.Clients[j].Process
	})
	out.Upload, out.Download = statistic.DefaultManager.Total()
	return out
}

func (m *monitor) others() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	busiest := make([]Client, 0, len(m.clients))
	for name, state := range m.clients {
		if name != "" && !state.client.Browser {
			busiest = append(busiest, state.client)
		}
	}
	sort.SliceStable(busiest, func(i, j int) bool {
		if busiest[i].Traffic != busiest[j].Traffic {
			return busiest[i].Traffic > busiest[j].Traffic
		}
		return busiest[i].Process < busiest[j].Process
	})
	out := []string{}
	for _, client := range busiest {
		out = append(out, client.Process)
	}
	return out
}

func (m *monitor) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.watched = map[string]*watched{}
	m.clients = map[string]*clientState{}
}

// client returns the summary of a program, creating it on first sight.
func (m *monitor) client(name string) *clientState {
	state, ok := m.clients[name]
	if !ok {
		browser := name != "" && browsers[strings.ToLower(name)]
		state = &clientState{client: Client{Process: displayName(name), Browser: browser, Hosts: []string{}}}
		m.clients[name] = state
	}
	return state
}

// noteHost keeps the newest destinations at the front, three at most.
func (s *clientState) noteHost(host string) {
	for i, known := range s.hosts {
		if known == host {
			s.hosts = append(s.hosts[:i], s.hosts[i+1:]...)
			break
		}
	}
	s.hosts = append([]string{host}, s.hosts...)
	if len(s.hosts) > 3 {
		s.hosts = s.hosts[:3]
	}
}

// resolve names the program behind a connection, if the system still knows it.
func (w *watched) resolve(lookup func(network, source string) (string, bool)) {
	w.process, w.browser = lookup(w.network, w.source)
	w.resolved = w.process != ""
}

// programOf names the program that owns a local socket. It returns "" when the
// program cannot be found: the connection may already be gone, or the system
// does not allow looking it up.
func programOf(network, source string) (string, bool) {
	host, portText, err := net.SplitHostPort(source)
	if err != nil {
		return "", false
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return "", false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "", false
	}
	_, path, err := process.FindProcessName(network, ip, port)
	if err != nil {
		return "", false
	}
	return cleanProgram(path)
}

// cleanProgram reduces an executable path to the name a person knows the program
// by, and says whether it is a web browser.
func cleanProgram(path string) (string, bool) {
	name := filepath.Base(path)
	if name == "/" || name == "." || name == ".." {
		return "", false // no executable to name
	}
	name = strings.TrimSuffix(name, ".exe")
	if name == "com.apple.WebKit.Networking" {
		return "Safari", true // Safari does its networking from this helper
	}
	if base, _, found := strings.Cut(name, " Helper"); found {
		name = base // "Google Chrome Helper (Renderer)" belongs to Google Chrome
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	return name, browsers[strings.ToLower(name)]
}

// browsers are the executable names fly treats as browsers; anything else shows
// up in the list of other programs.
var browsers = map[string]bool{
	"google chrome": true, "chrome": true, "safari": true, "firefox": true, "mozilla firefox": true,
	"microsoft edge": true, "msedge": true, "arc": true, "brave browser": true, "brave": true,
	"chromium": true, "opera": true, "vivaldi": true, "orion": true, "duckduckgo": true,
	"waterfox": true, "librewolf": true, "zen": true, "dia": true, "comet": true,
	"thorium": true, "iron": true, "slimjet": true, "edge": true,
}

func networkOf(m *C.Metadata) string {
	if m.NetWork == C.UDP {
		return "udp"
	}
	return "tcp"
}

func ruleName(info *statistic.TrackerInfo) string {
	switch {
	case info.Rule == "":
		return ""
	case info.RulePayload != "":
		return info.Rule + " (" + info.RulePayload + ")"
	default:
		return info.Rule
	}
}

func chainOf(info *statistic.TrackerInfo) []string {
	chain := make([]string, 0, len(info.Chain))
	for _, name := range info.Chain {
		chain = append(chain, name)
	}
	return chain
}

func destinationHost(m *C.Metadata) string {
	if m.Host != "" {
		return m.Host
	}
	return m.RemoteAddress()
}

func displayName(name string) string {
	if name == "" {
		return "未知程序"
	}
	return name
}
