// Package doctor explains the surroundings fly runs in. Every check only reads and
// changes nothing; each finding says what was seen and, when it matters, what to do.
package doctor

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Level says how much a finding matters.
type Level string

const (
	OK      Level = "ok"
	Info    Level = "info"
	Warning Level = "warning"
)

// Finding is the result of one check.
type Finding struct {
	Check  string `json:"check"`
	Level  Level  `json:"level"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Advice string `json:"advice,omitempty"`
}

// ProxySettings are the proxies the system is set to use, each as "host:port" or
// empty when it is off.
type ProxySettings struct {
	HTTP  string
	HTTPS string
	SOCKS string
	PAC   bool
}

// System is what the checks look at. The functions let a test supply its own.
type System struct {
	ProxyPort int                                                      // fly's own proxy port
	Proxy     func() (ProxySettings, error)                            // the system's proxy settings
	Lookup    func(ctx context.Context, host string) ([]string, error) // the system resolver
	Env       []string                                                 // the environment fly was started in
	NodeHosts []string                                                 // hostnames of the subscription's nodes
	Ports     []int                                                    // ports that should be free; none while fly runs
	Holds     func(port int) bool                                      // whether something listens on a port
}

// LocalSystem looks at this machine. env is the environment fly was started in.
func LocalSystem(env []string) System {
	return System{
		Proxy: systemProxy,
		Lookup: func(ctx context.Context, host string) ([]string, error) {
			return net.DefaultResolver.LookupHost(ctx, host)
		},
		Env: env,
		Holds: func(port int) bool {
			l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
			if err != nil {
				return true
			}
			_ = l.Close()
			return false
		},
	}
}

// systemProxy reads the proxy settings macOS keeps, the ones System Settings
// shows. Other systems are reported as unknown rather than guessed.
func systemProxy() (ProxySettings, error) {
	if runtime.GOOS != "darwin" {
		return ProxySettings{}, fmt.Errorf("此系统上不检查系统代理")
	}
	out, err := exec.Command("scutil", "--proxy").Output()
	if err != nil {
		return ProxySettings{}, err
	}
	return parseProxySettings(out), nil
}

// parseProxySettings reads what "scutil --proxy" prints: lines of "key : value".
func parseProxySettings(out []byte) ProxySettings {
	values := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, found := strings.Cut(line, " : ")
		if !found {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	settings := ProxySettings{PAC: values["ProxyAutoConfigEnable"] == "1"}
	for _, entry := range []struct {
		enable, host, port string
		target             *string
	}{{"HTTPEnable", "HTTPProxy", "HTTPPort", &settings.HTTP}, {"HTTPSEnable", "HTTPSProxy", "HTTPSPort", &settings.HTTPS}, {"SOCKSEnable", "SOCKSProxy", "SOCKSPort", &settings.SOCKS}} {
		if values[entry.enable] == "1" && values[entry.host] != "" && values[entry.port] != "" {
			*entry.target = net.JoinHostPort(values[entry.host], values[entry.port])
		}
	}
	return settings
}

// fakeIPRange is where Clash-style tools hand out fake answers.
var fakeIPRange = netip.MustParsePrefix("198.18.0.0/15")

// Run performs every check and returns the findings in a fixed order. A check that
// cannot look at something says so instead of staying silent.
func Run(ctx context.Context, system System) []Finding {
	findings := []Finding{systemProxyCheck(system)}
	if len(system.Ports) > 0 {
		findings = append(findings, portsCheck(system))
	}
	return append(findings, envProxyCheck(system), fakeIPCheck(ctx, system))
}

// pointsToFly reports whether any of the addresses is this machine's name for
// fly's proxy port. An address is "host:port" as the system proxy settings keep
// it, or a URL as an environment variable spells it.
func pointsToFly(addresses []string, port int) bool {
	if port <= 0 {
		return false
	}
	for _, address := range addresses {
		if strings.Contains(address, "://") {
			if u, err := url.Parse(address); err == nil {
				address = u.Host
			}
		}
		host, portText, err := net.SplitHostPort(address)
		if err == nil && portText == fmt.Sprint(port) && (host == "127.0.0.1" || strings.EqualFold(host, "localhost") || host == "::1") {
			return true
		}
	}
	return false
}

func systemProxyCheck(system System) Finding {
	finding := Finding{Check: "system-proxy", Level: OK, Title: "系统代理未开启"}
	settings, err := system.Proxy()
	if err != nil {
		finding.Level, finding.Title, finding.Detail = Info, "无法读取系统代理设置", err.Error()
		return finding
	}
	var names, addresses []string
	for _, entry := range []struct{ name, address string }{{"HTTP", settings.HTTP}, {"HTTPS", settings.HTTPS}, {"SOCKS", settings.SOCKS}} {
		if entry.address == "" {
			continue
		}
		names = append(names, entry.name)
		if !slices.Contains(addresses, entry.address) {
			addresses = append(addresses, entry.address)
		}
	}
	switch {
	case len(addresses) == 0 && settings.PAC:
		finding.Level, finding.Title = Info, "系统代理使用自动配置（PAC）"
		finding.Detail = "哪些地址走代理由那份配置决定，fly 不读取它。"
	case pointsToFly(addresses, system.ProxyPort):
		finding.Level, finding.Title = Warning, "系统代理指向 fly"
		finding.Detail = strings.Join(names, " / ") + " 代理设成了 " + strings.Join(addresses, "，") + "。"
		finding.Advice = "fly 的设计是由浏览器插件按需切换。系统代理指向 fly 时，这台电脑上遵守系统代理的程序都会经过 fly；如果不是有意的，在「系统设置 › 网络 › 代理」里关掉。"
	case len(addresses) > 0:
		finding.Level, finding.Title = Info, "系统代理指向其它程序"
		finding.Detail = strings.Join(names, " / ") + " 代理：" + strings.Join(addresses, "，") + "，不是 fly。"
	}
	return finding
}

func portsCheck(system System) Finding {
	finding := Finding{Check: "ports", Level: OK, Title: "配置的端口都空闲"}
	var busy []string
	for _, port := range system.Ports {
		if system.Holds(port) {
			busy = append(busy, fmt.Sprint(port))
		}
	}
	if len(busy) > 0 {
		finding.Level, finding.Title = Warning, "端口已被占用"
		finding.Detail = "这些端口上已经有程序在监听：" + strings.Join(busy, "，")
		finding.Advice = "用 fly init --port <代理端口> --admin 127.0.0.1:<管理端口> 换一组空闲端口。"
	}
	return finding
}

func envProxyCheck(system System) Finding {
	finding := Finding{Check: "env-proxy", Level: OK, Title: "启动环境里没有代理变量"}
	var others, mine []string
	for _, entry := range system.Env {
		name, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		switch strings.ToLower(name) {
		case "http_proxy", "https_proxy", "all_proxy":
		default:
			continue
		}
		address := addressOf(value)
		if pointsToFly([]string{address}, system.ProxyPort) {
			mine = append(mine, name+"="+address)
		} else {
			others = append(others, name+"="+address)
		}
	}
	switch {
	case len(mine) > 0:
		finding.Level, finding.Title = Warning, "启动环境里的代理变量指向 fly"
		finding.Detail = strings.Join(mine, "，")
		finding.Advice = "在这个环境里启动的其它程序会继承它，把流量送进 fly。把变量从 shell 配置里去掉，或改成别的代理。"
	case len(others) > 0:
		finding.Level, finding.Title = Info, "启动环境里有代理变量"
		finding.Detail = strings.Join(others, "，")
		finding.Advice = "fly 自己的下载不使用它们；在同一个环境里启动的多数命令行工具会使用。"
	}
	return finding
}

func fakeIPCheck(ctx context.Context, system System) Finding {
	finding := Finding{Check: "fake-ip", Level: OK, Title: "系统 DNS 没有返回 fake-ip"}
	if len(system.NodeHosts) == 0 {
		finding.Level, finding.Title = Info, "没有可检查的节点域名"
		finding.Detail = "还没有加载订阅，或者节点都用 IP 地址。"
		return finding
	}
	hosts := system.NodeHosts
	if len(hosts) > 3 {
		hosts = hosts[:3]
	}
	var hijacked, failed []string
	for _, host := range hosts {
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		ips, err := system.Lookup(lookupCtx, host)
		cancel()
		if err != nil {
			failed = append(failed, host)
			continue
		}
		for _, ip := range ips {
			if addr, err := netip.ParseAddr(ip); err == nil && fakeIPRange.Contains(addr.Unmap()) {
				hijacked = append(hijacked, host+" → "+ip)
				break
			}
		}
	}
	switch {
	case len(hijacked) > 0:
		finding.Level, finding.Title = Warning, "节点域名被解析成了 fake-ip"
		finding.Detail = "系统 DNS 把 " + strings.Join(hijacked, "，") + "。"
		finding.Advice = "这是另一个开着 TUN 的代理工具（常见的是 Clash Verge）在接管 DNS。fly 用订阅自带的 DNS 解析节点域名时不受影响；没有自带 DNS 的订阅会连不上节点。两个工具同时运行时，先确认这是不是你想要的。"
	case len(failed) > 0:
		finding.Level, finding.Title = Info, "无法用系统 DNS 解析节点域名"
		finding.Detail = strings.Join(failed, "，") + "；可能是断网，或系统 DNS 不可用。"
	}
	return finding
}

// addressOf keeps only the scheme, host and port of a proxy address. A user name or
// password in it is never shown.
func addressOf(value string) string {
	value = strings.TrimSpace(value)
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return "（无法识别）"
	}
	return u.Scheme + "://" + u.Host
}
