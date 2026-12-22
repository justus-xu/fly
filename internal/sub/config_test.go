package sub

import (
	"context"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func keys(n *yaml.Node) []string {
	var out []string
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, n.Content[i].Value)
	}
	return out
}

func items(n *yaml.Node) []string {
	var out []string
	for _, item := range n.Content {
		out = append(out, item.Value)
	}
	return out
}

func TestParseSubscriptionReportsWhatWasLeftOut(t *testing.T) {
	body := []byte(`mixed-port: 7890
allow-lan: true
tun: {enable: true}
external-controller: 127.0.0.1:9090
secret: "s3cret"
proxies:
  - {name: a, type: http, server: 127.0.0.1, port: 1}
proxy-groups:
  - {name: G, type: select, proxies: [a]}
rules:
  - MATCH,G
rule-providers:
  ads: {type: inline, behavior: domain, payload: ["+.ads.example"]}
sub-rules:
  sub: ["DOMAIN,a.example,DIRECT"]
dns:
  enable: true
  listen: 0.0.0.0:1053
  nameserver: [223.5.5.5]
hosts:
  "example.org": 127.0.0.1
`)
	s, err := ParseSubscription(body)
	if err != nil || s == nil {
		t.Fatalf("parse: %v %v", s, err)
	}
	if got := strings.Join(s.Ignored, ","); got != "allow-lan,external-controller,mixed-port,secret,tun" {
		t.Fatalf("ignored = %q", got)
	}
	if len(s.Proxies) != 1 || len(s.Groups) != 1 || s.Groups[0]["name"] != "G" || len(s.Rules) != 1 || s.Rules[0] != "MATCH,G" {
		t.Fatalf("parts lost: %+v %v %v", s.Groups, s.Rules, s.Proxies)
	}
	if s.Providers["ads"] == nil || len(s.SubRules["sub"]) != 1 || s.DNS == nil || s.Hosts == nil {
		t.Fatalf("providers, sub-rules, dns or hosts lost: %+v", s)
	}
	// Anything without a proxies list is not a configuration.
	for _, other := range []string{"c3M6Ly9hZXMtpost?x=1\n", "proxies: []\nrules: [MATCH,DIRECT]\n", "{}\n", ""} {
		if got, err := ParseSubscription([]byte(other)); got != nil || err != nil {
			t.Fatalf("%q read as a configuration: %v %v", other, got, err)
		}
	}
	if _, err = ParseSubscription([]byte("proxies: {a: b}\n")); err == nil {
		t.Fatal("a malformed proxies list accepted")
	}
}

func TestSanitizeDNSKeepsOrderAndDropsRiskyEntries(t *testing.T) {
	dns := mustNode(t, `enable: true
listen: 0.0.0.0:1053
ipv6: false
unknown-key: 1
enhanced-mode: fake-ip
nameserver:
  - https://doh.pub/dns-query
  - file:///etc/passwd
  - "https://dns.google/dns-query#🚀 节点选择"
  - "tls://dns.google#Missing"
  - dhcp://en0
default-nameserver:
  - 223.5.5.5
  - dns.example.org
  - "system"
nameserver-policy:
  "geosite:cn": 223.5.5.5
  "+.internal": 10.0.0.1
  "+.lan": [10.0.0.1, "file:///x"]
  "bad.example": "file:///x"
proxy-server-nameserver:
  - https://doh.pub/dns-query
`)
	out, notes := SanitizeDNS(dns, func(name string) bool { return name == "🚀 节点选择" })
	if out == nil {
		t.Fatal("nothing kept")
	}
	if got := strings.Join(keys(out), ","); got != "enable,ipv6,enhanced-mode,nameserver,default-nameserver,nameserver-policy,proxy-server-nameserver" {
		t.Fatalf("keys = %s", got)
	}
	servers := items(field(out, "nameserver"))
	if strings.Join(servers, "|") != "https://doh.pub/dns-query|https://dns.google/dns-query#🚀 节点选择|dhcp://en0" {
		t.Fatalf("nameserver = %v", servers)
	}
	if defaults := items(field(out, "default-nameserver")); strings.Join(defaults, "|") != "223.5.5.5|system" {
		t.Fatalf("default-nameserver = %v", defaults)
	}
	policy := field(out, "nameserver-policy")
	if got := strings.Join(keys(policy), ","); got != "geosite:cn,+.internal,+.lan" {
		t.Fatalf("policy order = %s", got)
	}
	if lan := items(policy.Content[len(policy.Content)-1]); strings.Join(lan, "|") != "10.0.0.1" {
		t.Fatalf("policy list = %v", lan)
	}
	if got := strings.Join(notes, ","); got != "dns.default-nameserver,dns.nameserver,dns.nameserver-policy,dns.unknown-key" {
		t.Fatalf("notes = %s", got)
	}
	// The written block keeps the policy's order.
	written, err := encodeNode(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(written)
	if strings.Index(text, "geosite:cn") > strings.Index(text, "+.internal") || strings.Index(text, "+.internal") > strings.Index(text, "+.lan") {
		t.Fatalf("policy order lost on output:\n%s", text)
	}
	if strings.Contains(text, "listen") {
		t.Fatalf("a DNS listener survived:\n%s", text)
	}

	// Nothing to adopt: disabled, or without a usable nameserver.
	off, _ := SanitizeDNS(mustNode(t, "enable: false\nnameserver: [223.5.5.5]\n"), nil)
	none, notes := SanitizeDNS(mustNode(t, "enable: true\nnameserver: [file:///x]\n"), nil)
	if off != nil || none != nil || strings.Join(notes, ",") != "dns.nameserver,dns（没有可用的 nameserver）" {
		t.Fatalf("disabled = %v, unusable = %v notes = %v", off, none, notes)
	}
	if out, notes := SanitizeDNS(nil, nil); out != nil || notes != nil {
		t.Fatal("an absent block produced something")
	}
	// A single address stands in for a list.
	single, _ := SanitizeDNS(mustNode(t, "nameserver: 223.5.5.5\n"), nil)
	if got := items(field(single, "nameserver")); len(got) != 1 || got[0] != "223.5.5.5" {
		t.Fatalf("single address = %v", got)
	}
}

func mustNode(t *testing.T, text string) *yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(text), &node); err != nil || len(node.Content) == 0 {
		t.Fatalf("bad fixture %q: %v", text, err)
	}
	return node.Content[0]
}

func TestValidDNSServer(t *testing.T) {
	known := func(name string) bool { return name == "G" }
	accepted := []string{"223.5.5.5", "223.5.5.5:53", "udp://223.5.5.5", "tcp://[2606:4700:4700::1111]:53",
		"tls://1.1.1.1:853", "https://dns.alidns.com/dns-query", "http://dns.alidns.com/dns-query",
		"quic://dns.adguard.com:853", "system", "system://", "dhcp://en0", "rcode://success",
		"https://dns.google/dns-query#G", "https://dns.google/dns-query#h3=true&G"}
	for _, server := range accepted {
		if !validDNSServer(server, known, false) {
			t.Errorf("%q rejected", server)
		}
	}
	rejected := []string{"", "file:///etc/passwd", "tailscale://ts", "rcode://nope", "https://", "udp://", "not a server",
		"https://dns.google/dns-query#Missing", "https://dns.google/dns-query#G&Missing",
		"rcode://", "h3://dns.google"}
	for _, server := range rejected {
		if validDNSServer(server, known, false) {
			t.Errorf("%q accepted", server)
		}
	}
	// default-nameserver is limited to plain addresses.
	for _, server := range []string{"223.5.5.5", "udp://223.5.5.5:53", "system"} {
		if !validDNSServer(server, known, true) {
			t.Errorf("pure %q rejected", server)
		}
	}
	for _, server := range []string{"dns.example.org", "https://dns.google/dns-query", "223.5.5.5#G", "dhcp://en0"} {
		if validDNSServer(server, known, true) {
			t.Errorf("pure %q accepted", server)
		}
	}
}

func TestResolveGroupsAdaptsMembersAndNames(t *testing.T) {
	nodes := []string{"hk 1", "hk 2", "jp 1", "us 1"}
	nodeSet := map[string]bool{}
	for _, n := range nodes {
		nodeSet[n] = true
	}
	raw := []map[string]any{
		{"name": "🚀 Proxy", "type": "select", "proxies": []any{"自动", "hk 1", "DIRECT", "missing-node"}},
		{"name": "hk 1", "type": "url-test", "proxies": []any{"hk 1", "hk 2"}, "url": "http://x", "interval": 300},
		{"name": "自动", "type": "url-test", "proxies": []any{"hk 1", "hk 2", "jp 1"}},
		{"name": "流媒体", "type": "select", "proxies": []any{"🚀 Proxy", "us 1", "空壳"}},
		{"name": "空壳", "type": "select", "proxies": []any{"ghost"}},
		{"name": "全量", "type": "select", "proxies": []any{}, "include-all": true},
		{"name": "DIRECT", "type": "select", "proxies": []any{"hk 1", "hk 1"}},
		{"name": "", "type": "select", "proxies": []any{"hk 1"}},
	}
	g, err := ResolveGroups(raw, nodes, []string{"🚀 Proxy", "♻️ 自动选择"}, []string{"MATCH,🚀 Proxy", "DOMAIN-SUFFIX,netflix.com,流媒体"})
	if err != nil {
		t.Fatal(err)
	}
	if g.Main != "🚀 Proxy (订阅)" || !g.Selectable {
		t.Fatalf("main = %q selectable = %v", g.Main, g.Selectable)
	}
	want := map[string]string{
		"🚀 Proxy": "🚀 Proxy (订阅)", "hk 1": "hk 1 (订阅)", "自动": "自动",
		"流媒体": "流媒体", "全量": "全量", "DIRECT": "DIRECT (订阅)", "空壳": "空壳",
	}
	for orig, final := range want {
		if got := g.names[orig]; got != final {
			t.Errorf("name %q → %q, want %q", orig, got, final)
		}
	}
	if len(g.List) != 6 || g.dropped["空壳"] != true {
		t.Fatalf("groups = %d dropped = %v", len(g.List), g.dropped)
	}
	members := map[string][]any{}
	for _, group := range g.List {
		members[group["name"].(string)] = group["proxies"].([]any)
		if _, has := group["include-all"]; has {
			t.Errorf("include-all kept on %v", group["name"])
		}
	}
	expect := map[string]string{
		"🚀 Proxy (订阅)": "自动,hk 1,DIRECT",
		"hk 1 (订阅)":    "hk 1,hk 2",
		"自动":           "hk 1,hk 2,jp 1",
		"流媒体":          "🚀 Proxy (订阅),us 1",
		"全量":           "hk 1,hk 2,jp 1,us 1",
		"DIRECT (订阅)":  "hk 1",
	}
	for name, list := range expect {
		if got := strings.Join(anyStrings(members[name]), ","); got != list {
			t.Errorf("%s members = %s, want %s", name, got, list)
		}
	}
	// Rules keep the targets the configuration knows and lose the others.
	for target, ok := range map[string]bool{"流媒体": true, "hk 1": true, "DIRECT": true, "空壳": false, "ghost": false} {
		if _, got := g.Target(target, nodeSet); got != ok {
			t.Errorf("target %q resolved = %v, want %v", target, got, ok)
		}
	}
	if name, _ := g.Target("🚀 Proxy", nodeSet); name != "🚀 Proxy (订阅)" {
		t.Errorf("renamed target = %q", name)
	}
	if url := g.List[1]["url"]; url != "http://x" {
		t.Errorf("group settings lost: %v", g.List[1])
	}
}

func anyStrings(list []any) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i], _ = v.(string)
	}
	return out
}

func TestResolveGroupsHandlesLoopsAndAutomaticMain(t *testing.T) {
	nodes := []string{"a", "b"}
	// Two groups pointing at each other: one reference is cut, both stay usable.
	loop := []map[string]any{
		{"name": "A", "type": "select", "proxies": []any{"B"}},
		{"name": "B", "type": "select", "proxies": []any{"A", "a"}},
		{"name": "Self", "type": "select", "proxies": []any{"Self"}},
	}
	g, err := ResolveGroups(loop, nodes, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	members := map[string]string{}
	for _, group := range g.List {
		members[group["name"].(string)] = strings.Join(anyStrings(group["proxies"].([]any)), ",")
	}
	if members["B"] != "a" || members["Self"] != "" || len(g.List) != 2 {
		t.Fatalf("loops not cut: %v", members)
	}
	// Without a select group, the group MATCH sends traffic to is the main one and
	// rules aimed at it follow fly's selection instead.
	auto := []map[string]any{
		{"name": "地区", "type": "url-test", "proxies": []any{"a"}},
		{"name": "兜底", "type": "fallback", "proxies": []any{"地区", "b"}},
	}
	g, err = ResolveGroups(auto, nodes, nil, []string{"MATCH,兜底", "DOMAIN,x,地区"})
	if err != nil {
		t.Fatal(err)
	}
	if g.Main != "兜底" || g.Selectable {
		t.Fatalf("main = %q selectable = %v", g.Main, g.Selectable)
	}
	if name, ok := g.Target("兜底", map[string]bool{"a": true}); ok || name != "" {
		t.Fatalf("automatic main resolved for rules: %q %v", name, ok)
	}
	if name, ok := g.Target("地区", map[string]bool{"a": true}); !ok || name != "地区" {
		t.Fatalf("other group = %q %v", name, ok)
	}
	if _, err = ResolveGroups(make([]map[string]any, 129), nodes, nil, nil); err == nil {
		t.Fatal("too many groups accepted")
	}
	empty, err := ResolveGroups(nil, nodes, nil, nil)
	if err != nil || len(empty.List) != 0 || empty.Main != "" {
		t.Fatalf("no groups = %+v %v", empty, err)
	}
}

func TestAdoptRulesKeepsKnownTargets(t *testing.T) {
	known := map[string]bool{"DIRECT": true, "REJECT": true, "node": true, "Group": true}
	rules := AdoptRules([]string{
		"DOMAIN-SUFFIX,example.org,DIRECT",
		"DOMAIN-SUFFIX,example.com,REJECT,no-resolve",
		"DOMAIN,node.example,node",
		"GEOIP,CN,Group",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"AND,((DOMAIN,a),(DOMAIN,b)),ProviderGroup",
		"SUB-RULE,(NETWORK,TCP),service",
		"DOMAIN,short",
		"MATCH,Group",
	}, func(name string) (string, bool) { return name, known[name] }, "🚀 Proxy", true)
	want := []string{
		"DOMAIN-SUFFIX,example.org,DIRECT",
		"DOMAIN-SUFFIX,example.com,REJECT,no-resolve",
		"DOMAIN,node.example,node",
		"GEOIP,CN,Group",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"AND,((DOMAIN,a),(DOMAIN,b)),🚀 Proxy",
		"SUB-RULE,(NETWORK,TCP),service",
		"MATCH,Group",
	}
	if strings.Join(rules, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rules = %q", rules)
	}
	if got := AdoptRules([]string{"DOMAIN,a,node"}, nil, "🚀 Proxy", true); strings.Join(got, ",") != "DOMAIN,a,🚀 Proxy,MATCH,🚀 Proxy" {
		t.Fatalf("catch-all missing: %q", got)
	}
	// The single-group form earlier versions used still applies to link sources.
	if got := RewriteRules([]string{"MATCH,ProviderGroup", "DOMAIN,x,DIRECT"}, "🚀 Proxy"); strings.Join(got, "|") != "MATCH,🚀 Proxy|DOMAIN,x,DIRECT" {
		t.Fatalf("rewrite = %q", got)
	}
}

func TestExpandProvidersInlinesUseAndKeepsDocumentOrder(t *testing.T) {
	body := []byte(`proxies:
  - {name: own, type: http, server: 127.0.0.1, port: 1}
dns:
  enable: true
  nameserver-policy:
    "geosite:cn": 223.5.5.5
    "ntpd.aliyun.com": 10.0.0.1
  nameserver: [223.5.5.5]
proxy-providers:
  extra:
    type: inline
    payload:
      - {name: hk 1, type: http, server: 127.0.0.1, port: 1}
      - {name: hk 2, type: http, server: 127.0.0.1, port: 1}
      - {name: jp 1, type: http, server: 127.0.0.1, port: 1}
proxy-groups:
  - name: 香港
    type: url-test
    use: [extra]
    filter: "hk"
    proxies: [own]
  - name: 全部
    type: select
    use: [extra, extra]
    proxies: [香港]
`)
	expanded, err := ExpandProviders(context.Background(), body, FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSubscription(expanded)
	if err != nil || s == nil {
		t.Fatalf("expanded: %v %v", s, err)
	}
	if len(s.Proxies) != 4 {
		t.Fatalf("proxies = %d", len(s.Proxies))
	}
	if strings.Join(s.Ignored, ",") != "" || strings.Contains(string(expanded), "proxy-providers") {
		t.Fatalf("providers not consumed: %q %s", s.Ignored, expanded)
	}
	byName := map[string]map[string]any{}
	for _, group := range s.Groups {
		byName[group["name"].(string)] = group
	}
	if got := strings.Join(anyStrings(byName["香港"]["proxies"].([]any)), ","); got != "own,hk 1,hk 2" {
		t.Fatalf("香港 = %s", got)
	}
	if got := strings.Join(anyStrings(byName["全部"]["proxies"].([]any)), ","); got != "香港,hk 1,hk 2,jp 1" {
		t.Fatalf("全部 = %s", got)
	}
	for _, gone := range []string{"use", "filter", "exclude-filter", "include-all"} {
		if _, has := byName["香港"][gone]; has {
			t.Errorf("%s kept on the group", gone)
		}
	}
	policy := field(s.DNS, "nameserver-policy")
	if got := strings.Join(keys(policy), ","); got != "geosite:cn,ntpd.aliyun.com" {
		t.Fatalf("policy order = %s", got)
	}
	if _, err = ExpandProviders(context.Background(), []byte("proxies: []\nproxy-providers: {x: {type: inline, payload: []}}\nproxy-groups: [{name: g, type: select, use: [nope]}]\n"), FetchOptions{}); err == nil || !strings.Contains(err.Error(), "引用了不存在的节点来源") {
		t.Fatalf("unknown provider: %v", err)
	}
}

func TestSplitAndSpliceResolutionRoundTrip(t *testing.T) {
	base := []byte("mixed-port: 7888\nrules:\n  - MATCH,DIRECT\n")
	dns := mustNode(t, "enable: true\nnameserver-policy:\n  \"+.b\": 1.1.1.1\n  \"+.a\": 1.1.1.1\n")
	hosts := mustNode(t, "\"x.example\": 127.0.0.1\n")
	full, err := SpliceResolution(base, dns, hosts)
	if err != nil {
		t.Fatal(err)
	}
	if plain, _ := SpliceResolution(base, nil, nil); string(plain) != string(base) {
		t.Fatal("nothing to splice changed the configuration")
	}
	rest, gotDNS, gotHosts, err := SplitResolution(full)
	if err != nil || gotDNS == nil || gotHosts == nil {
		t.Fatalf("split: %v", err)
	}
	if strings.Contains(string(rest), "dns") || strings.Contains(string(rest), "hosts") || !strings.Contains(string(rest), "MATCH,DIRECT") {
		t.Fatalf("rest = %s", rest)
	}
	again, err := SpliceResolution(rest, gotDNS, gotHosts)
	if err != nil || string(again) != string(full) {
		t.Fatalf("round trip changed the configuration:\n%s\n%s", full, again)
	}
	if got := strings.Join(keys(field(gotDNS, "nameserver-policy")), ","); got != "+.b,+.a" {
		t.Fatalf("order = %s", got)
	}
	if rest, a, b, err := SplitResolution(base); err != nil || string(rest) != string(base) || a != nil || b != nil {
		t.Fatalf("split without resolution: %q %v %v %v", rest, a, b, err)
	}
}
