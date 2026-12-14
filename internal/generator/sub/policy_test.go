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
