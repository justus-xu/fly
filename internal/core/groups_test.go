package core

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func mapping(t *testing.T, text string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		t.Fatalf("not a mapping: %s (%v)", text, err)
	}
	return doc.Content[0]
}

func entry(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func listed(n *yaml.Node) string {
	var out []string
	for _, item := range n.Content {
		out = append(out, item.Value)
	}
	return strings.Join(out, ",")
}

func TestBuildConfigNestsSubscriptionGroupsAndKeepsDNSOrder(t *testing.T) {
	nodes := []map[string]any{
		{"name": "hk", "type": "http", "server": "127.0.0.1", "port": 1},
		{"name": "jp", "type": "http", "server": "127.0.0.1", "port": 1},
	}
	routing := Routing{
		Rules: []string{"GEOSITE,netflix,奈飞", "MATCH,🚀 节点选择"},
		Groups: []map[string]any{
			{"name": "🚀 节点选择", "type": "select", "proxies": []any{"自动", "hk", "DIRECT", "ghost"}},
			{"name": "自动", "type": "url-test", "proxies": []any{"hk", "jp"}, "url": "http://127.0.0.1:1"},
			{"name": "奈飞", "type": "select", "proxies": []any{"🚀 节点选择", "jp"}},
		},
		Hook:  "🚀 节点选择",
		DNS:   mapping(t, "enable: true\nnameserver-policy:\n  \"+.z\": 1.1.1.1\n  \"+.a\": 1.1.1.1\nnameserver: [223.5.5.5]\n"),
		Hosts: mapping(t, "\"x.example\": 127.0.0.1\n"),
	}
	built, err := BuildConfig(nodes, routing, Options{})
	if err != nil {
		t.Fatal(err)
	}
	root := mapping(t, string(built))
	want := map[string]string{
		GroupProxy: GroupAuto + ",DIRECT,hk,jp",
		GroupAuto:  "hk,jp",
		"🚀 节点选择":   "🚀 Proxy,自动,hk,DIRECT",
		"自动":       "hk,jp",
		"奈飞":       "🚀 节点选择,jp",
	}
	groups := entry(root, "proxy-groups")
	if groups == nil || len(groups.Content) != len(want) {
		t.Fatalf("groups = %v", groups)
	}
	for _, group := range groups.Content {
		name := entry(group, "name").Value
		if got := listed(entry(group, "proxies")); got != want[name] {
			t.Errorf("%s members = %s, want %s", name, got, want[name])
		}
	}
	policy := entry(entry(root, "dns"), "nameserver-policy")
	var keys []string
	for i := 0; policy != nil && i+1 < len(policy.Content); i += 2 {
		keys = append(keys, policy.Content[i].Value)
	}
	if strings.Join(keys, ",") != "+.z,+.a" {
		t.Fatalf("policy order = %v", keys)
	}
	if entry(root, "hosts") == nil || listed(entry(root, "rules")) != "GEOSITE,netflix,奈飞,MATCH,🚀 节点选择" {
		t.Fatalf("hosts or rules lost: %s", built)
	}

	// Without anything to adopt the configuration is exactly what it used to be.
	plain, err := BuildConfig(nodes[:1], Routing{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	plainRoot := mapping(t, string(plain))
	if entry(plainRoot, "dns") != nil || entry(plainRoot, "hosts") != nil || len(entry(plainRoot, "proxy-groups").Content) != 2 {
		t.Fatalf("a plain subscription gained groups or resolution: %s", plain)
	}
	// A group without usable members is refused before the core sees it.
	if _, err = BuildConfig(nodes, Routing{Groups: []map[string]any{{"name": "x", "type": "select", "proxies": []any{"ghost"}}}}, Options{}); err == nil {
		t.Fatal("an empty group accepted")
	}
	if _, err = BuildConfig(nodes, Routing{Groups: []map[string]any{{"name": "x", "proxies": []any{"hk"}}}}, Options{}); err == nil {
		t.Fatal("a group without a type accepted")
	}
}
