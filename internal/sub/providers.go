package sub

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ExpandProviders freezes remote node providers into the accepted subscription cache
// and inlines them into the groups that use them, so an offline restart needs no
// second provider download and fly keeps no background provider. The document is
// edited as YAML nodes: the order of every other key, DNS policies for one, survives.
func ExpandProviders(ctx context.Context, body []byte, opt FetchOptions) ([]byte, error) {
	var doc yaml.Node
	if yaml.Unmarshal(body, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return body, nil
	}
	root := doc.Content[0]
	raw := field(root, "proxy-providers")
	if raw == nil || raw.Kind != yaml.MappingNode || len(raw.Content) == 0 {
		return body, nil
	}
	if len(raw.Content) > 64 {
		return nil, fmt.Errorf("节点来源超过 32 个，请精简订阅")
	}
	proxies := field(root, "proxies")
	switch {
	case proxies == nil:
		proxies = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		setField(root, "proxies", proxies)
	case proxies.Kind != yaml.SequenceNode:
		return nil, fmt.Errorf("proxies 格式错误")
	}
	total := len(proxies.Content)

	// Providers expand in name order; their membership feeds the groups that use them.
	names := make([]string, 0, len(raw.Content)/2)
	byName := map[string]*yaml.Node{}
	for i := 0; i+1 < len(raw.Content); i += 2 {
		names = append(names, raw.Content[i].Value)
		byName[raw.Content[i].Value] = raw.Content[i+1]
	}
	sort.Strings(names)
	members := map[string][]string{}
	for _, name := range names {
		source := byName[name]
		if source.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("节点来源配置格式错误")
		}
		for i := 0; i+1 < len(source.Content); i += 2 {
			switch source.Content[i].Value {
			case "type", "url", "header", "payload", "filter", "exclude-filter", "override",
				"path", "interval", "health-check": // fly owns caching, refresh and health checks.
			default:
				return nil, fmt.Errorf("节点来源含不支持的 %s 字段，请使用展开后的 Clash YAML", Redact(source.Content[i].Value))
			}
		}
		var p struct {
			Header   any              `yaml:"header"`
			Type     string           `yaml:"type"`
			URL      string           `yaml:"url"`
			Payload  []map[string]any `yaml:"payload"`
			Filter   string           `yaml:"filter"`
			Exclude  string           `yaml:"exclude-filter"`
			Override map[string]any   `yaml:"override"`
		}
		if source.Decode(&p) != nil {
			return nil, fmt.Errorf("节点来源配置格式错误")
		}
		var list []map[string]any
		switch p.Type {
		case "inline":
			list = p.Payload
		case "http":
			providerOptions := opt
			headers, err := ProviderHeaders(p.Header)
			if err != nil {
				return nil, err
			}
			providerOptions.Headers = headers
			content, _, _, err := FetchWithOptions(ctx, p.URL, providerOptions)
			if err != nil {
				return nil, fmt.Errorf("节点来源下载失败：%w", err)
			}
			var nested struct {
				Proxies   []map[string]any `yaml:"proxies"`
				Providers map[string]any   `yaml:"proxy-providers"`
			}
			if yaml.Unmarshal(content, &nested) != nil || len(nested.Proxies) == 0 || len(nested.Providers) > 0 {
				return nil, fmt.Errorf("节点来源须返回含 proxies 的 Clash YAML，不支持递归来源")
			}
			list = nested.Proxies
		default:
			return nil, fmt.Errorf("节点来源只支持 http 或 inline；file 来源请先合并为 Clash YAML")
		}
		var include, exclude *regexp.Regexp
		if p.Filter != "" {
			var err error
			include, err = regexp.Compile(p.Filter)
			if err != nil {
				return nil, fmt.Errorf("节点来源 filter 表达式无效")
			}
		}
		if p.Exclude != "" {
			var err error
			exclude, err = regexp.Compile(p.Exclude)
			if err != nil {
				return nil, fmt.Errorf("节点来源 exclude-filter 表达式无效")
			}
		}
		for _, node := range list {
			n, _ := node["name"].(string)
			if include != nil && !include.MatchString(n) || exclude != nil && exclude.MatchString(n) {
				continue
			}
			for key, value := range p.Override {
				switch key {
				case "additional-prefix":
					n = fmt.Sprint(value) + n
				case "additional-suffix":
					n += fmt.Sprint(value)
				case "tfo", "mptcp", "udp", "skip-cert-verify":
					node[key] = value
				default:
					return nil, fmt.Errorf("节点来源含不支持的 override 字段，请改用展开后的 Clash YAML")
				}
			}
			node["name"] = n
			item := &yaml.Node{}
			if err := item.Encode(node); err != nil {
				return nil, err
			}
			proxies.Content = append(proxies.Content, item)
			members[name] = append(members[name], n)
			total++
			if total > 2000 {
				return nil, fmt.Errorf("最多支持 2000 个节点，请精简订阅")
			}
		}
	}

	// A group's use: becomes plain members, narrowed by the group's own filters.
	if groups := field(root, "proxy-groups"); groups != nil && groups.Kind == yaml.SequenceNode {
		for _, group := range groups.Content {
			if group.Kind != yaml.MappingNode {
				continue
			}
			use := field(group, "use")
			if use == nil || use.Kind != yaml.SequenceNode || len(use.Content) == 0 {
				continue
			}
			title := "一个代理分组"
			if name := field(group, "name"); name != nil && name.Value != "" {
				title = "代理分组「" + name.Value + "」"
			}
			var added []string
			for _, item := range use.Content {
				own, ok := members[item.Value]
				if !ok {
					return nil, fmt.Errorf("%s引用了不存在的节点来源", title)
				}
				added = append(added, own...)
			}
			matches := groupFilter(group)
			list := field(group, "proxies")
			if list == nil || list.Kind != yaml.SequenceNode {
				list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
				setField(group, "proxies", list)
			}
			seen := map[string]bool{}
			for _, item := range list.Content {
				seen[item.Value] = true
			}
			for _, member := range added {
				if seen[member] || !matches(member) {
					continue
				}
				seen[member] = true
				list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: member})
			}
			removeField(group, "use")
			removeField(group, "filter")
			removeField(group, "exclude-filter")
		}
	}
	removeField(root, "proxy-providers")
	result, err := encodeNode(&doc)
	if err != nil {
		return nil, err
	}
	if len(result) > MaxBody {
		return nil, fmt.Errorf("合并后订阅超过 8 MiB")
	}
	return result, nil
}

// groupFilter reads the filter and exclude-filter a group applies to provider nodes.
func groupFilter(group *yaml.Node) func(string) bool {
	var include, exclude *regexp.Regexp
	if node := field(group, "filter"); node != nil && node.Value != "" {
		include, _ = regexp.Compile(node.Value)
	}
	if node := field(group, "exclude-filter"); node != nil && node.Value != "" {
		exclude, _ = regexp.Compile(node.Value)
	}
	return func(name string) bool {
		return (include == nil || include.MatchString(name)) && (exclude == nil || !exclude.MatchString(name))
	}
}

var secretURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s"'<>]+`)

func Redact(message string) string {
	return secretURL.ReplaceAllString(strings.TrimSpace(message), "[资源地址]")
}
