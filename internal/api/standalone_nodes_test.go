package api_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/app"
	"proxystack-web/internal/configdoc"
)

func TestStandaloneNodesAndPromoteAPI(t *testing.T) {
	h := accountHarness(t)
	h.mustDo(http.MethodPost, "/api/users", map[string]any{
		"name": "alice", "enabled": true, "uuid": "11111111-1111-4111-8111-111111111111", "ss_password": "", "remark": "", "display_template": "", "tag": "",
		"sub_token": "", "quota_bytes": 0, "reset_mode": "none", "reset_day": 0, "expire_at": "", "note": "", "profiles": []any{},
	}, http.StatusCreated)
	createdStack := h.mustDo(http.MethodPost, "/api/stacks", map[string]any{"template": "pair", "name": "edge1", "labels": []string{}, "members": []string{}}, http.StatusCreated)
	stackID := int64(createdStack["id"].(float64))

	// 创建全局独立节点，列表返回脱敏凭据。
	node := h.mustDo(http.MethodPost, "/api/standalone-nodes", map[string]any{
		"name": "hk-vmess",
		"config": map[string]any{
			"type": "vmess", "server": "hk.example.com", "port": 443,
			"uuid": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "network": "ws", "tls": true,
		},
	}, http.StatusCreated)
	nodeID := int64(node["id"].(float64))
	require.Equal(t, configdoc.MaskedValue, node["config"].(map[string]any)["uuid"])

	// 管理员可查看明文凭据。
	resp, _ := h.client.Get(h.server.URL + "/api/standalone-nodes/secrets")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	rawSecrets, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	require.Contains(t, string(rawSecrets), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")

	// Stack 引用该独立节点后不允许直接删除，改名会自动同步引用。
	stack := h.mustDo(http.MethodGet, fmt.Sprintf("/api/stacks/%d", stackID), nil, http.StatusOK)
	stack["mihomo"].(map[string]any)["upstreams"] = []map[string]any{{
		"enabled": true, "name": "up-1", "type": "node", "node": "hk-vmess", "stack": "", "inbound": "",
	}}
	h.mustDo(http.MethodPut, fmt.Sprintf("/api/stacks/%d", stackID), stack, http.StatusOK)

	resp, _ = h.do(http.MethodDelete, fmt.Sprintf("/api/standalone-nodes/%d", nodeID), nil)
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)

	nodeBody := map[string]any{
		"name":   "hk-vmess-2",
		"config": node["config"],
	}
	h.mustDo(http.MethodPut, fmt.Sprintf("/api/standalone-nodes/%d", nodeID), nodeBody, http.StatusOK)
	doc, err := h.svc.LoadConfig(context.Background())
	require.NoError(t, err)
	require.Equal(t, "hk-vmess-2", doc.Stacks[0].Mihomo.Upstreams[0].Node)
	require.Equal(t, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", func() string { v, _ := doc.StandaloneNodes[0].Config.Get("uuid"); return v }())

	// 远端主机上游一键转为全局独立节点。
	h.mustDo(http.MethodPost, "/api/remote-hosts", map[string]any{
		"name": "jp", "enabled": true, "ssh_host": "198.51.100.20", "ssh_port": 22, "ssh_user": "root",
		"host_key_algorithm": "ssh-ed25519", "host_key_fingerprint": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"protocol": "vless", "server": "198.51.100.20", "port": 443, "api_port": 18080,
		"flow": "xtls-rprx-vision", "reality_dest": "www.microsoft.com:443", "reality_server_names": []string{"www.microsoft.com"},
		"reality_short_ids": []string{"0123abcd"}, "reality_fingerprint": "chrome", "direct_sub": false,
		"users": []map[string]any{{"user": "alice", "profile": "", "remark": "", "display_template": "", "tag": ""}},
		"clients": []any{},
	}, http.StatusOK)
	promoted := h.mustDo(http.MethodPost, "/api/remote-hosts/promote-upstream", map[string]any{
		"name_hint": "jp-node", "remote_host": "jp", "user": "alice",
	}, http.StatusOK)
	require.Equal(t, "jp-node", promoted["name"])
	require.Equal(t, "vless", promoted["config"].(map[string]any)["type"])

	// viewer 可以列表看脱敏结果，但无权查看明文凭据或增删改。
	createAccount(t, h, "viewer", app.RoleViewer)
	viewer := accountClient(t, h, "viewer")
	activateAccount(t, viewer)
	resp, _ = viewer.do(http.MethodGet, "/api/standalone-nodes", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp, _ = viewer.do(http.MethodGet, "/api/standalone-nodes/secrets", nil)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}
