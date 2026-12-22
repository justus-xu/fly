package doctor

import (
	"context"
	"errors"
	"net"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// findingsOf runs every check and indexes the findings by check name.
func findingsOf(system System) map[string]Finding {
	got := map[string]Finding{}
	for _, f := range Run(context.Background(), system) {
		got[f.Check] = f
	}
	return got
}

// lookups answers host lookups from a table and records the hosts asked for;
// hosts missing from the table fail. Every lookup must carry a deadline, so a
// stuck resolver cannot hold the check.
func lookups(table map[string][]string, asked *[]string) func(context.Context, string) ([]string, error) {
	return func(ctx context.Context, host string) ([]string, error) {
		if _, ok := ctx.Deadline(); !ok {
			return nil, errors.New("lookup without a deadline")
		}
		if asked != nil {
			*asked = append(*asked, host)
		}
		ips, ok := table[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		return ips, nil
	}
}

// quiet is a machine with nothing to report.
func quiet() System {
	return System{
		Proxy:     func() (ProxySettings, error) { return ProxySettings{}, nil },
		Lookup:    lookups(nil, nil),
		ProxyPort: 7888,
	}
}

func TestSystemProxyCheck(t *testing.T) {
	for _, tc := range []struct {
		name     string
		port     int
		settings ProxySettings
		err      error
		level    Level
		title    string
		detail   string
	}{
		{name: "off", port: 7888, level: OK, title: "系统代理未开启"},
		{name: "pac only", port: 7888, settings: ProxySettings{PAC: true}, level: Info, title: "系统代理使用自动配置（PAC）", detail: "哪些地址走代理由那份配置决定，fly 不读取它。"},
		{name: "fly", port: 7888, settings: ProxySettings{HTTP: "127.0.0.1:7888", HTTPS: "127.0.0.1:7888"}, level: Warning, title: "系统代理指向 fly", detail: "HTTP / HTTPS 代理设成了 127.0.0.1:7888。"},
		{name: "fly under its other names", port: 7888, settings: ProxySettings{SOCKS: "localhost:7888", HTTP: "[::1]:7888"}, level: Warning, title: "系统代理指向 fly", detail: "HTTP / SOCKS 代理设成了 [::1]:7888，localhost:7888。"},
		{name: "fly beside another program", port: 7888, settings: ProxySettings{HTTP: "127.0.0.1:7888", SOCKS: "127.0.0.1:7897"}, level: Warning, title: "系统代理指向 fly", detail: "HTTP / SOCKS 代理设成了 127.0.0.1:7888，127.0.0.1:7897。"},
		{name: "another program", port: 7888, settings: ProxySettings{HTTP: "127.0.0.1:7897", HTTPS: "127.0.0.1:7897", SOCKS: "127.0.0.1:7897"}, level: Info, title: "系统代理指向其它程序", detail: "HTTP / HTTPS / SOCKS 代理：127.0.0.1:7897，不是 fly。"},
		{name: "another machine on fly's port number", port: 7888, settings: ProxySettings{HTTP: "192.168.1.2:7888"}, level: Info, title: "系统代理指向其它程序", detail: "HTTP 代理：192.168.1.2:7888，不是 fly。"},
		{name: "fly's own port unknown", port: 0, settings: ProxySettings{HTTP: "127.0.0.1:7888"}, level: Info, title: "系统代理指向其它程序", detail: "HTTP 代理：127.0.0.1:7888，不是 fly。"},
		{name: "unreadable", port: 7888, err: errors.New("scutil: exit status 1"), level: Info, title: "无法读取系统代理设置", detail: "scutil: exit status 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			system := quiet()
			system.ProxyPort = tc.port
			system.Proxy = func() (ProxySettings, error) { return tc.settings, tc.err }
			got := findingsOf(system)["system-proxy"]
			if got.Level != tc.level || got.Title != tc.title || got.Detail != tc.detail {
				t.Fatalf("finding = %+v\nwant level %s, title %q, detail %q", got, tc.level, tc.title, tc.detail)
			}
			if tc.level == Warning && got.Advice == "" {
				t.Fatal("a warning without advice")
			}
		})
	}
}

func TestParseProxySettingsReadsScutilOutput(t *testing.T) {
	// What "scutil --proxy" prints on a Mac whose system proxy is another program.
	const output = `<dictionary> {
  ExceptionsList : <array> {
    0 : 127.0.0.1
    1 : 192.168.0.0/16
    2 : localhost
    3 : *.local
  }
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7897
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7897
  HTTPSProxy : 127.0.0.1
  ProxyAutoConfigEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 7897
  SOCKSProxy : 127.0.0.1
}
`
	want := ProxySettings{HTTP: "127.0.0.1:7897", HTTPS: "127.0.0.1:7897", SOCKS: "127.0.0.1:7897"}
	if got := parseProxySettings([]byte(output)); got != want {
		t.Fatalf("parsed = %+v, want %+v", got, want)
	}
	for _, tc := range []struct {
		name   string
		output string
		want   ProxySettings
	}{
		{"nothing", "", ProxySettings{}},
		{"automatic configuration", "  ProxyAutoConfigEnable : 1\n", ProxySettings{PAC: true}},
		// A proxy that is switched off, or whose port is missing, is not in use.
		{"switched off", "  HTTPEnable : 0\n  HTTPProxy : 127.0.0.1\n  HTTPPort : 7897\n", ProxySettings{}},
		{"without a port", "  HTTPEnable : 1\n  HTTPProxy : 127.0.0.1\n", ProxySettings{}},
		{"an address with spaces", "  HTTPSEnable : 1\n  HTTPSProxy : 127.0.0.1\n  HTTPSPort : 7897 \n", ProxySettings{HTTPS: "127.0.0.1:7897"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseProxySettings([]byte(tc.output)); got != tc.want {
				t.Fatalf("parsed = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPortsAreCheckedOnlyWhenAsked(t *testing.T) {
	busy, free := quiet(), quiet()
	busy.Ports, busy.Holds = []int{7888, 7889}, func(port int) bool { return port == 7888 }
	got := findingsOf(busy)["ports"]
	if got.Level != Warning || got.Title != "端口已被占用" || got.Detail != "这些端口上已经有程序在监听：7888" || !strings.Contains(got.Advice, "fly init") {
		t.Fatalf("finding = %+v", got)
	}
	free.Ports, free.Holds = []int{7888, 7889}, func(int) bool { return false }
	if got := findingsOf(free)["ports"]; got.Level != OK || got.Title != "配置的端口都空闲" {
		t.Fatalf("finding = %+v", got)
	}
	// While fly runs, its ports are its own; nothing is probed then.
	system := quiet()
	system.Holds = func(port int) bool {
		t.Errorf("port %d was probed although none was given", port)
		return false
	}
	if got, found := findingsOf(system)["ports"]; found {
		t.Fatalf("a ports check appeared unasked: %+v", got)
	}
}

func TestEnvProxyCheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		env    []string
		level  Level
		title  string
		detail string
	}{
		{name: "none", env: []string{"PATH=/usr/bin", "HOME=/Users/x", "NO_PROXY=localhost"}, level: OK, title: "启动环境里没有代理变量"},
		{
			// Any letter case and either spelling of fly's address count; a user
			// name or password is never repeated.
			name:  "fly",
			env:   []string{"HTTPS_PROXY=http://127.0.0.1:7888", "http_proxy=127.0.0.1:7888", "ALL_PROXY=socks5://u:secret@localhost:7888", "NO_PROXY=localhost", "PATH=/usr/bin"},
			level: Warning, title: "启动环境里的代理变量指向 fly",
			detail: "HTTPS_PROXY=http://127.0.0.1:7888，http_proxy=http://127.0.0.1:7888，ALL_PROXY=socks5://localhost:7888",
		},
		{name: "another program", env: []string{"all_proxy=socks5://127.0.0.1:7897", "no_proxy=*"}, level: Info, title: "启动环境里有代理变量", detail: "all_proxy=socks5://127.0.0.1:7897"},
		{name: "fly beside another program", env: []string{"ALL_PROXY=socks5://127.0.0.1:7897", "HTTP_PROXY=127.0.0.1:7888"}, level: Warning, title: "启动环境里的代理变量指向 fly", detail: "HTTP_PROXY=http://127.0.0.1:7888"},
		{name: "unreadable address", env: []string{"HTTPS_PROXY=http://[::1"}, level: Info, title: "启动环境里有代理变量", detail: "HTTPS_PROXY=（无法识别）"},
		{name: "not a setting", env: []string{"HTTPS_PROXY", "=http://127.0.0.1:7888"}, level: OK, title: "启动环境里没有代理变量"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			system := quiet()
			system.Env = tc.env
			got := findingsOf(system)["env-proxy"]
			if got.Level != tc.level || got.Title != tc.title || got.Detail != tc.detail {
				t.Fatalf("finding = %+v\nwant level %s, title %q, detail %q", got, tc.level, tc.title, tc.detail)
			}
			if strings.Contains(got.Detail+got.Advice, "secret") || strings.Contains(got.Detail, "u@") {
				t.Fatalf("credentials repeated: %+v", got)
			}
		})
	}
}

func TestFakeIPCheck(t *testing.T) {
	table := map[string][]string{
		"a.example": {"198.18.0.29"},
		"b.example": {"1.2.3.4"},
		"c.example": {"203.0.113.7", "2001:db8::1"},
		"d.example": {"::ffff:198.18.5.5"}, // the same range as an IPv4-mapped address
		"e.example": {"198.19.255.254"},    // the top of the range
		"f.example": {"198.20.0.1"},        // just outside it
	}
	for _, tc := range []struct {
		name   string
		hosts  []string
		level  Level
		title  string
		detail string
	}{
		{name: "no nodes to check", level: Info, title: "没有可检查的节点域名", detail: "还没有加载订阅，或者节点都用 IP 地址。"},
		{name: "hijacked", hosts: []string{"a.example"}, level: Warning, title: "节点域名被解析成了 fake-ip", detail: "系统 DNS 把 a.example → 198.18.0.29。"},
		{name: "hijacked through IPv6", hosts: []string{"d.example"}, level: Warning, title: "节点域名被解析成了 fake-ip", detail: "系统 DNS 把 d.example → ::ffff:198.18.5.5。"},
		{name: "both ends of the range", hosts: []string{"a.example", "e.example"}, level: Warning, title: "节点域名被解析成了 fake-ip", detail: "系统 DNS 把 a.example → 198.18.0.29，e.example → 198.19.255.254。"},
		{name: "clean", hosts: []string{"b.example", "c.example", "f.example"}, level: OK, title: "系统 DNS 没有返回 fake-ip"},
		{name: "unresolvable", hosts: []string{"gone.example"}, level: Info, title: "无法用系统 DNS 解析节点域名", detail: "gone.example；可能是断网，或系统 DNS 不可用。"},
		{name: "a hijack outranks a failure", hosts: []string{"gone.example", "a.example"}, level: Warning, title: "节点域名被解析成了 fake-ip", detail: "系统 DNS 把 a.example → 198.18.0.29。"},
		{name: "a failure beside clean answers", hosts: []string{"b.example", "gone.example"}, level: Info, title: "无法用系统 DNS 解析节点域名", detail: "gone.example；可能是断网，或系统 DNS 不可用。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			system := quiet()
			system.NodeHosts = tc.hosts
			system.Lookup = lookups(table, nil)
			got := findingsOf(system)["fake-ip"]
			if got.Level != tc.level || got.Title != tc.title || got.Detail != tc.detail {
				t.Fatalf("finding = %+v\nwant level %s, title %q, detail %q", got, tc.level, tc.title, tc.detail)
			}
			if tc.level == Warning && !strings.Contains(got.Advice, "TUN") {
				t.Fatalf("the advice should name the cause: %+v", got)
			}
		})
	}
	// Three nodes say enough; a long subscription costs three lookups.
	var asked []string
	system := quiet()
	system.NodeHosts, system.Lookup = []string{"a.example", "b.example", "c.example", "f.example"}, lookups(table, &asked)
	if got := findingsOf(system)["fake-ip"]; got.Level != Warning || !slices.Equal(asked, []string{"a.example", "b.example", "c.example"}) {
		t.Fatalf("asked %v, finding = %+v", asked, got)
	}
}

func TestRunKeepsAFixedOrderAndCompleteFindings(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // a request that already ended must not hang on a lookup
	system := quiet()
	system.Ports, system.Holds, system.NodeHosts = []int{7888, 7889}, func(int) bool { return false }, []string{"a.example"}
	system.Lookup = lookups(map[string][]string{"a.example": {"198.18.0.1"}}, nil)
	want := []string{"system-proxy", "ports", "env-proxy", "fake-ip"}
	order := []string{}
	for _, f := range Run(ctx, system) {
		order = append(order, f.Check)
		if f.Title == "" || (f.Level != OK && f.Level != Info && f.Level != Warning) {
			t.Errorf("incomplete finding %+v", f)
		}
		if f.Level != OK && f.Detail == "" {
			t.Errorf("nothing said about %+v", f)
		}
		if f.Level == Warning && f.Advice == "" {
			t.Errorf("a warning without advice: %+v", f)
		}
	}
	if !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	system.Ports = nil
	order = order[:0]
	for _, f := range Run(ctx, system) {
		order = append(order, f.Check)
	}
	if !slices.Equal(order, []string{"system-proxy", "env-proxy", "fake-ip"}) {
		t.Fatalf("order without ports = %v", order)
	}
}

func TestAddressOfKeepsNoCredentials(t *testing.T) {
	for value, want := range map[string]string{
		"http://user:secret@127.0.0.1:7888":   "http://127.0.0.1:7888",
		"127.0.0.1:7888":                      "http://127.0.0.1:7888",
		" socks5h://127.0.0.1:1080 ":          "socks5h://127.0.0.1:1080",
		"https://proxy.example.com/a/b?c=d#e": "https://proxy.example.com",
		"https://[::1]:8080":                  "https://[::1]:8080",
		"http://[::1":                         "（无法识别）",
		"":                                    "（无法识别）",
		"http://":                             "（无法识别）",
	} {
		if got := addressOf(value); got != want {
			t.Errorf("%q → %q, want %q", value, got, want)
		}
	}
}

func TestLocalSystemLooksAtThisMachine(t *testing.T) {
	system := LocalSystem([]string{"HTTPS_PROXY=http://127.0.0.1:7888"})
	if !slices.Equal(system.Env, []string{"HTTPS_PROXY=http://127.0.0.1:7888"}) {
		t.Fatalf("environment = %v", system.Env)
	}
	if _, err := system.Proxy(); runtime.GOOS == "darwin" && err != nil {
		t.Fatalf("scutil --proxy: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if !system.Holds(port) {
		t.Errorf("port %d is held by this test but reported free", port)
	}
	_ = listener.Close()
	if system.Holds(port) {
		t.Errorf("port %d was released but reported held", port)
	}
	if _, err := system.Lookup(context.Background(), "localhost"); err != nil {
		t.Errorf("the system resolver: %v", err)
	}
}
