package sub

import (
	"fmt"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

var (
	builtinManifestOnce sync.Once
	builtinManifests    map[string]BuiltinManifest
	builtinManifestErr  error
)

// GetBuiltinManifest 返回指定格式的内置默认结构清单。
func GetBuiltinManifest(format string) (BuiltinManifest, error) {
	builtinManifestOnce.Do(func() {
		builtinManifests, builtinManifestErr = loadAllBuiltinManifests()
	})
	if builtinManifestErr != nil {
		return BuiltinManifest{}, builtinManifestErr
	}
	manifest, ok := builtinManifests[format]
	if !ok {
		return BuiltinManifest{}, fmt.Errorf("unsupported subscription format %q", format)
	}
	return cloneBuiltinManifest(manifest), nil
}

func cloneBuiltinManifest(m BuiltinManifest) BuiltinManifest {
	out := m
	out.ExtraProxies = make([]BuiltinExtraProxy, len(m.ExtraProxies))
	for i, ep := range m.ExtraProxies {
		out.ExtraProxies[i] = ep
		out.ExtraProxies[i].ExtraProxySpec = cloneExtraProxy(ep.ExtraProxySpec)
	}
	out.ProxyGroups = make([]BuiltinProxyGroup, len(m.ProxyGroups))
	for i, g := range m.ProxyGroups {
		out.ProxyGroups[i] = g
		out.ProxyGroups[i].ProxyGroupSpec = cloneProxyGroup(g.ProxyGroupSpec)
	}
	out.GroupOrder = append([]string(nil), m.GroupOrder...)
	out.RuleProviders = append([]RuleProviderSpec(nil), m.RuleProviders...)
	out.Rules = make([]BuiltinRuleItem, len(m.Rules))
	for i, r := range m.Rules {
		out.Rules[i] = r
		out.Rules[i].SampleRules = append([]string(nil), r.SampleRules...)
		out.Rules[i].packRules = append([]string(nil), r.packRules...)
	}
	return out
}

func loadAllBuiltinManifests() (map[string]BuiltinManifest, error) {
	clashM, err := parseClashManifest()
	if err != nil {
		return nil, fmt.Errorf("clash builtin manifest: %w", err)
	}
	premiumM, err := parsePremiumManifest()
	if err != nil {
		return nil, fmt.Errorf("premium builtin manifest: %w", err)
	}
	surgeM, err := parseSurgeManifest()
	if err != nil {
		return nil, fmt.Errorf("surge builtin manifest: %w", err)
	}
	return map[string]BuiltinManifest{
		FormatClash:   clashM,
		FormatPremium: premiumM,
		FormatSurge:   surgeM,
	}, nil
}

func parseClashManifest() (BuiltinManifest, error) {
	source, err := BuiltinTemplate(ClashTemplateName)
	if err != nil {
		return BuiltinManifest{}, err
	}
	header, body, ok := strings.Cut(source, "proxies:\n")
	if !ok {
		return BuiltinManifest{}, fmt.Errorf("missing proxies section")
	}
	groupsStart := strings.Index(body, "proxy-groups:\n")
	rulesStart := strings.Index(body, "rules:\n")
	if groupsStart < 0 || rulesStart < 0 || rulesStart <= groupsStart {
		return BuiltinManifest{}, fmt.Errorf("missing proxy-groups or rules section")
	}

	// 解析静态分组（{{ proxy_groups | yaml_block }} 之后的内置分组）。
	groupsBlock := body[groupsStart+len("proxy-groups:\n") : rulesStart]
	groupsBlock = strings.Replace(groupsBlock, "{{ proxy_groups | yaml_block }}\n", "", 1)
	var staticGroups []ProxyGroupSpec
	if err := yaml.Unmarshal([]byte(groupsBlock), &staticGroups); err != nil {
		return BuiltinManifest{}, fmt.Errorf("parse proxy-groups: %w", err)
	}

	baseGroups := []ProxyGroupSpec{
		{Name: "AllProxy", Type: "select", Proxies: []string{"auto", "loadbalance", TokenAllProxies, "DIRECT"}},
		{Name: "loadbalance", Type: "load-balance", URL: testURL, Interval: 300, Strategy: "round-robin", Proxies: []string{TokenAllProxies}},
		{Name: "auto", Type: "url-test", URL: testURL, Interval: 300, Proxies: []string{TokenAllProxies}},
		{Name: "Final", Type: "select", Proxies: []string{"AllProxy", "DIRECT", TokenAllProxies}},
	}
	allGroups := make([]BuiltinProxyGroup, 0, len(baseGroups)+len(staticGroups))
	groupOrder := make([]string, 0, len(baseGroups)+len(staticGroups))
	for _, g := range append(baseGroups, staticGroups...) {
		allGroups = append(allGroups, BuiltinProxyGroup{ProxyGroupSpec: g, DefaultEnabled: true})
		groupOrder = append(groupOrder, g.Name)
	}

	rulesLines := strings.Split(strings.TrimSpace(body[rulesStart+len("rules:\n"):]), "\n")
	rawRules := make([]string, 0, len(rulesLines))
	finalTarget := "Final"
	for _, line := range rulesLines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "- ") {
			continue
		}
		ruleText := strings.TrimPrefix(trimmed, "- ")
		if strings.HasPrefix(ruleText, "MATCH,") {
			finalTarget = strings.TrimSpace(strings.TrimPrefix(ruleText, "MATCH,"))
			continue
		}
		rawRules = append(rawRules, ruleText)
	}

	packs := buildClashRulePacks(rawRules)
	enabled := false
	return BuiltinManifest{
		Format:                FormatClash,
		SupportsRuleProviders: false,
		SupportsExtraProxies:  false,
		DefaultHeader:         header,
		DefaultTestURL:        testURL,
		DefaultFinalTarget:    finalTarget,
		DefaultRegionGroups:   RegionGroupsConfig{Enabled: &enabled, URL: testURL, Interval: 120, Tolerance: 200},
		ExtraProxies:          []BuiltinExtraProxy{},
		ProxyGroups:           allGroups,
		GroupOrder:            groupOrder,
		RuleProviders:         []RuleProviderSpec{},
		Rules:                 packs,
	}, nil
}

// buildClashRulePacks 把连续同目标的 Clash 内联规则归并为语义分组，保持顺序和文本完全不变。
func buildClashRulePacks(rawRules []string) []BuiltinRuleItem {
	type packAcc struct {
		target string
		lines  []string
	}
	var accs []packAcc
	for _, line := range rawRules {
		target, _ := ruleTarget(line)
		if len(accs) == 0 || accs[len(accs)-1].target != target {
			accs = append(accs, packAcc{target: target, lines: []string{line}})
		} else {
			accs[len(accs)-1].lines = append(accs[len(accs)-1].lines, line)
		}
	}

	slugCounts := map[string]int{}
	items := make([]BuiltinRuleItem, 0, len(accs))
	for _, acc := range accs {
		slug := strings.ToLower(strings.NewReplacer("-", "_", " ", "_", ".", "_").Replace(acc.target))
		if len(acc.lines) == 1 && strings.HasPrefix(acc.lines[0], "GEOIP,CN,") {
			slug = "geoip_cn"
		}
		slugCounts[slug]++
		id := "pack_" + slug
		if slugCounts[slug] > 1 {
			id = fmt.Sprintf("%s_%d", id, slugCounts[slug])
		}
		label := acc.target
		if id == "pack_geoip_cn" {
			label = "GEOIP CN"
		}
		sampleCount := min(len(acc.lines), 5)
		items = append(items, BuiltinRuleItem{
			ID:             id,
			Label:          label,
			Target:         acc.target,
			DefaultEnabled: true,
			IsPack:         true,
			RuleCount:      len(acc.lines),
			SampleRules:    append([]string(nil), acc.lines[:sampleCount]...),
			packRules:      acc.lines,
		})
	}
	return items
}

func parsePremiumManifest() (BuiltinManifest, error) {
	source, err := BuiltinTemplate(PremiumClashTemplateName)
	if err != nil {
		return BuiltinManifest{}, err
	}
	header, body, ok := strings.Cut(source, "proxies:\n")
	if !ok {
		return BuiltinManifest{}, fmt.Errorf("missing proxies section")
	}
	groupsStart := strings.Index(body, "proxy-groups:\n")
	providersStart := strings.Index(body, "rule-providers:\n")
	rulesStart := strings.Index(body, "rules:\n")
	if groupsStart < 0 || providersStart < 0 || rulesStart < 0 {
		return BuiltinManifest{}, fmt.Errorf("missing proxy-groups, rule-providers or rules section")
	}

	// 把模板中的 Jinja 循环和变量替换为结构化占位符后再解析 YAML。
	groupsRaw := body[groupsStart+len("proxy-groups:\n") : providersStart]
	groupsRaw = stripRegionLoopBlock(groupsRaw)
	groupsRaw = strings.ReplaceAll(groupsRaw,
		"{% for region_group in surge_region_groups %}\n      - {{ region_group.name }}\n{% endfor %}",
		"      - \""+TokenRegionGroups+"\"")
	groupsRaw = strings.ReplaceAll(groupsRaw,
		"{% for proxy_name in proxy_names %}\n      - {{ proxy_name | tojson }}\n{% endfor %}",
		"      - \""+TokenAllProxies+"\"")
	groupsRaw = strings.ReplaceAll(groupsRaw, "{{ test_url }}", testURL)

	var parsedGroups []ProxyGroupSpec
	if err := yaml.Unmarshal([]byte(groupsRaw), &parsedGroups); err != nil {
		return BuiltinManifest{}, fmt.Errorf("parse premium proxy-groups: %w", err)
	}

	extraProxies := []BuiltinExtraProxy{
		{
			DefaultEnabled: false,
			ExtraProxySpec: ExtraProxySpec{
				ID:   "ts",
				Name: "ts",
				Type: "tailscale",
				Options: map[string]any{
					"hostname":      "mihomo-client",
					"auth-key":      "tskey-auth-xxx",
					"state-dir":     "./tailscale-state",
					"accept-routes": true,
					"udp":           true,
				},
			},
		},
	}

	groups := make([]BuiltinProxyGroup, 0, len(parsedGroups)+2)
	groupOrder := make([]string, 0, len(parsedGroups)+3)
	for _, g := range parsedGroups {
		groups = append(groups, BuiltinProxyGroup{ProxyGroupSpec: g, DefaultEnabled: true})
		groupOrder = append(groupOrder, g.Name)
		if g.Name == "AutoGroup" {
			groupOrder = append(groupOrder, TokenRegionGroups)
		}
	}
	// 预置默认关闭的内网 Tailscale 代理组，用户在面板一键开启 ts 时可直接启用。
	groups = append(groups,
		BuiltinProxyGroup{
			DefaultEnabled: false,
			ProxyGroupSpec: ProxyGroupSpec{
				Name:    "LAN10_1_1",
				Type:    "select",
				Proxies: []string{"ts", "DIRECT"},
				Icon:    "https://raw.githubusercontent.com/sunliang711/icons/main/lan.png",
			},
		},
		BuiltinProxyGroup{
			DefaultEnabled: false,
			ProxyGroupSpec: ProxyGroupSpec{
				Name:    "LAN10_2",
				Type:    "select",
				Proxies: []string{"ts", "DIRECT"},
				Icon:    "https://raw.githubusercontent.com/sunliang711/icons/main/lan.png",
			},
		},
	)
	groupOrder = append(groupOrder, "LAN10_1_1", "LAN10_2")

	// 解析 rule-providers（保持定义顺序）。
	providersRaw := body[providersStart+len("rule-providers:\n") : rulesStart]
	var providersDoc yaml.Node
	if err := yaml.Unmarshal([]byte(providersRaw), &providersDoc); err != nil {
		return BuiltinManifest{}, fmt.Errorf("parse rule-providers: %w", err)
	}
	providers := make([]RuleProviderSpec, 0)
	if len(providersDoc.Content) > 0 && providersDoc.Content[0].Kind == yaml.MappingNode {
		mapping := providersDoc.Content[0]
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			nameNode := mapping.Content[i]
			valNode := mapping.Content[i+1]
			var spec RuleProviderSpec
			if err := valNode.Decode(&spec); err != nil {
				return BuiltinManifest{}, fmt.Errorf("decode rule-provider %s: %w", nameNode.Value, err)
			}
			spec.Name = nameNode.Value
			providers = append(providers, spec)
		}
	}

	rulesLines := strings.Split(strings.TrimSpace(body[rulesStart+len("rules:\n"):]), "\n")
	rules := []BuiltinRuleItem{
		{
			ID:             "lan_10_1_1",
			Label:          "内网 10.1.1.0/24",
			Rule:           "IP-CIDR,10.1.1.0/24,LAN10_1_1,no-resolve",
			Target:         "LAN10_1_1",
			Comment:        "内网流量走 Tailscale（需先启用 ts 与 LAN10_1_1）",
			DefaultEnabled: false,
		},
		{
			ID:             "lan_10_2",
			Label:          "内网 10.2.0.0/16",
			Rule:           "IP-CIDR,10.2.0.0/16,LAN10_2,no-resolve",
			Target:         "LAN10_2",
			Comment:        "内网流量走 Tailscale（需先启用 ts 与 LAN10_2）",
			DefaultEnabled: false,
		},
	}
	finalTarget := "FinalList"
	for idx, line := range rulesLines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "- ") {
			continue
		}
		ruleText := strings.TrimPrefix(trimmed, "- ")
		if strings.HasPrefix(ruleText, "MATCH,") {
			finalTarget = strings.TrimSpace(strings.TrimPrefix(ruleText, "MATCH,"))
			continue
		}
		if strings.HasPrefix(ruleText, "RULE-SET,ChinaIPRules,") {
			rules = append(rules,
				BuiltinRuleItem{
					ID:             "lan_10_1_1_dns",
					Label:          "内网 10.1.1.0/24（DNS）",
					Rule:           "IP-CIDR,10.1.1.0/24,LAN10_1_1",
					Target:         "LAN10_1_1",
					Comment:        "域名解析出 10.1.1.0/24 时走内网组（需先启用 ts 与 LAN10_1_1）",
					DefaultEnabled: false,
				},
				BuiltinRuleItem{
					ID:             "lan_10_2_dns",
					Label:          "内网 10.2.0.0/16（DNS）",
					Rule:           "IP-CIDR,10.2.0.0/16,LAN10_2",
					Target:         "LAN10_2",
					Comment:        "域名解析出 10.2.0.0/16 时走内网组（需先启用 ts 与 LAN10_2）",
					DefaultEnabled: false,
				},
				BuiltinRuleItem{
					ID:             "lan_192_168_dns",
					Label:          "内网 192.168.0.0/16（DNS）",
					Rule:           "IP-CIDR,192.168.0.0/16,DIRECT",
					Target:         "DIRECT",
					Comment:        "域名解析出 192.168.0.0/16 时直连",
					DefaultEnabled: false,
				},
			)
		}
		target, _ := ruleTarget(ruleText)
		id, label := builtinRuleIdentity(ruleText, idx)
		rules = append(rules, BuiltinRuleItem{
			ID:             id,
			Label:          label,
			Rule:           ruleText,
			Target:         target,
			DefaultEnabled: true,
		})
	}

	enabled := true
	return BuiltinManifest{
		Format:                FormatPremium,
		SupportsRuleProviders: true,
		SupportsExtraProxies:  true,
		DefaultHeader:         header,
		DefaultTestURL:        testURL,
		DefaultRuleSetBaseURL: DefaultRuleSetBaseURL,
		DefaultFinalTarget:    finalTarget,
		DefaultRegionGroups:   RegionGroupsConfig{Enabled: &enabled, URL: testURL, Interval: 120, Tolerance: 200},
		ExtraProxies:          extraProxies,
		ProxyGroups:           groups,
		GroupOrder:            groupOrder,
		RuleProviders:         providers,
		Rules:                 rules,
	}, nil
}

func stripRegionLoopBlock(groupsRaw string) string {
	startTag := "{% for region_group in surge_region_groups %}\n  - name: {{ region_group.name }}"
	start := strings.Index(groupsRaw, startTag)
	if start < 0 {
		return groupsRaw
	}
	rest := groupsRaw[start:]
	// 该块末尾连续两个 {% endfor %}。
	firstEnd := strings.Index(rest, "{% endfor %}")
	if firstEnd < 0 {
		return groupsRaw
	}
	afterFirst := rest[firstEnd+len("{% endfor %}"):]
	secondEnd := strings.Index(afterFirst, "{% endfor %}")
	if secondEnd < 0 {
		return groupsRaw
	}
	endOffset := start + firstEnd + len("{% endfor %}") + secondEnd + len("{% endfor %}")
	if endOffset < len(groupsRaw) && groupsRaw[endOffset] == '\n' {
		endOffset++
	}
	return groupsRaw[:start] + groupsRaw[endOffset:]
}

func parseSurgeManifest() (BuiltinManifest, error) {
	source, err := BuiltinTemplate(SurgeTemplateName)
	if err != nil {
		return BuiltinManifest{}, err
	}
	// 去掉最前面的 managed_config_url Jinja 行，基础头部由 [General] 起算。
	generalIdx := strings.Index(source, "[General]")
	proxyIdx := strings.Index(source, "[Proxy]")
	groupIdx := strings.Index(source, "[Proxy Group]")
	ruleIdx := strings.Index(source, "[Rule]")
	if generalIdx < 0 || proxyIdx < 0 || groupIdx < 0 || ruleIdx < 0 {
		return BuiltinManifest{}, fmt.Errorf("missing Surge sections")
	}

	header := source[generalIdx:proxyIdx]
	header = strings.ReplaceAll(header, "{{ test_url }}", testURL)
	header = strings.ReplaceAll(header, "{{ surge_skip_proxy }}", surgeSkipProxy)

	extraProxies := parseSurgeBuiltinExtraProxies(source[proxyIdx:groupIdx])

	groupsSection := source[groupIdx+len("[Proxy Group]") : ruleIdx]
	groups := make([]BuiltinProxyGroup, 0)
	groupOrder := make([]string, 0)
	for _, rawLine := range strings.Split(groupsSection, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "{%") {
			continue
		}
		line = strings.ReplaceAll(line, "{{ test_url }}", testURL)
		line = strings.ReplaceAll(line, "{{ surge_proxylist_icon_url }}", surgeProxyListIconURL)
		line = strings.ReplaceAll(line, "{{ surge_auto_icon_url }}", surgeAutoIconURL)
		line = strings.ReplaceAll(line, "{% for region_group in surge_region_groups %}, {{ region_group.name }}{% endfor %}", ", "+TokenRegionGroups)
		line = strings.ReplaceAll(line, "{% for proxy_name in surge_proxy_names %}, {{ proxy_name }}{% endfor %}", ", "+TokenAllProxies)

		name, rhs, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		spec, err := parseSurgeProxyGroupLine(name, strings.TrimSpace(rhs))
		if err != nil {
			return BuiltinManifest{}, fmt.Errorf("parse surge group %s: %w", name, err)
		}
		groups = append(groups, BuiltinProxyGroup{ProxyGroupSpec: spec, DefaultEnabled: true})
		groupOrder = append(groupOrder, name)
		if name == "FinalList" {
			groupOrder = append(groupOrder, TokenRegionGroups)
		}
	}

	ruleSection := source[ruleIdx+len("[Rule]"):]
	rules := make([]BuiltinRuleItem, 0)
	finalTarget := "FinalList"
	var pendingComment string
	for idx, rawLine := range strings.Split(ruleSection, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if strings.HasPrefix(line, "# > ") {
				pendingComment = strings.TrimSpace(strings.TrimPrefix(line, "# > "))
			}
			continue
		}
		if strings.HasPrefix(line, "FINAL,") {
			finalTarget = strings.TrimSpace(strings.TrimPrefix(line, "FINAL,"))
			continue
		}
		target, _ := ruleTarget(line)
		id, label := builtinRuleIdentity(line, idx)
		rules = append(rules, BuiltinRuleItem{
			ID:             id,
			Label:          label,
			Rule:           line,
			Target:         target,
			Comment:        pendingComment,
			DefaultEnabled: true,
		})
		pendingComment = ""
	}

	enabled := true
	return BuiltinManifest{
		Format:                FormatSurge,
		SupportsRuleProviders: false,
		SupportsExtraProxies:  true,
		DefaultHeader:         header,
		DefaultTestURL:        testURL,
		DefaultRuleSetBaseURL: DefaultRuleSetBaseURL,
		DefaultFinalTarget:    finalTarget,
		DefaultRegionGroups:   RegionGroupsConfig{Enabled: &enabled, URL: testURL, Interval: 120, Tolerance: 200, Timeout: 15},
		ExtraProxies:          extraProxies,
		ProxyGroups:           groups,
		GroupOrder:            groupOrder,
		RuleProviders:         []RuleProviderSpec{},
		Rules:                 rules,
	}, nil
}

func parseSurgeBuiltinExtraProxies(proxySection string) []BuiltinExtraProxy {
	lines := strings.Split(proxySection, "\n")
	type sectionData struct {
		kind    string
		comment string
		lines   []string
	}
	sections := map[string]*sectionData{}
	var currentSection string
	var pendingComment string
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "{%") {
			continue
		}
		if strings.HasPrefix(line, "#") {
			currentSection = ""
			text := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "#"), ">"))
			if text != "" {
				if pendingComment != "" {
					pendingComment += "\n" + text
				} else {
					pendingComment = text
				}
			}
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			header := strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			kind, name, ok := strings.Cut(header, " ")
			if ok && (kind == "WireGuard" || kind == "Tailscale") {
				currentSection = name
				sections[name] = &sectionData{kind: strings.ToLower(kind), comment: pendingComment}
			} else {
				currentSection = ""
			}
			pendingComment = ""
			continue
		}
		pendingComment = ""
		if currentSection != "" {
			sections[currentSection].lines = append(sections[currentSection].lines, line)
		}
	}

	out := make([]BuiltinExtraProxy, 0)
	pendingComment = ""
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "{%") {
			continue
		}
		if strings.HasPrefix(line, "#") {
			text := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "#"), ">"))
			if text != "" {
				if pendingComment != "" {
					pendingComment += "\n" + text
				} else {
					pendingComment = text
				}
			}
			continue
		}
		if strings.HasPrefix(line, "[") && line != "[Proxy]" {
			break
		}
		if line == "[Proxy]" {
			pendingComment = ""
			continue
		}
		name, rhs, ok := strings.Cut(line, "=")
		if !ok {
			pendingComment = ""
			continue
		}
		name = strings.TrimSpace(name)
		parts := splitRuleParts(rhs)
		if len(parts) == 0 {
			pendingComment = ""
			continue
		}
		proxyType := strings.TrimSpace(parts[0])
		if proxyType != "wireguard" && proxyType != "tailscale" {
			pendingComment = ""
			continue
		}
		var secName string
		for _, p := range parts[1:] {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.TrimSpace(k) == "section-name" {
				secName = strings.TrimSpace(v)
			}
		}
		var secLines []string
		comment := pendingComment
		if sec, ok := sections[secName]; ok {
			secLines = append([]string(nil), sec.lines...)
			if comment == "" {
				comment = sec.comment
			}
		}
		pendingComment = ""
		out = append(out, BuiltinExtraProxy{
			DefaultEnabled: true,
			ExtraProxySpec: ExtraProxySpec{
				ID:           name,
				Name:         name,
				Type:         proxyType,
				SectionName:  secName,
				SectionLines: secLines,
				Comment:      comment,
			},
		})
	}
	return out
}

func parseSurgeProxyGroupLine(name string, rhs string) (ProxyGroupSpec, error) {
	parts := splitRuleParts(rhs)
	if len(parts) < 2 {
		return ProxyGroupSpec{}, fmt.Errorf("invalid proxy group line for %s", name)
	}
	spec := ProxyGroupSpec{
		Name: name,
		Type: strings.TrimSpace(parts[0]),
	}
	for _, rawPart := range parts[1:] {
		part := strings.TrimSpace(rawPart)
		if part == "" {
			continue
		}
		if key, val, ok := strings.Cut(part, "="); ok {
			key = strings.TrimSpace(key)
			val = strings.TrimSpace(val)
			switch key {
			case "url":
				spec.URL = val
			case "icon-url":
				spec.Icon = val
			case "interval":
				_, _ = fmt.Sscanf(val, "%d", &spec.Interval)
			case "tolerance":
				_, _ = fmt.Sscanf(val, "%d", &spec.Tolerance)
			case "timeout":
				_, _ = fmt.Sscanf(val, "%d", &spec.Timeout)
			}
			continue
		}
		spec.Proxies = append(spec.Proxies, part)
	}
	return spec, nil
}

func builtinRuleIdentity(ruleText string, index int) (string, string) {
	parts := splitRuleParts(ruleText)
	if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") {
		src := strings.TrimSpace(parts[1])
		// Surge uses full URL; Premium uses provider name like ClaudeRules.
		if slash := strings.LastIndex(src, "/"); slash >= 0 {
			file := strings.TrimSuffix(src[slash+1:], ".list")
			file = strings.TrimSuffix(file, ".yaml")
			slug := sanitizeID(file)
			return "ruleset_" + slug, file
		}
		return "ruleset_" + sanitizeID(src), src
	}
	if len(parts) >= 2 {
		val := strings.TrimSpace(parts[1])
		hasNoResolve := strings.Contains(strings.ToLower(ruleText), "no-resolve")
		switch {
		case strings.HasPrefix(val, "10.1.1.0/24"):
			if hasNoResolve {
				return "lan_10_1_1", "内网 10.1.1.0/24"
			}
			return "lan_10_1_1_dns", "内网 10.1.1.0/24（DNS）"
		case strings.HasPrefix(val, "10.2.0.0/16"):
			if hasNoResolve {
				return "lan_10_2", "内网 10.2.0.0/16"
			}
			return "lan_10_2_dns", "内网 10.2.0.0/16（DNS）"
		case strings.HasPrefix(val, "192.168.0.0/16"):
			if hasNoResolve {
				return "lan_192_168", "内网 192.168.0.0/16"
			}
			return "lan_192_168_dns", "内网 192.168.0.0/16（DNS）"
		}
		return fmt.Sprintf("rule_%s", sanitizeID(val)), val
	}
	return fmt.Sprintf("rule_%d", index), ruleText
}

func sanitizeID(s string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range strings.ToLower(s) {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}
