package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/app"
)

func TestResolveRemoteHostUpstreamAPI(t *testing.T) {
	h := accountHarness(t)
	h.mustDo(http.MethodPost, "/api/users", map[string]any{
		"name": "alice", "enabled": true, "uuid": "11111111-1111-4111-8111-111111111111", "ss_password": "", "remark": "", "display_template": "", "tag": "",
		"sub_token": "", "quota_bytes": 0, "reset_mode": "none", "reset_day": 0, "expire_at": "", "note": "", "profiles": []any{},
	}, http.StatusCreated)
	h.mustDo(http.MethodPost, "/api/remote-hosts", map[string]any{
		"name": "hk", "enabled": true, "ssh_host": "198.51.100.10", "ssh_port": 22, "ssh_user": "root",
		"host_key_algorithm": "ssh-ed25519", "host_key_fingerprint": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"protocol": "vless", "server": "198.51.100.10", "port": 443, "api_port": 18080,
		"flow": "xtls-rprx-vision", "reality_dest": "www.microsoft.com:443", "reality_server_names": []string{"www.microsoft.com"},
		"reality_short_ids": []string{"0123abcd"}, "reality_fingerprint": "chrome", "direct_sub": false,
		"users": []map[string]any{{"user": "alice", "profile": "", "remark": "", "display_template": "", "tag": ""}},
		"clients": []map[string]any{
			{"email": "guest", "uuid": "22222222-2222-4222-8222-222222222222", "enabled": true},
		},
	}, http.StatusOK)

	// 托管用户可解析出完整 VLESS Reality 配置且响应头禁止缓存。
	resp, body := h.do(http.MethodPost, "/api/remote-hosts/resolve-upstream", map[string]any{
		"remote_host": "hk",
		"user":        "alice",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	cfg := body["config"].(map[string]any)
	require.Equal(t, "vless", cfg["type"])
	require.Equal(t, "198.51.100.10", cfg["server"])
	require.EqualValues(t, 443, cfg["port"])
	require.Equal(t, "11111111-1111-4111-8111-111111111111", cfg["uuid"])
	realityOpts := cfg["reality-opts"].(map[string]any)
	require.NotEmpty(t, realityOpts["public-key"])
	require.Equal(t, "0123abcd", realityOpts["short-id"])

	// 独立客户端也可解析出对应 UUID。
	resp, body = h.do(http.MethodPost, "/api/remote-hosts/resolve-upstream", map[string]any{
		"remote_host":   "hk",
		"remote_client": "guest",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	cfg = body["config"].(map[string]any)
	require.Equal(t, "22222222-2222-4222-8222-222222222222", cfg["uuid"])

	// 不存在的远端主机返回 422。
	resp, _ = h.do(http.MethodPost, "/api/remote-hosts/resolve-upstream", map[string]any{
		"remote_host": "missing",
		"user":        "alice",
	})
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)

	// 只读运维账号无权导出包含明文 UUID 的外部节点配置。
	createAccount(t, h, "viewer", app.RoleViewer)
	viewer := accountClient(t, h, "viewer")
	activateAccount(t, viewer)
	resp, _ = viewer.do(http.MethodPost, "/api/remote-hosts/resolve-upstream", map[string]any{
		"remote_host": "hk",
		"user":        "alice",
	})
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}
