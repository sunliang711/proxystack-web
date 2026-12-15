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

func TestSubTemplatesUnifiedCommentsRenderInBundle(t *testing.T) {
	h := newAdminHarness(t)

	h.mustDo(http.MethodPost, "/api/users", configdoc.User{
		Name: "bob", Enabled: true, ResetMode: "none", DailyLimitAction: "pause", Profiles: []configdoc.Profile{},
	}, http.StatusCreated)

	res, body := h.do(http.MethodPut, "/api/manual-nodes", []configdoc.ManualNode{
		{
			User: "bob", Mode: configdoc.NodeStandard, Protocol: "socks5",
			Server: "proxy.example.com", Port: 1080, Remark: "JP-Node",
			Region: "JP", AuthType: "noauth", WSHeaders: map[string]string{},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, body)

	const (
		groupComment    = "GROUP_COMMENT_PROXYLIST"
		regionComment   = "REGION_COMMENT_AUTO"
		ruleComment     = "RULE_COMMENT_LAN"
		providerComment = "PROVIDER_COMMENT_CLAUDE"
		extraComment    = "EXTRA_COMMENT_TS"
	)

	res, saved := h.do(http.MethodPut, "/api/sub-templates", map[string]any{
		"clash": "", "premium": "", "surge": "",
		"policy": map[string]any{
			"premium": map[string]any{
				"region_groups":         map[string]any{"comment": regionComment},
				"enabled_extra_proxies": []string{"ts"},
				"extra_proxy_overrides": []map[string]any{
					{"id": "ts", "name": "ts", "type": "tailscale", "comment": extraComment},
				},
				"group_overrides": []map[string]any{
					{"name": "ProxyList", "type": "select", "proxies": []string{"AutoGroup", "DIRECT"}, "comment": groupComment},
				},
				"rule_provider_overrides": []map[string]any{
					{"name": "ClaudeRules", "comment": providerComment},
				},
				"enabled_rules":  []string{"lan_10_1_1"},
				"enabled_groups": []string{"LAN10_1_1"},
				"rule_overrides": []map[string]any{{"id": "lan_10_1_1", "comment": ruleComment}},
			},
			"surge": map[string]any{
				"group_overrides": []map[string]any{
					{"name": "ProxyList", "type": "select", "proxies": []string{"AutoGroup", "DIRECT"}, "comment": groupComment},
				},
			},
		},
	})
	require.Equal(t, http.StatusOK, res.StatusCode, saved)

	res, fetched := h.do(http.MethodGet, "/api/sub-templates", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, fetched)
	current := fetched["current"].(map[string]any)
	require.NotContains(t, current, "notes")

	// 注释随 FormatPolicy 进入签名订阅包，并在订阅渲染输出中生效。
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
	require.NotNil(t, snap.Templates.Policy)

	view, err := subscription.Merge(snap, nil)
	require.NoError(t, err)
	reqURL, _ := url.Parse("https://sub.example.com")

	servedPremium := view.Serve(snap.Users[0].Token, sub.FormatPremium, reqURL, time.Now())
	require.Equal(t, http.StatusOK, servedPremium.Status)
	for _, want := range []string{groupComment, regionComment, ruleComment, providerComment, extraComment} {
		require.Contains(t, string(servedPremium.Body), "# "+want)
	}
	require.NotContains(t, string(servedPremium.Body), "comment:")

	servedSurge := view.Serve(snap.Users[0].Token, sub.FormatSurge, reqURL, time.Now())
	require.Equal(t, http.StatusOK, servedSurge.Status)
	require.Contains(t, string(servedSurge.Body), "# > "+groupComment)
}
