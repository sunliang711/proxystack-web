package sub_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	subgen "proxystack-web/internal/generator/sub"
)

func TestBuiltinManifestsResolveAndValidate(t *testing.T) {
	for _, format := range []string{subgen.FormatClash, subgen.FormatPremium, subgen.FormatSurge} {
		manifest, err := subgen.GetBuiltinManifest(format)
		require.NoError(t, err, format)
		require.NotEmpty(t, manifest.DefaultHeader, format)
		require.NotEmpty(t, manifest.ProxyGroups, format)
		require.NotEmpty(t, manifest.Rules, format)

		seenIDs := map[string]bool{}
		for _, rule := range manifest.Rules {
			require.False(t, seenIDs[rule.ID], "duplicate builtin rule id %s in %s", rule.ID, format)
			seenIDs[rule.ID] = true
		}

		resolved, err := subgen.ResolvePolicy(format, subgen.FormatPolicy{})
		require.NoError(t, err, format)
		require.Equal(t, manifest.DefaultFinalTarget, resolved.FinalTarget, format)
	}

	// 验证内置 Surge 清单已清理旧注释并默认启用 ts。
	surgeManifest, err := subgen.GetBuiltinManifest(subgen.FormatSurge)
	require.NoError(t, err)
	require.Len(t, surgeManifest.ExtraProxies, 3)
	require.Equal(t, "ts", surgeManifest.ExtraProxies[2].Name)
	require.True(t, surgeManifest.ExtraProxies[2].DefaultEnabled)
	require.Equal(t, "Tailscale", surgeManifest.ExtraProxies[2].SectionName)

	// 验证内置 Premium 清单预置了默认关闭的 ts 节点与 LAN 分组。
	premiumManifest, err := subgen.GetBuiltinManifest(subgen.FormatPremium)
	require.NoError(t, err)
	require.Len(t, premiumManifest.ExtraProxies, 1)
	require.Equal(t, "ts", premiumManifest.ExtraProxies[0].Name)
	require.False(t, premiumManifest.ExtraProxies[0].DefaultEnabled)

	// 验证 Surge 与 Premium 清单均在 Telegram 前包含 Seagm 分组与规则，普通 Clash 不包含。
	surgeGroupIdx := make(map[string]int, len(surgeManifest.GroupOrder))
	for i, name := range surgeManifest.GroupOrder {
		surgeGroupIdx[name] = i
	}
	require.Contains(t, surgeGroupIdx, "Seagm")
	require.Less(t, surgeGroupIdx["Seagm"], surgeGroupIdx["Telegram"])

	premiumGroupIdx := make(map[string]int, len(premiumManifest.GroupOrder))
	for i, name := range premiumManifest.GroupOrder {
		premiumGroupIdx[name] = i
	}
	require.Contains(t, premiumGroupIdx, "Seagm")
	require.Less(t, premiumGroupIdx["Seagm"], premiumGroupIdx["Telegram"])

	clashManifest, err := subgen.GetBuiltinManifest(subgen.FormatClash)
	require.NoError(t, err)
	for _, g := range clashManifest.ProxyGroups {
		require.NotEqual(t, "Seagm", g.Name)
	}
}

func TestStructuredRendererMatchesBuiltinSemantics(t *testing.T) {
	index := buildManualIndex(t)

	for _, format := range []string{subgen.FormatClash, subgen.FormatPremium} {
		builtinOut, err := subgen.Render(format, index, "alice", "", subgen.SurgeManaged{})
		require.NoError(t, err)

		// 传入自定义 TestURL = 默认 TestURL 强制走结构化渲染器。
		policy := subgen.FormatPolicy{TestURL: "http://www.gstatic.com/generate_204"}
		structuredOut, err := subgen.RenderWithPolicy(format, index, "alice", "", policy, subgen.SurgeManaged{})
		require.NoError(t, err)

		var want, got map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(builtinOut), &want), format)
		require.NoError(t, yaml.Unmarshal([]byte(structuredOut), &got), format)
		require.Equal(t, want, got, format)
	}

	// Surge 对比非注释、非空行配置内容。
	builtinSurge, err := subgen.Render(subgen.FormatSurge, index, "alice", "", subgen.SurgeManaged{
		URL: "https://sub.example.com/s/alice/tok/surge", Interval: 3600, Strict: true,
	})
	require.NoError(t, err)
	structuredSurge, err := subgen.RenderWithPolicy(subgen.FormatSurge, index, "alice", "", subgen.FormatPolicy{
		TestURL: "http://www.gstatic.com/generate_204",
	}, subgen.SurgeManaged{
		URL: "https://sub.example.com/s/alice/tok/surge", Interval: 3600, Strict: true,
	})
	require.NoError(t, err)
	require.Equal(t, normalizeSurgeNonComments(builtinSurge), normalizeSurgeNonComments(structuredSurge))
}

func normalizeSurgeNonComments(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || (strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "#!MANAGED-CONFIG")) {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func TestPremiumTailscaleAndFineGrainedOverlay(t *testing.T) {
	index := buildManualIndex(t)
	policy := subgen.FormatPolicy{
		RuleSetBaseURL: "https://raw.githubusercontent.com/sunliang711/rule-set/refs/heads/main",
		EnabledExtraProxies: []string{"ts"},
		ExtraProxyOverrides: []subgen.ExtraProxySpec{
			{
				ID:   "ts",
				Name: "ts",
				Type: "tailscale",
				Options: map[string]any{
					"auth-key": "tskey-auth-real-secret",
					"hostname": "my-mac",
				},
			},
		},
		EnabledGroups: []string{"LAN10_1_1", "LAN10_2"},
		EnabledRules:  []string{"lan_10_1_1", "lan_10_2"},
		CustomGroups: []subgen.ProxyGroupSpec{
			{
				Name:    "Gemini",
				Type:    "select",
				Proxies: []string{"ProxyList", subgen.TokenRegionGroups, subgen.TokenAllProxies, "DIRECT"},
			},
		},
		CustomRules: []subgen.RuleSpec{
			{
				ID:        "custom_gemini",
				Rule:      "DOMAIN-SUFFIX,gemini.google.com,Gemini",
				Placement: "prepend",
			},
		},
	}

	rendered, err := subgen.RenderWithPolicy(subgen.FormatPremium, index, "alice", "", policy, subgen.SurgeManaged{})
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(rendered), &doc))

	require.Contains(t, rendered, "type: tailscale")
	require.Contains(t, rendered, "auth-key: tskey-auth-real-secret")
	require.Contains(t, rendered, "name: LAN10_1_1")
	require.Contains(t, rendered, "name: Gemini")
	require.Contains(t, rendered, "https://raw.githubusercontent.com/sunliang711/rule-set/refs/heads/main/clash/claude.yaml")
	require.Contains(t, rendered, "- DOMAIN-SUFFIX,gemini.google.com,Gemini")
	require.Contains(t, rendered, "- IP-CIDR,10.1.1.0/24,LAN10_1_1,no-resolve")
}

func TestClashRulePackTargetOverrideAndDisable(t *testing.T) {
	index := buildManualIndex(t)
	policy := subgen.FormatPolicy{
		DisabledGroups: []string{"Emby"},
		DisabledRules:  []string{"pack_emby"},
		RuleOverrides: []subgen.RuleOverride{
			{ID: "pack_netflix", Target: "AllProxy"},
		},
		CustomRules: []subgen.RuleSpec{
			{ID: "c1", Rule: "DOMAIN-SUFFIX,internal.corp,DIRECT", Placement: "prepend"},
		},
	}

	rendered, err := subgen.RenderWithPolicy(subgen.FormatClash, index, "alice", "", policy, subgen.SurgeManaged{})
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(rendered), &doc))
	require.NotContains(t, rendered, "emby.nexitally.com")
	require.Contains(t, rendered, "DOMAIN-SUFFIX,netflix.com, AllProxy")
	require.Contains(t, rendered, "DOMAIN-SUFFIX,internal.corp,DIRECT")
}

func TestPolicyValidationCatchesBrokenReferencesAndCycles(t *testing.T) {
	_, err := subgen.ResolvePolicy(subgen.FormatPremium, subgen.FormatPolicy{
		DisabledGroups: []string{"Claude"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "Claude")

	_, err = subgen.ResolvePolicy(subgen.FormatSurge, subgen.FormatPolicy{
		DisabledExtraProxies: []string{"ts"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "ts")

	_, err = subgen.ResolvePolicy(subgen.FormatPremium, subgen.FormatPolicy{
		CustomGroups: []subgen.ProxyGroupSpec{
			{Name: "A", Type: "select", Proxies: []string{"B"}},
			{Name: "B", Type: "select", Proxies: []string{"A"}},
		},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "cycle")
}

func TestUnifiedCommentsParseAndRenderIntoSubscriptions(t *testing.T) {
	// 1. 内置 Surge 清单同时解析出静态代理与规则的静态注释。
	surgeManifest, err := subgen.GetBuiltinManifest(subgen.FormatSurge)
	require.NoError(t, err)
	require.Equal(t, "wireguard 占位符，在module中覆盖", surgeManifest.ExtraProxies[0].Comment)
	require.Equal(t, "wireguard 占位符，在module中覆盖", surgeManifest.ExtraProxies[1].Comment)
	require.Equal(t, "tailscale 占位符，在module中覆盖", surgeManifest.ExtraProxies[2].Comment)

	index := buildManualIndex(t)

	// 2. Surge：代理、代理组（含 @region_groups）与规则统一使用 `# > 注释`（多行逐行加前缀）。
	surgeOut, err := subgen.RenderWithPolicy(subgen.FormatSurge, index, "alice", "", subgen.FormatPolicy{
		RegionGroups: subgen.RegionGroupsConfig{Comment: "按节点地区自动测速"},
		ExtraProxyOverrides: []subgen.ExtraProxySpec{
			{ID: "ts", Comment: "回家与办公室 Tailscale\n第二行说明"},
		},
		GroupOverrides: []subgen.ProxyGroupSpec{
			{Name: "ProxyList", Comment: "主力代理组"},
		},
		CustomRules: []subgen.RuleSpec{
			{ID: "c1", Rule: "DOMAIN,corp.internal,DIRECT", Placement: "prepend", Comment: "内网域名直连\n走本地DNS"},
		},
	}, subgen.SurgeManaged{})
	require.NoError(t, err)
	require.Contains(t, surgeOut, "# > 回家与办公室 Tailscale\n# > 第二行说明\nts = tailscale, section-name=Tailscale")
	require.Contains(t, surgeOut, "# > 主力代理组\nProxyList = select,")
	require.Contains(t, surgeOut, "# > 按节点地区自动测速\n🌐 其他地区 = url-test,")
	require.Contains(t, surgeOut, "# > 内网域名直连\n# > 走本地DNS\nDOMAIN,corp.internal,DIRECT")

	// 3. Premium Clash：四类注释统一渲染进 YAML 对应段落，不产生 `comment:` 属性键且 YAML 合法。
	premiumOut, err := subgen.RenderWithPolicy(subgen.FormatPremium, index, "alice", "", subgen.FormatPolicy{
		EnabledExtraProxies: []string{"ts"},
		ExtraProxyOverrides: []subgen.ExtraProxySpec{
			{ID: "ts", Comment: "Clash Tailscale 出站"},
		},
		RegionGroups: subgen.RegionGroupsConfig{Comment: "地区测速组"},
		GroupOverrides: []subgen.ProxyGroupSpec{
			{Name: "ProxyList", Comment: "默认主选择组\n可手动切换节点"},
		},
		RuleProviderOverrides: []subgen.RuleProviderSpec{
			{Name: "ClaudeRules", Comment: "Claude 规则集"},
		},
		RuleOverrides: []subgen.RuleOverride{
			{ID: "ruleset_clauderules", Comment: "Claude 分流规则"},
		},
		CustomRules: []subgen.RuleSpec{
			{ID: "c1", Rule: "DOMAIN,example.org,DIRECT", Placement: "prepend", Comment: "自定义直连"},
		},
	}, subgen.SurgeManaged{})
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(premiumOut), &doc))
	require.NotContains(t, premiumOut, "comment:")
	require.Contains(t, premiumOut, "  # Clash Tailscale 出站\n  - name: ts")
	require.Contains(t, premiumOut, "  # 默认主选择组\n  # 可手动切换节点\n  - name: ProxyList")
	require.Contains(t, premiumOut, "  # 地区测速组\n  - name: \"\\U0001F310 其他地区\"")
	require.Contains(t, premiumOut, "  # Claude 规则集\n  ClaudeRules:")
	require.Contains(t, premiumOut, "  # 自定义直连\n  - DOMAIN,example.org,DIRECT")
	require.Contains(t, premiumOut, "  # Claude 分流规则\n  - RULE-SET,ClaudeRules,Claude")
}
