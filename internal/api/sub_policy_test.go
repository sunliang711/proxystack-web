package api_test

import (
	"crypto/ed25519"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/api"
	"proxystack-web/internal/configdoc"
	"proxystack-web/internal/generator/sub"
	"proxystack-web/internal/subscription"
)

func TestSubTemplatesPolicyAPIAndBundleServe(t *testing.T) {
	h := newAdminHarness(t)

	created := h.mustDo(http.MethodPost, "/api/users", configdoc.User{
		Name: "alice", Enabled: true, ResetMode: "none", DailyLimitAction: "pause", Profiles: []configdoc.Profile{},
	}, http.StatusCreated)
	userID := int64(created["id"].(float64))

	res, body := h.do(http.MethodPut, "/api/manual-nodes", []configdoc.ManualNode{
		{
			User: "alice", Mode: configdoc.NodeStandard, Protocol: "socks5",
			Server: "proxy.example.com", Port: 1080, Remark: "HK-Node",
			Region: "HK", AuthType: "noauth", WSHeaders: map[string]string{},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, body)

	// 1. GET /api/sub-templates 返回 manifests 与初始空 policy。
	res, tmplView := h.do(http.MethodGet, "/api/sub-templates", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, tmplView)
	manifests := tmplView["manifests"].(map[string]any)
	require.Contains(t, manifests, "clash")
	require.Contains(t, manifests, "premium")
	require.Contains(t, manifests, "surge")

	// 2. 预览未保存的 Premium Clash 精细配置（启用 ts + 新增自定义组与规则）。
	res, previewRes := h.do(http.MethodPost, "/api/sub-templates/preview", map[string]any{
		"format":  "premium",
		"user_id": userID,
		"content": "",
		"policy": map[string]any{
			"enabled_extra_proxies": []string{"ts"},
			"enabled_groups":        []string{"LAN10_1_1"},
			"enabled_rules":         []string{"lan_10_1_1"},
			"custom_groups": []map[string]any{
				{"name": "Gemini", "type": "select", "proxies": []string{"ProxyList", "@region_groups", "@all_proxies", "DIRECT"}},
			},
			"custom_rules": []map[string]any{
				{"id": "custom_gem", "rule": "DOMAIN-SUFFIX,gemini.google.com,Gemini", "placement": "prepend"},
			},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, previewRes)
	previewText := previewRes["text"].(string)
	require.Contains(t, previewText, "type: tailscale")
	require.Contains(t, previewText, "name: Gemini")
	require.Contains(t, previewText, "DOMAIN-SUFFIX,gemini.google.com,Gemini")

	// 3. 非法配置（禁用被规则引用的组）应被 PUT /api/sub-templates 拒绝。
	res, errBody := h.do(http.MethodPut, "/api/sub-templates", map[string]any{
		"clash": "", "premium": "", "surge": "",
		"policy": map[string]any{
			"premium": map[string]any{
				"disabled_groups": []string{"Claude"},
			},
		},
	})
	require.Equal(t, http.StatusUnprocessableEntity, res.StatusCode, errBody)

	// 4. 保存合法精细配置并验证签名订阅包导出与订阅端渲染一致。
	res, saved := h.do(http.MethodPut, "/api/sub-templates", map[string]any{
		"clash": "", "premium": "", "surge": "",
		"policy": map[string]any{
			"premium": map[string]any{
				"enabled_extra_proxies": []string{"ts"},
				"enabled_groups":        []string{"LAN10_1_1"},
				"enabled_rules":         []string{"lan_10_1_1"},
				"custom_rules": []map[string]any{
					{"id": "c1", "rule": "DOMAIN-SUFFIX,example.org,DIRECT", "placement": "prepend"},
				},
			},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, saved)

	res, statusBody := h.do(http.MethodGet, "/api/sub-bundle", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, statusBody)
	pubKey, err := subscription.ParsePublicKey(statusBody["public_key"].(string))
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPost, h.base+"/api/sub-bundle/publish", nil)
	require.NoError(t, err)
	req.Header.Set(api.CSRFHeader, h.csrf)
	bundleRes, err := h.client.Do(req)
	require.NoError(t, err)
	defer bundleRes.Body.Close()
	require.Equal(t, http.StatusOK, bundleRes.StatusCode)
	bundleBytes, err := io.ReadAll(bundleRes.Body)
	require.NoError(t, err)

	snap, err := subscription.Open(bundleBytes, func(string) (ed25519.PublicKey, error) { return pubKey, nil })
	require.NoError(t, err)
	view, err := subscription.Merge(snap, nil)
	require.NoError(t, err)

	reqURL, _ := url.Parse("https://sub.example.com")
	served := view.Serve(snap.Users[0].Token, sub.FormatPremium, reqURL, time.Now())
	require.Equal(t, http.StatusOK, served.Status)
	require.Contains(t, string(served.Body), "type: tailscale")
	require.Contains(t, string(served.Body), "DOMAIN-SUFFIX,example.org,DIRECT")
}

func TestSubTemplatesNotesAreManagementOnly(t *testing.T) {
	h := newAdminHarness(t)

	created := h.mustDo(http.MethodPost, "/api/users", configdoc.User{
		Name: "bob", Enabled: true, ResetMode: "none", DailyLimitAction: "pause", Profiles: []configdoc.Profile{},
	}, http.StatusCreated)
	_ = created

	res, body := h.do(http.MethodPut, "/api/manual-nodes", []configdoc.ManualNode{
		{
			User: "bob", Mode: configdoc.NodeStandard, Protocol: "socks5",
			Server: "proxy.example.com", Port: 1080, Remark: "JP-Node",
			Region: "JP", AuthType: "noauth", WSHeaders: map[string]string{},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, body)

	const (
		groupNote    = "ADMIN_NOTE_PROXYLIST_ONLY"
		ruleNote     = "ADMIN_NOTE_FINAL_ONLY"
		providerNote = "ADMIN_NOTE_CLAUDE_PROVIDER_ONLY"
		extraNote    = "ADMIN_NOTE_TS_ONLY"
	)

	res, saved := h.do(http.MethodPut, "/api/sub-templates", map[string]any{
		"clash": "", "premium": "", "surge": "",
		"notes": map[string]any{
			"premium": map[string]any{
				"groups":         map[string]any{"ProxyList": groupNote, "empty": "   "},
				"rules":          map[string]any{"lan_10_1_1": ruleNote},
				"rule_providers": map[string]any{"ClaudeRules": providerNote},
				"extra_proxies":  map[string]any{"ts": extraNote},
			},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, saved)

	res, fetched := h.do(http.MethodGet, "/api/sub-templates", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, fetched)
	notes := fetched["current"].(map[string]any)["notes"].(map[string]any)["premium"].(map[string]any)
	require.Equal(t, groupNote, notes["groups"].(map[string]any)["ProxyList"])
	require.NotContains(t, notes["groups"].(map[string]any), "empty")
	require.Equal(t, ruleNote, notes["rules"].(map[string]any)["lan_10_1_1"])
	require.Equal(t, providerNote, notes["rule_providers"].(map[string]any)["ClaudeRules"])
	require.Equal(t, extraNote, notes["extra_proxies"].(map[string]any)["ts"])

	// 注释仅保存在管理端，不进入签名订阅包，也不渲染到配置文件中。
	res, statusBody := h.do(http.MethodGet, "/api/sub-bundle", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, statusBody)
	pubKey, err := subscription.ParsePublicKey(statusBody["public_key"].(string))
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPost, h.base+"/api/sub-bundle/publish", nil)
	require.NoError(t, err)
	req.Header.Set(api.CSRFHeader, h.csrf)
	bundleRes, err := h.client.Do(req)
	require.NoError(t, err)
	defer bundleRes.Body.Close()
	require.Equal(t, http.StatusOK, bundleRes.StatusCode)
	bundleBytes, err := io.ReadAll(bundleRes.Body)
	require.NoError(t, err)

	snap, err := subscription.Open(bundleBytes, func(string) (ed25519.PublicKey, error) { return pubKey, nil })
	require.NoError(t, err)
	require.Nil(t, snap.Templates.Policy)

	view, err := subscription.Merge(snap, nil)
	require.NoError(t, err)
	reqURL, _ := url.Parse("https://sub.example.com")
	served := view.Serve(snap.Users[0].Token, sub.FormatPremium, reqURL, time.Now())
	require.Equal(t, http.StatusOK, served.Status)
	for _, secret := range []string{groupNote, ruleNote, providerNote, extraNote} {
		require.NotContains(t, string(served.Body), secret)
	}
}
