package configdoc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/configdoc"
	"proxystack-web/internal/domain"
)

func TestRemoteHostAndVlessValidationAndSecretsOmitted(t *testing.T) {
	priv, pub, err := domain.GenerateRealityKeyPair()
	require.NoError(t, err)

	base := loadExampleDoc(t)
	base.Stacks[0].Xray.Inbounds = append(base.Stacks[0].Xray.Inbounds, configdoc.Inbound{
		Name: "vless-in", Protocol: "vless", Listen: "0.0.0.0", Port: 9443, Sub: true, UDP: true,
		Flow: "xtls-rprx-vision", Security: "reality", RealityDest: "www.microsoft.com:443",
		RealityServerNames: []string{"www.microsoft.com"}, RealityPrivateKey: priv, RealityPublicKey: pub,
		RealityShortIDs: []string{"1234abcd"},
		Users:           []configdoc.UserRef{{User: base.Users[0].Name}},
	})
	base.RemoteHosts = []configdoc.RemoteHost{{
		ID: 7, Name: "hk-remote", Enabled: true,
		SSHHost: "203.0.113.10", SSHPort: 22, SSHUser: "root",
		HostKeyAlgorithm: "ssh-ed25519", HostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		Protocol: "vless", Server: "203.0.113.10", Port: 443, APIPort: 18080, LogLevel: "warning",
		ListenMode: "dual", Flow: "xtls-rprx-vision", RealityDest: "www.microsoft.com:443",
		RealityServerNames: []string{"www.microsoft.com"}, RealityPrivateKey: priv, RealityPublicKey: pub,
		RealityShortIDs: []string{"1234abcd"},
		Clients:         []configdoc.RemoteHostClient{{ID: 3, Email: "kefu", UUID: "22222222-2222-4222-8222-222222222222", Enabled: true}},
	}}
	require.Empty(t, configdoc.Validate(base))

	// SecretsOmitted 必须清空本地 VLESS 入站与远端主机的 RealityPrivateKey。
	exported, err := configdoc.Subset(base, configdoc.ExportScope{Scope: configdoc.ScopeAll}, time.Unix(1700000000, 0))
	require.NoError(t, err)
	require.Len(t, exported.RemoteHosts, 1)
	require.Zero(t, exported.RemoteHosts[0].ID)
	require.Zero(t, exported.RemoteHosts[0].Clients[0].ID)
	require.NoError(t, configdoc.ApplySecrets(exported, configdoc.SecretsOmitted, ""))
	lastInbound := exported.Stacks[0].Xray.Inbounds[len(exported.Stacks[0].Xray.Inbounds)-1]
	require.Empty(t, lastInbound.RealityPrivateKey)
	require.Empty(t, exported.RemoteHosts[0].RealityPrivateKey)

	// Diff 应覆盖 remote_host 变更。
	changed := base.Clone()
	changed.RemoteHosts[0].Port = 8443
	entries := configdoc.Diff(base, changed)
	require.NotEmpty(t, entries)
	require.Equal(t, "remote_host", entries[0].Kind)

	// 校验：RemoteHost.Name 与 Stack.Name 重名应报错。
	dupName := base.Clone()
	dupName.RemoteHosts[0].Name = base.Stacks[0].Name
	issues := configdoc.Validate(dupName)
	require.Contains(t, issues.Error(), "conflicts with stack")

	// 校验：VMess WSPath 注入字符与非法 ACMEEmail 应拦截。
	badNginx := base.Clone()
	badNginx.RemoteHosts[0].Protocol = "vmess"
	badNginx.RemoteHosts[0].TLSMode = "nginx"
	badNginx.RemoteHosts[0].Domain = "node.example.com"
	badNginx.RemoteHosts[0].LocalPort = 10086
	badNginx.RemoteHosts[0].WSPath = "/ws { return 200 ok; } #"
	badNginx.RemoteHosts[0].ACMEEmail = "bad email;id"
	issues = configdoc.Validate(badNginx)
	require.Contains(t, issues.Error(), "ws_path")
	require.Contains(t, issues.Error(), "acme_email")

	// 校验：ManualNode vless 不允许 network=ws 或空 public key。
	badManual := base.Clone()
	badManual.ManualNodes = []configdoc.ManualNode{{
		User: base.Users[0].Name, Mode: configdoc.NodeStandard, Protocol: "vless",
		Server: "198.51.100.1", Port: 443, Remark: "bad-vless",
		UUID: "33333333-3333-4333-8333-333333333333", Network: "ws",
	}}
	issues = configdoc.Validate(badManual)
	require.Contains(t, issues.Error(), "only supports tcp network")
	require.Contains(t, issues.Error(), "reality_public_key")
}
