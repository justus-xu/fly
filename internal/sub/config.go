package sub

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Subscription is what fly adopts from a Clash/Mihomo configuration. DNS and hosts
// stay YAML nodes: the order of their mappings carries matching precedence and has
// to survive every later edit of the generated configuration.
type Subscription struct {
	Proxies   []map[string]any
	Groups    []map[string]any
	Rules     []string
	Providers map[string]map[string]any
	SubRules  map[string][]string
	DNS       *yaml.Node
	Hosts     *yaml.Node
	Ignored   []string // top-level keys fly left out, sorted
}

// ParseSubscription reads a Clash/Mihomo configuration. Only the parts fly adopts
// are returned; every other top-level key is reported so the console can say what
// was left out. A body without proxies is not a configuration and yields nil.
func ParseSubscription(body []byte) (*Subscription, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil
	}
	root := doc.Content[0]
	s := &Subscription{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		var err error
		switch key.Value {
		case "proxies":
			err = value.Decode(&s.Proxies)
		case "proxy-groups":
			err = value.Decode(&s.Groups)
		case "rules":
			err = value.Decode(&s.Rules)
		case "rule-providers":
			err = value.Decode(&s.Providers)
		case "sub-rules":
			err = value.Decode(&s.SubRules)
		case "dns":
			if value.Kind == yaml.MappingNode {
				s.DNS = value
			}
		case "hosts":
			if value.Kind == yaml.MappingNode {
				s.Hosts = value
			}
		case "proxy-providers":
			// ExpandProviders consumes these before fly reads the rest.
		default:
			s.Ignored = append(s.Ignored, key.Value)
		}
		if err != nil {
			return nil, fmt.Errorf("订阅的 %s 字段格式错误", key.Value)
		}
	}
	if len(s.Proxies) == 0 {
		return nil, nil
	}
	sort.Strings(s.Ignored)
	return s, nil
}

// IsPolicy reports whether a rule target is one of the core's built-in policies.
func IsPolicy(name string) bool { return builtinPolicies[name] }

// field returns the value node stored under key in a mapping node, or nil.
func field(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// removeField deletes a key from a mapping node.
func removeField(n *yaml.Node, key string) {
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
	}
}

// setField stores value under key, replacing an existing pair or appending one.
func setField(n *yaml.Node, key string, value *yaml.Node) {
	if existing := field(n, key); existing != nil {
		*existing = *value
		return
	}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

// encodeNode writes a node back to YAML.
func encodeNode(n *yaml.Node) ([]byte, error) {
	var out strings.Builder
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(n); err != nil {
		return nil, err
	}
	return []byte(out.String()), nil
}

// SpliceResolution appends the dns and hosts blocks to a generated configuration,
// replacing any it already carried.
func SpliceResolution(base []byte, dns, hosts *yaml.Node) ([]byte, error) {
	if dns == nil && hosts == nil {
		return base, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(base, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("内核配置格式错误")
	}
	root := doc.Content[0]
	removeField(root, "dns")
	removeField(root, "hosts")
	if dns != nil {
		setField(root, "dns", dns)
	}
	if hosts != nil {
		setField(root, "hosts", hosts)
	}
	return encodeNode(&doc)
}

// SplitResolution takes the dns and hosts blocks out of a configuration so the rest
// can be edited as a plain map without reordering them. SpliceResolution puts them
// back unchanged.
func SplitResolution(data []byte) (rest []byte, dns, hosts *yaml.Node, err error) {
	var doc yaml.Node
	if err = yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, nil, nil, nil
	}
	root := doc.Content[0]
	dns, hosts = field(root, "dns"), field(root, "hosts")
	if dns == nil && hosts == nil {
		return data, nil, nil, nil
	}
	removeField(root, "dns")
	removeField(root, "hosts")
	rest, err = encodeNode(&doc)
	return rest, dns, hosts, err
}

var dnsKeys = map[string]bool{
	"enable": true, "prefer-h3": true, "ipv6": true, "ipv6-timeout": true, "use-hosts": true,
	"use-system-hosts": true, "respect-rules": true, "nameserver": true, "fallback": true,
	"fallback-filter": true, "fallback-lazy-query": true, "enhanced-mode": true,
	"fake-ip-range": true, "fake-ip-range6": true, "fake-ip-filter": true, "fake-ip-filter-mode": true,
	"fake-ip-ttl": true, "default-nameserver": true, "cache-algorithm": true, "cache-max-size": true,
	"nameserver-policy": true, "proxy-server-nameserver": true, "proxy-server-nameserver-policy": true,
	"direct-nameserver": true, "direct-nameserver-follow-policy": true,
}

// SanitizeDNS keeps only the resolution settings of a subscription's dns block. fly
// never opens a DNS listener, so listen is dropped. A server must use a scheme the
// core supports, and one routed through a proxy (#分组) may only name a proxy fly
// kept. The notes list what was left out. nil means there is nothing to adopt.
func SanitizeDNS(dns *yaml.Node, known func(string) bool) (*yaml.Node, []string) {
	if dns == nil {
		return nil, nil
	}
	var notes []string
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i+1 < len(dns.Content); i += 2 {
		key, value := dns.Content[i], dns.Content[i+1]
		if !dnsKeys[key.Value] {
			if key.Value != "listen" && key.Value != "listen-routing-mark" {
				notes = append(notes, "dns."+key.Value)
			}
			continue
		}
		switch key.Value {
		case "nameserver", "fallback", "proxy-server-nameserver", "direct-nameserver":
			value = filterServers(value, known, false, &notes, "dns."+key.Value)
		case "default-nameserver":
			value = filterServers(value, known, true, &notes, "dns."+key.Value)
		case "nameserver-policy", "proxy-server-nameserver-policy":
			value = filterPolicy(value, known, &notes, "dns."+key.Value)
		}
		if value != nil {
			out.Content = append(out.Content, key, value)
		}
	}
	if enable := field(out, "enable"); enable != nil && enable.Value == "false" {
		return nil, uniqueNotes(notes)
	}
	servers := field(out, "nameserver")
	if servers == nil {
		// The core refuses an enabled block without a nameserver.
		notes = append(notes, "dns（没有可用的 nameserver）")
		return nil, uniqueNotes(notes)
	}
	return out, uniqueNotes(notes)
}

// uniqueNotes sorts the notes and removes repeats.
func uniqueNotes(notes []string) []string {
	sort.Strings(notes)
	out := notes[:0]
	for i, note := range notes {
		if i == 0 || note != notes[i-1] {
			out = append(out, note)
		}
	}
	return out
}

// filterServers keeps the usable entries of a server list; nil when none is left.
// A single address is accepted as a one-element list.
func filterServers(list *yaml.Node, known func(string) bool, pure bool, notes *[]string, label string) *yaml.Node {
	if list == nil {
		return nil
	}
	if list.Kind == yaml.ScalarNode {
		if !validDNSServer(list.Value, known, pure) {
			*notes = append(*notes, label)
			return nil
		}
		return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{list}}
	}
	if list.Kind != yaml.SequenceNode {
		*notes = append(*notes, label)
		return nil
	}
	out := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: list.Style}
	for _, item := range list.Content {
		if item.Kind == yaml.ScalarNode && validDNSServer(item.Value, known, pure) {
			out.Content = append(out.Content, item)
		} else {
			*notes = append(*notes, label)
		}
	}
	if len(out.Content) == 0 {
		return nil
	}
	return out
}

// filterPolicy keeps the entries of a nameserver policy whose servers are usable.
func filterPolicy(policy *yaml.Node, known func(string) bool, notes *[]string, label string) *yaml.Node {
	if policy == nil || policy.Kind != yaml.MappingNode {
		return nil
	}
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i+1 < len(policy.Content); i += 2 {
		key, value := policy.Content[i], policy.Content[i+1]
		switch value.Kind {
		case yaml.ScalarNode:
			if validDNSServer(value.Value, known, false) {
				out.Content = append(out.Content, key, value)
			} else {
				*notes = append(*notes, label)
			}
		case yaml.SequenceNode:
			if kept := filterServers(value, known, false, notes, label); kept != nil {
				out.Content = append(out.Content, key, kept)
			}
		}
	}
	if len(out.Content) == 0 {
		return nil
	}
	return out
}

// validDNSServer reports whether a nameserver entry may be adopted. pure asks for
// the plain IP form default-nameserver is limited to.
func validDNSServer(server string, known func(string) bool, pure bool) bool {
	server = strings.TrimSpace(server)
	if server == "" {
		return false
	}
	address, fragment, _ := strings.Cut(server, "#")
	if fragment != "" {
		if pure {
			return false
		}
		for _, part := range strings.Split(fragment, "&") {
			if _, _, param := strings.Cut(part, "="); param {
				continue // a parameter such as h3=true
			}
			if !known(part) {
				return false // routed through a proxy fly does not have
			}
		}
	}
	if address == "system" {
		return true
	}
	scheme, rest, hasScheme := strings.Cut(address, "://")
	if !hasScheme {
		// A bare address is plain DNS.
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			host = address
		}
		_, err = netip.ParseAddr(host)
		return err == nil
	}
	switch strings.ToLower(scheme) {
	case "system":
		return true
	case "dhcp":
		return !pure
	case "rcode":
		switch rest {
		case "success", "format_error", "server_failure", "name_error", "not_implemented", "refused":
			return true
		}
		return false
	case "udp", "tcp", "tls", "http", "https", "quic":
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" {
			return false
		}
		if pure {
			if _, err = netip.ParseAddr(u.Hostname()); err != nil {
				return false
			}
		}
		return true
	}
	return false
}

// groupOnlyKeys only mean something next to node providers, which fly inlines
// before it looks at the groups.
var groupOnlyKeys = map[string]bool{
	"use": true, "filter": true, "exclude-filter": true,
	"include-all": true, "include-all-proxies": true, "include-all-providers": true,
}

// Groups is the proxy-groups of a subscription, adapted for the core.
type Groups struct {
	List       []map[string]any // in subscription order, under their final names
	Main       string           // final name of the group a user's choice goes through
	Selectable bool             // whether Main lets fly pick a member
	names      map[string]string
	dropped    map[string]bool
}

// Target resolves a rule target. true means the core knows the name as it is
// returned; false means the rule has to fall back to fly's own selection.
func (g *Groups) Target(name string, nodes map[string]bool) (string, bool) {
	if builtinPolicies[name] || nodes[name] {
		return name, true
	}
	if final, ok := g.names[name]; ok && !g.dropped[name] {
		if final == g.Main && !g.Selectable {
			// An automatic group cannot follow fly's selection, so rules aimed
			// at it are sent to the selection itself.
			return "", false
		}
		return final, true
	}
	return "", false
}

// ResolveGroups adapts the proxy-groups of a subscription: every member has to be a
// node fly kept, a built-in policy or another group; a name may collide with
// nothing; and the group a user's choice goes through is identified. reserved holds
// the names fly's own groups use.
func ResolveGroups(raw []map[string]any, nodeNames []string, reserved []string, rules []string) (*Groups, error) {
	g := &Groups{names: map[string]string{}, dropped: map[string]bool{}}
	if len(raw) == 0 {
		return g, nil
	}
	if len(raw) > 128 {
		return nil, fmt.Errorf("订阅的代理分组超过 128 个，请精简订阅")
	}
	nodes := map[string]bool{}
	taken := map[string]bool{}
	for name := range builtinPolicies {
		taken[name] = true
	}
	for _, name := range append(append([]string{}, reserved...), "GLOBAL") {
		taken[name] = true
	}
	for _, name := range nodeNames {
		nodes[name] = true
		taken[name] = true
	}

	// Every group gets a name of its own and the list of members it asks for.
	adapted := make([]map[string]any, len(raw))
	want := make([][]string, len(raw))
	orig := make([]string, len(raw))
	index := map[string]int{}
	for i, group := range raw {
		name, _ := group["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			continue // a group without a name cannot be referenced
		}
		final := name
		if taken[final] {
			final = name + " (订阅)"
			for n := 2; taken[final]; n++ {
				final = fmt.Sprintf("%s (订阅) #%d", name, n)
			}
		}
		taken[final] = true
		g.names[name] = final
		index[name] = i
		orig[i] = name
		clean := map[string]any{}
		for k, v := range group {
			if !groupOnlyKeys[k] {
				clean[k] = v
			}
		}
		clean["name"] = final
		adapted[i] = clean
		want[i] = stringList(group["proxies"])
		// include-all and its variants add every node; providers are inlined by then.
		if flagTrue(group["include-all"]) || flagTrue(group["include-all-proxies"]) || flagTrue(group["include-all-providers"]) {
			want[i] = append(want[i], nodeNames...)
		}
	}

	// Members resolve to kept nodes, policies and surviving groups. A group left
	// without members disappears, which may empty the groups that pointed to it.
	alive := make([]bool, len(raw))
	for i := range raw {
		_, referenced := index[orig[i]]
		alive[i] = referenced
	}

	// A group that leads back to itself cannot be loaded. The reference that
	// closes the loop is removed before any member is resolved.
	state := make([]uint8, len(raw)) // 0 unvisited, 1 on the path, 2 finished
	var visit func(int)
	visit = func(i int) {
		state[i] = 1
		kept := want[i][:0]
		for _, member := range want[i] {
			if nodes[member] || builtinPolicies[member] {
				kept = append(kept, member)
				continue
			}
			j, isGroup := index[member]
			if isGroup && state[j] == 1 {
				continue
			}
			kept = append(kept, member)
			if isGroup && state[j] == 0 {
				visit(j)
			}
		}
		state[i] = 2
		want[i] = kept
	}
	for i := range raw {
		if alive[i] && state[i] == 0 {
			visit(i)
		}
	}
	for changed := true; changed; {
		changed = false
		for i := range raw {
			if !alive[i] {
				continue
			}
			var kept []string
			seen := map[string]bool{}
			for _, member := range want[i] {
				resolved := member
				if !builtinPolicies[member] && !nodes[member] {
					j, ok := index[member]
					if !ok || !alive[j] {
						continue
					}
					resolved = g.names[member]
				}
				if resolved == adapted[i]["name"] || seen[resolved] {
					continue
				}
				seen[resolved] = true
				kept = append(kept, resolved)
			}
			if len(kept) == 0 {
				alive[i] = false
				g.dropped[orig[i]] = true
				changed = true
				continue
			}
			members := make([]any, len(kept))
			for j, name := range kept {
				members[j] = name
			}
			adapted[i]["proxies"] = members
		}
	}
	for i := range raw {
		if alive[i] {
			g.List = append(g.List, adapted[i])
		}
	}

	// A user's choice goes through the first select group. Without one, it goes
	// through the group MATCH sends traffic to, or the first that is left.
	for _, group := range g.List {
		if strings.EqualFold(stringValue(group["type"]), "select") {
			g.Main, g.Selectable = stringValue(group["name"]), true
			break
		}
	}
	if g.Main == "" {
		for _, rule := range rules {
			parts := strings.Split(rule, ",")
			if len(parts) >= 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") {
				if j, ok := index[strings.TrimSpace(parts[1])]; ok && alive[j] {
					g.Main = g.names[orig[j]]
				}
				break
			}
		}
		if g.Main == "" && len(g.List) > 0 {
			g.Main = stringValue(g.List[0]["name"])
		}
	}
	return g, nil
}

func stringValue(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// stringList keeps the string items of a decoded YAML list.
func stringList(v any) []string {
	items, _ := v.([]any)
	var out []string
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func flagTrue(v any) bool {
	switch value := v.(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true")
	}
	return false
}

// AdoptRules keeps a subscription's rules. Every target is resolved through
// resolve; one it rejects goes to fallback instead. catchAll appends a MATCH rule
// when the list has none of its own.
func AdoptRules(rules []string, resolve func(string) (string, bool), fallback string, catchAll bool) []string {
	if resolve == nil {
		resolve = policiesOnly
	}
	target := func(name string) string {
		if resolved, ok := resolve(name); ok {
			return resolved
		}
		return fallback
	}
	out := make([]string, 0, len(rules)+1)
	hasMatch := false
	for _, r := range rules {
		parts := strings.Split(strings.TrimSpace(r), ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) == 0 || parts[0] == "" {
			continue
		}
		switch strings.ToUpper(parts[0]) {
		case "SUB-RULE":
			out = append(out, strings.Join(parts, ","))
			continue
		case "MATCH":
			if len(parts) == 2 {
				parts[1] = target(parts[1])
			}
			out = append(out, strings.Join(parts, ","))
			hasMatch = true
			continue
		}
		if len(parts) < 3 {
			continue
		}
		last := len(parts) - 1
		for last > 0 && (parts[last] == "no-resolve" || parts[last] == "src") {
			last--
		}
		if last > 0 {
			parts[last] = target(parts[last])
		}
		out = append(out, strings.Join(parts, ","))
	}
	if catchAll && !hasMatch {
		out = append(out, "MATCH,"+fallback)
	}
	return out
}
