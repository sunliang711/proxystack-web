package sub

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// RenderWithPolicy 按格式、原始模板覆盖和精细化策略渲染订阅。
// 优先级：override 非空时使用原始模板；否则 policy 为空时使用内置 Jinja 模板；否则按精细化策略渲染。
func RenderWithPolicy(format string, index Index, user string, override string, policy FormatPolicy, managed SurgeManaged) (string, error) {
	if override != "" || policy.IsZero() {
		return renderBuiltinOrOverride(format, index, user, override, managed)
	}
	nodes := NodesForUser(index, user)
	if len(nodes) == 0 {
		return "", GeneratorError{Message: "subscription user has no nodes: " + user}
	}
	resolved, err := ResolvePolicy(format, policy)
	if err != nil {
		return "", TemplateError{Message: err.Error()}
	}
	if format == FormatSurge {
		return renderSurgeResolved(resolved, nodes, managed)
	}
	return renderClashLikeResolved(resolved, nodes)
}

func renderBuiltinOrOverride(format string, index Index, user string, override string, managed SurgeManaged) (string, error) {
	context, err := BuildTemplateContext(index, user)
	if err != nil {
		return "", err
	}
	if format == FormatSurge {
		surgeContext := buildSurgeTemplateContext(NodesForUser(index, user))
		context["surge_proxy_lines"] = surgeContext.proxyLines
		context["surge_proxy_names"] = surgeContext.proxyNames
		context["surge_region_groups"] = surgeContext.regionGroups
		context["managed_config_url"] = managed.URL
		context["managed_config_interval"] = managed.Interval
		context["managed_config_strict"] = strconv.FormatBool(managed.Strict)
	}
	name := TemplateNameFor(format)
	source := override
	if source == "" {
		if source, err = BuiltinTemplate(name); err != nil {
			return "", err
		}
	}
	if err := registerTemplateFilters(); err != nil {
		return "", err
	}
	return renderTemplateText(name, source, context)
}

func renderClashLikeResolved(resolved *ResolvedPolicy, nodes []Node) (string, error) {
	var out strings.Builder
	out.WriteString(strings.TrimRight(resolved.Header, "\n"))
	out.WriteString("\n")

	proxyNodes := make([]*yaml.Node, 0, len(nodes)+len(resolved.ExtraProxies))
	proxyNames := make([]string, 0, len(nodes))
	for _, node := range nodes {
		proxyNodes = append(proxyNodes, RenderClashProxy(node))
		proxyNames = append(proxyNames, node.Remark)
	}
	for _, ep := range resolved.ExtraProxies {
		node, err := renderExtraClashProxyNode(ep)
		if err != nil {
			return "", TemplateError{Message: fmt.Sprintf("render extra proxy %s: %v", ep.Name, err)}
		}
		if comment := formatYAMLHeadComment(ep.Comment); comment != "" {
			node.HeadComment = comment
		}
		proxyNodes = append(proxyNodes, node)
	}
	proxiesYAML, err := encodeYAMLBlock(proxyNodes, 2)
	if err != nil {
		return "", TemplateError{Message: fmt.Sprintf("encode proxies: %v", err)}
	}
	out.WriteString("proxies:\n")
	out.WriteString(proxiesYAML)
	out.WriteString("\n")

	regionEnabled := resolved.RegionGroups.Enabled != nil && *resolved.RegionGroups.Enabled
	var regionGroups []map[string]any
	if regionEnabled || anyGroupUsesToken(resolved.ProxyGroups, TokenRegionGroups) {
		regionGroups = RenderSurgeRegionGroups(nodes)
	}
	regionNames := make([]string, 0, len(regionGroups))
	for _, rg := range regionGroups {
		if name, ok := rg["name"].(string); ok && name != "" {
			regionNames = append(regionNames, name)
		}
	}

	groupMap := make(map[string]ProxyGroupSpec, len(resolved.ProxyGroups))
	for _, g := range resolved.ProxyGroups {
		groupMap[g.Name] = g
	}

	regionTestURL := firstNonEmpty(resolved.RegionGroups.URL, resolved.TestURL)
	regionInterval := resolved.RegionGroups.Interval
	if regionInterval <= 0 {
		regionInterval = 120
	}
	regionTolerance := resolved.RegionGroups.Tolerance
	if regionTolerance <= 0 {
		regionTolerance = 200
	}

	renderedGroups := make([]*yaml.Node, 0, len(resolved.ProxyGroups)+len(regionGroups))
	for _, entry := range resolved.GroupOrder {
		if entry == TokenRegionGroups {
			if !regionEnabled {
				continue
			}
			firstRegion := true
			for _, rg := range regionGroups {
				rgName, _ := rg["name"].(string)
				rgProxies, _ := rg["proxy_names"].([]string)
				rgIcon, _ := rg["icon_url"].(string)
				if len(rgProxies) == 0 {
					continue
				}
				spec := ProxyGroupSpec{
					Name:      rgName,
					Type:      "url-test",
					URL:       regionTestURL,
					Interval:  regionInterval,
					Tolerance: regionTolerance,
					Proxies:   append([]string(nil), rgProxies...),
					Icon:      rgIcon,
				}
				if firstRegion {
					spec.Comment = resolved.RegionGroups.Comment
					firstRegion = false
				}
				node, err := renderClashProxyGroupNode(spec)
				if err != nil {
					return "", TemplateError{Message: fmt.Sprintf("encode proxy-group %s: %v", rgName, err)}
				}
				renderedGroups = append(renderedGroups, node)
			}
			continue
		}
		g, ok := groupMap[entry]
		if !ok {
			continue
		}
		expanded := expandGroupMembers(g.Proxies, regionNames, proxyNames)
		if len(expanded) == 0 {
			expanded = []string{"DIRECT"}
		}
		g.Proxies = expanded
		node, err := renderClashProxyGroupNode(g)
		if err != nil {
			return "", TemplateError{Message: fmt.Sprintf("encode proxy-group %s: %v", g.Name, err)}
		}
		renderedGroups = append(renderedGroups, node)
	}

	groupsYAML, err := encodeYAMLBlock(renderedGroups, 2)
	if err != nil {
		return "", TemplateError{Message: fmt.Sprintf("encode proxy-groups: %v", err)}
	}
	out.WriteString("proxy-groups:\n")
	out.WriteString(groupsYAML)
	out.WriteString("\n")

	if len(resolved.RuleProviders) > 0 {
		providersNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, p := range resolved.RuleProviders {
			valNode := &yaml.Node{}
			// 保持字段序列化结构清晰一致（不把 Comment 序列化为 YAML 属性）。
			entry := struct {
				Behavior string `yaml:"behavior,omitempty"`
				Type     string `yaml:"type,omitempty"`
				URL      string `yaml:"url,omitempty"`
				Path     string `yaml:"path,omitempty"`
				Interval int    `yaml:"interval,omitempty"`
			}{
				Behavior: p.Behavior,
				Type:     p.Type,
				URL:      p.URL,
				Path:     p.Path,
				Interval: p.Interval,
			}
			if err := valNode.Encode(entry); err != nil {
				return "", TemplateError{Message: fmt.Sprintf("encode rule-provider %s: %v", p.Name, err)}
			}
			nameNode := yamlString(p.Name)
			if comment := formatYAMLHeadComment(p.Comment); comment != "" {
				nameNode.HeadComment = comment
			}
			providersNode.Content = append(providersNode.Content, nameNode, valNode)
		}
		providersYAML, err := encodeYAMLBlock(providersNode, 2)
		if err != nil {
			return "", TemplateError{Message: fmt.Sprintf("encode rule-providers: %v", err)}
		}
		out.WriteString("rule-providers:\n")
		out.WriteString(providersYAML)
		out.WriteString("\n")
	}

	out.WriteString("rules:\n")
	for _, item := range resolved.Rules {
		writeYAMLComments(&out, "  ", item.Comment)
		for _, line := range item.Lines {
			out.WriteString("  - ")
			out.WriteString(line)
			out.WriteString("\n")
		}
	}
	out.WriteString("  - MATCH,")
	out.WriteString(resolved.FinalTarget)
	out.WriteString("\n")
	return out.String(), nil
}

func renderSurgeResolved(resolved *ResolvedPolicy, nodes []Node, managed SurgeManaged) (string, error) {
	surgeContext := buildSurgeTemplateContext(nodes)
	var out strings.Builder
	if managed.URL != "" && !strings.Contains(resolved.Header, "#!MANAGED-CONFIG") {
		fmt.Fprintf(&out, "#!MANAGED-CONFIG %s interval=%d strict=%s\n", managed.URL, managed.Interval, strconv.FormatBool(managed.Strict))
	}
	out.WriteString(strings.TrimRight(resolved.Header, "\n"))
	out.WriteString("\n\n[Proxy]\n")
	for _, line := range surgeContext.proxyLines {
		out.WriteString(line)
		out.WriteString("\n")
	}
	if len(resolved.ExtraProxies) > 0 {
		out.WriteString("\n")
		for _, ep := range resolved.ExtraProxies {
			writeSurgeComments(&out, ep.Comment)
			switch ep.Type {
			case "raw":
				out.WriteString(strings.TrimSpace(ep.RawLine))
				out.WriteString("\n")
			default:
				fmt.Fprintf(&out, "%s = %s, section-name=%s\n", ep.Name, ep.Type, ep.SectionName)
			}
		}
		for _, ep := range resolved.ExtraProxies {
			if len(ep.SectionLines) == 0 {
				continue
			}
			sectionTitle := ""
			switch ep.Type {
			case "wireguard":
				sectionTitle = "[WireGuard " + ep.SectionName + "]"
			case "tailscale":
				sectionTitle = "[Tailscale " + ep.SectionName + "]"
			}
			if sectionTitle == "" {
				continue
			}
			out.WriteString("\n")
			out.WriteString(sectionTitle)
			out.WriteString("\n")
			for _, secLine := range ep.SectionLines {
				out.WriteString(secLine)
				out.WriteString("\n")
			}
		}
	}

	regionEnabled := resolved.RegionGroups.Enabled != nil && *resolved.RegionGroups.Enabled
	regionNames := make([]string, 0, len(surgeContext.regionGroups))
	for _, rg := range surgeContext.regionGroups {
		if name, ok := rg["name"].(string); ok && name != "" {
			regionNames = append(regionNames, name)
		}
	}
	groupMap := make(map[string]ProxyGroupSpec, len(resolved.ProxyGroups))
	for _, g := range resolved.ProxyGroups {
		groupMap[g.Name] = g
	}
	regionTestURL := firstNonEmpty(resolved.RegionGroups.URL, resolved.TestURL)
	regionInterval := resolved.RegionGroups.Interval
	if regionInterval <= 0 {
		regionInterval = 120
	}
	regionTolerance := resolved.RegionGroups.Tolerance
	if regionTolerance <= 0 {
		regionTolerance = 200
	}
	regionTimeout := resolved.RegionGroups.Timeout
	if regionTimeout <= 0 {
		regionTimeout = 15
	}

	out.WriteString("\n[Proxy Group]\n")
	for _, entry := range resolved.GroupOrder {
		if entry == TokenRegionGroups {
			if !regionEnabled {
				continue
			}
			firstRegion := true
			for _, rg := range surgeContext.regionGroups {
				rgName, _ := rg["name"].(string)
				rgProxies, _ := rg["proxy_names"].([]string)
				rgIcon, _ := rg["icon_url"].(string)
				if len(rgProxies) == 0 {
					continue
				}
				if firstRegion {
					writeSurgeComments(&out, resolved.RegionGroups.Comment)
					firstRegion = false
				}
				out.WriteString(formatSurgeProxyGroup(ProxyGroupSpec{
					Name:      rgName,
					Type:      "url-test",
					URL:       regionTestURL,
					Interval:  regionInterval,
					Tolerance: regionTolerance,
					Timeout:   regionTimeout,
					Proxies:   rgProxies,
					Icon:      rgIcon,
				}))
				out.WriteString("\n")
			}
			continue
		}
		g, ok := groupMap[entry]
		if !ok {
			continue
		}
		expanded := expandGroupMembers(g.Proxies, regionNames, surgeContext.proxyNames)
		if len(expanded) == 0 {
			expanded = []string{"DIRECT"}
		}
		g.Proxies = expanded
		writeSurgeComments(&out, g.Comment)
		out.WriteString(formatSurgeProxyGroup(g))
		out.WriteString("\n")
	}

	out.WriteString("\n[Rule]\n\n")
	for _, item := range resolved.Rules {
		writeSurgeComments(&out, item.Comment)
		for _, line := range item.Lines {
			out.WriteString(line)
			out.WriteString("\n")
		}
	}
	out.WriteString("FINAL,")
	out.WriteString(resolved.FinalTarget)
	out.WriteString("\n")
	return out.String(), nil
}

func formatSurgeProxyGroup(g ProxyGroupSpec) string {
	parts := []string{g.Type}
	parts = append(parts, g.Proxies...)
	if g.Type != "select" {
		if g.URL != "" {
			parts = append(parts, "url="+g.URL)
		}
		if g.Interval > 0 {
			parts = append(parts, fmt.Sprintf("interval=%d", g.Interval))
		}
		if g.Tolerance > 0 {
			parts = append(parts, fmt.Sprintf("tolerance=%d", g.Tolerance))
		}
		if g.Timeout > 0 {
			parts = append(parts, fmt.Sprintf("timeout=%d", g.Timeout))
		}
	}
	if g.Icon != "" {
		parts = append(parts, "icon-url="+g.Icon)
	}
	return g.Name + " = " + strings.Join(parts, ", ")
}

func expandGroupMembers(members []string, regionNames []string, proxyNames []string) []string {
	out := make([]string, 0, len(members)+len(regionNames)+len(proxyNames))
	for _, member := range members {
		switch member {
		case TokenRegionGroups:
			out = append(out, regionNames...)
		case TokenAllProxies:
			out = append(out, proxyNames...)
		default:
			out = append(out, member)
		}
	}
	return out
}

func anyGroupUsesToken(groups []ProxyGroupSpec, token string) bool {
	for _, g := range groups {
		for _, m := range g.Proxies {
			if m == token {
				return true
			}
		}
	}
	return false
}

func renderExtraClashProxyNode(ep ExtraProxySpec) (*yaml.Node, error) {
	pairs := []yamlNodePair{
		yamlPair("name", yamlString(ep.Name)),
		yamlPair("type", yamlString(ep.Type)),
	}
	if len(ep.Options) > 0 {
		keys := make([]string, 0, len(ep.Options))
		for k := range ep.Options {
			if k == "name" || k == "type" {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			valNode := &yaml.Node{}
			if err := valNode.Encode(ep.Options[k]); err != nil {
				return nil, err
			}
			pairs = append(pairs, yamlPair(k, valNode))
		}
	}
	return yamlMapping(pairs...), nil
}

func renderClashProxyGroupNode(g ProxyGroupSpec) (*yaml.Node, error) {
	entry := struct {
		Name      string   `yaml:"name"`
		Type      string   `yaml:"type"`
		Proxies   []string `yaml:"proxies"`
		URL       string   `yaml:"url,omitempty"`
		Interval  int      `yaml:"interval,omitempty"`
		Tolerance int      `yaml:"tolerance,omitempty"`
		Timeout   int      `yaml:"timeout,omitempty"`
		Strategy  string   `yaml:"strategy,omitempty"`
		Icon      string   `yaml:"icon,omitempty"`
	}{
		Name:      g.Name,
		Type:      g.Type,
		Proxies:   g.Proxies,
		URL:       g.URL,
		Interval:  g.Interval,
		Tolerance: g.Tolerance,
		Timeout:   g.Timeout,
		Strategy:  g.Strategy,
		Icon:      g.Icon,
	}
	node := &yaml.Node{}
	if err := node.Encode(entry); err != nil {
		return nil, err
	}
	if comment := formatYAMLHeadComment(g.Comment); comment != "" {
		node.HeadComment = comment
	}
	return node, nil
}

func commentLines(comment string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(comment), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func formatYAMLHeadComment(comment string) string {
	lines := commentLines(comment)
	if len(lines) == 0 {
		return ""
	}
	for i, line := range lines {
		lines[i] = "# " + line
	}
	return strings.Join(lines, "\n")
}

func writeYAMLComments(out *strings.Builder, indent string, comment string) {
	for _, line := range commentLines(comment) {
		out.WriteString(indent)
		out.WriteString("# ")
		out.WriteString(line)
		out.WriteString("\n")
	}
}

func writeSurgeComments(out *strings.Builder, comment string) {
	for _, line := range commentLines(comment) {
		out.WriteString("# > ")
		out.WriteString(line)
		out.WriteString("\n")
	}
}

func encodeYAMLBlock(value any, indent int) (string, error) {
	var buffer bytes.Buffer
	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(2)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	text := strings.TrimRight(buffer.String(), "\n")
	if indent > 0 && text != "" {
		prefix := strings.Repeat(" ", indent)
		lines := strings.Split(text, "\n")
		for index, line := range lines {
			if line != "" {
				lines[index] = prefix + line
			}
		}
		text = strings.Join(lines, "\n")
	}
	return text, nil
}
