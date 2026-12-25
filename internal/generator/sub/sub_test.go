package sub_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"proxystack-web/internal/domain"
	subgen "proxystack-web/internal/generator/sub"
	"proxystack-web/internal/testutil"
)

const fixedGeneratedAt = "2026-06-05T12:00:00+08:00"

// TestInputYAMLMatchesGolden 验证 input 传输契约输出稳定。
func TestInputYAMLMatchesGolden(t *testing.T) {
	input := loadManualInput(t)

	output := subgen.InputToYAML(input)

	require.Equal(t, readSubGolden(t, "input.yaml"), output)
}

// TestLoadInputFileKeepsExistingServer 验证旧 input 文件继续保留节点 server。
func TestLoadInputFileKeepsExistingServer(t *testing.T) {
	input := loadManualInput(t)

	require.Empty(t, input.ExternalHost)
	require.Equal(t, "proxy.example.com", input.Nodes[0].Server)
}

// TestLoadInputContentAppliesExternalHostDefault 验证文件级 external_host 可补齐缺失或空 server。
func TestLoadInputContentAppliesExternalHostDefault(t *testing.T) {
	tests := []struct {
		name string
		node string
	}{
		{
			name: "missing server",
			node: `  - id: manual:relay
    user: alice
    protocol: socks5
    port: 24001
    tag: socks5:24001:relay
    remark: Manual Relay
`,
		},
		{
			name: "empty server",
			node: `  - id: manual:relay
    user: alice
    protocol: socks5
    server: ""
    port: 24001
    tag: socks5:24001:relay
    remark: Manual Relay
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input, err := subgen.LoadInputContent("manual.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: manual
generated_at: "2026-06-05T12:00:00+08:00"
external_host: default.example.com
nodes:
`+tt.node))

			require.NoError(t, err)
			require.Equal(t, "default.example.com", input.Nodes[0].Server)
		})
	}
}

// TestLoadInputContentKeepsNodeServer 验证局部 server 优先于文件级 external_host。
func TestLoadInputContentKeepsNodeServer(t *testing.T) {
	input, err := subgen.LoadInputContent("manual.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: manual
generated_at: "2026-06-05T12:00:00+08:00"
external_host: default.example.com
nodes:
  - id: manual:relay
    user: alice
    protocol: socks5
    server: proxy.example.com
    port: 24001
    tag: socks5:24001:relay
    remark: Manual Relay
`))

	require.NoError(t, err)
	require.Equal(t, "proxy.example.com", input.Nodes[0].Server)
}

// TestRenderStackInputKeepsExplicitUDPFalse 验证 agent 导出的显式 udp false 会传递到 Clash 订阅。
func TestRenderStackInputKeepsExplicitUDPFalse(t *testing.T) {
	baseDir := t.TempDir()
	stacksDir := filepath.Join(baseDir, "stacks")
	require.NoError(t, os.MkdirAll(stacksDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(baseDir, "config.yaml"), []byte(`version: 1
external_host: proxy.example.com
paths:
  stacks: stacks
port_ranges:
  xray_inbound: 4300-4399
  clash_socks: 7001-7101
  clash_http: 7201-7301
  xray_api_range: 10001-10999
  clash_controller: 19000-19999
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(stacksDir, "edge.yaml"), []byte(`name: edge
enabled: true
role: edge
xray:
  enabled: true
  api:
    enabled: false
  stats:
    enabled: false
  policy:
    enabled: false
  outbound:
    type: direct
  inbounds:
    - name: vmess
      protocol: vmess
      listen: 0.0.0.0
      port: 24001
      udp: false
      network: raw
      sub: true
      users:
        - user: alice
          uuid: 11111111-1111-4111-8111-111111111111
          remark: edge vmess
clash:
  enabled: true
  controller:
    listen: 127.0.0.1:19091
    secret: demo-secret
  listeners:
    socks:
      - name: local
        listen: 127.0.0.1
        port: 17091
  upstreams: []
  groups:
    - name: AllProxy
      type: select
      proxies: [DIRECT]
  rules:
    profile: default
`), 0o644))
	globalConfig, err := testutil.LoadConfig(filepath.Join(baseDir, "config.yaml"))
	require.NoError(t, err)
	stackSet, err := testutil.LoadStacks(globalConfig, filepath.Join(baseDir, "config.yaml"), false)
	require.NoError(t, err)

	input, err := subgen.RenderSingleStackInputAt(stackSet, "edge", fixedGeneratedAt)
	require.NoError(t, err)
	require.NotNil(t, input.Nodes[0].UDP)
	require.False(t, *input.Nodes[0].UDP)
	require.Contains(t, subgen.InputToYAML(input), "    udp: false\n")
	index, err := subgen.BuildIndex(input.Nodes, []string{input.Source}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)
	clashOutput, err := subgen.RenderClashSubscription(index, "alice", "", "")
	require.NoError(t, err)
	require.Contains(t, clashOutput, "    network: raw\n    udp: false\n")
}

// TestRenderStackInputUsesNewRemarkStrategy 验证订阅节点名优先使用显式 remark，未配置时退回 stack + protocol。
func TestRenderStackInputUsesNewRemarkStrategy(t *testing.T) {
	baseDir := t.TempDir()
	stacksDir := filepath.Join(baseDir, "stacks")
	require.NoError(t, os.MkdirAll(stacksDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(baseDir, "config.yaml"), []byte(`version: 1
external_host: proxy.example.com
paths:
  stacks: stacks
port_ranges:
  xray_inbound: 4300-4399
  clash_socks: 7001-7101
  clash_http: 7201-7301
  xray_api_range: 10001-10999
  clash_controller: 19000-19999
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(stacksDir, "edge.yaml"), []byte(`name: edge
enabled: true
role: edge
xray:
  enabled: true
  api:
    enabled: false
  stats:
    enabled: false
  policy:
    enabled: false
  outbound:
    type: direct
  inbounds:
    - name: relay
      protocol: socks5
      listen: 127.0.0.1
      port: 24001
      auth:
        type: password
        username: demo-user
        password: demo-pass
      user: alice
      remark: Friendly Relay
      sub: true
    - name: web
      protocol: http
      listen: 127.0.0.1
      port: 24003
      auth:
        type: password
        username: demo-user
        password: demo-pass
      user: alice
      remark: Web Relay
      display_template: '{{ .stack | toUpper }} {{ .protocol | toLower }} {{ .port }} {{ .user }} {{ .remark | replace " " "-" }}'
      sub: true
    - name: vmess
      protocol: vmess
      listen: 127.0.0.1
      port: 24002
      network: raw
      display_template: '{{ .stack }} {{ .protocol }} {{ .user }} {{ .remark | trim }}'
      sub: true
      users:
        - user: alice
          uuid: 11111111-1111-4111-8111-111111111111
        - user: bob
          uuid: 22222222-2222-4222-8222-222222222222
          remark: Bob Relay
          display_template: '{{ .user | toUpper }} {{ .remark | toLower }}'
clash:
  enabled: true
  controller:
    listen: 127.0.0.1:19091
    secret: demo-secret
  listeners:
    socks:
      - name: local
        listen: 127.0.0.1
        port: 17091
  upstreams: []
  groups:
    - name: AllProxy
      type: select
      proxies: [DIRECT]
  rules:
    profile: default
`), 0o644))
	globalConfig, err := testutil.LoadConfig(filepath.Join(baseDir, "config.yaml"))
	require.NoError(t, err)
	stackSet, err := testutil.LoadStacks(globalConfig, filepath.Join(baseDir, "config.yaml"), false)
	require.NoError(t, err)

	input, err := subgen.RenderSingleStackInputAt(stackSet, "edge", fixedGeneratedAt)
	require.NoError(t, err)
	require.Len(t, input.Nodes, 4)
	require.Equal(t, "Friendly Relay", input.Nodes[0].Remark)
	require.Equal(t, "EDGE http 24003 alice Web-Relay", input.Nodes[1].Remark)
	require.Equal(t, "edge vmess alice vmess", input.Nodes[2].Remark)
	require.Equal(t, "BOB bob relay", input.Nodes[3].Remark)
}

// TestRenderStackInputRejectsBadDisplayTemplate 验证 display_template 中未知变量会直接生成失败。
func TestRenderStackInputRejectsBadDisplayTemplate(t *testing.T) {
	stackSet := domain.StackSet{
		Config: domain.GlobalConfig{ExternalHost: "proxy.example.com"},
		Stacks: []domain.Stack{
			{
				Name:    "edge",
				Enabled: true,
				Xray: domain.XrayConfig{
					Enabled: true,
					Inbounds: []domain.Inbound{
						{
							Name:            "relay",
							Protocol:        "socks5",
							Listen:          "127.0.0.1",
							Port:            24001,
							Auth:            &domain.InboundAuth{Type: "password", Username: "demo-user", Password: "demo-pass"},
							User:            "alice",
							DisplayTemplate: "{{ .missing }}",
							Sub:             true,
						},
					},
				},
			},
		},
	}

	_, err := subgen.RenderSingleStackInputAt(stackSet, "edge", fixedGeneratedAt)

	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid display_template")
}

// TestRenderStackInputUsesGenericUserRefs 验证 socks/http 展开后的用户引用会生成用户级订阅节点。
func TestRenderStackInputUsesGenericUserRefs(t *testing.T) {
	stackSet := domain.StackSet{
		Config: domain.GlobalConfig{ExternalHost: "proxy.example.com"},
		Stacks: []domain.Stack{
			{
				Name:    "edge",
				Enabled: true,
				Xray: domain.XrayConfig{
					Enabled: true,
					Inbounds: []domain.Inbound{
						{
							Name:     "relay",
							Protocol: "socks5",
							Listen:   "127.0.0.1",
							Port:     24001,
							Auth:     &domain.InboundAuth{Type: "password", Username: "demo-user", Password: "demo-pass"},
							Sub:      true,
							Users: []domain.InboundUser{
								{
									User:            "alice",
									Profile:         "mobile",
									Remark:          "Pocket",
									DisplayTemplate: "{{ .inbound }} {{ .profile }} {{ .user }} {{ .remark }}",
								},
							},
						},
					},
				},
			},
		},
	}

	input, err := subgen.RenderSingleStackInputAt(stackSet, "edge", fixedGeneratedAt)

	require.NoError(t, err)
	require.Len(t, input.Nodes, 1)
	require.Equal(t, "relay mobile alice Pocket", input.Nodes[0].Remark)
	require.Equal(t, "alice", input.Nodes[0].User)
	require.Equal(t, "demo-user", input.Nodes[0].Auth.Username)
}

// TestRenderStackInputRejectsDuplicateProxyName 验证订阅 input 生成阶段会拒绝同一 user 下重复节点名。
func TestRenderStackInputRejectsDuplicateProxyName(t *testing.T) {
	stackSet := domain.StackSet{
		Config: domain.GlobalConfig{ExternalHost: "proxy.example.com"},
		Stacks: []domain.Stack{
			{
				Name:    "edge",
				Enabled: true,
				Xray: domain.XrayConfig{
					Enabled: true,
					Inbounds: []domain.Inbound{
						{
							Name:     "relay-a",
							Protocol: "socks5",
							Listen:   "127.0.0.1",
							Port:     24001,
							Auth:     &domain.InboundAuth{Type: "password", Username: "demo-user", Password: "demo-pass"},
							User:     "alice",
							Remark:   "Same Name",
							Sub:      true,
						},
						{
							Name:     "relay-b",
							Protocol: "http",
							Listen:   "127.0.0.1",
							Port:     24002,
							Auth:     &domain.InboundAuth{Type: "password", Username: "demo-user", Password: "demo-pass"},
							User:     "alice",
							Remark:   "Same Name",
							Sub:      true,
						},
					},
				},
			},
		},
	}

	_, err := subgen.RenderStackInputAt(stackSet, "local", fixedGeneratedAt)

	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate proxy name for user")
}

// TestRenderStackInputKeepsVmessTransportOptions 验证 agent 导出的 websocket/grpc 参数会传递到 Clash 订阅。
func TestRenderStackInputKeepsVmessTransportOptions(t *testing.T) {
	baseDir := t.TempDir()
	stacksDir := filepath.Join(baseDir, "stacks")
	require.NoError(t, os.MkdirAll(stacksDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(baseDir, "config.yaml"), []byte(`version: 1
external_host: proxy.example.com
paths:
  stacks: stacks
port_ranges:
  xray_inbound: 4300-4399
  clash_socks: 7001-7101
  clash_http: 7201-7301
  xray_api_range: 10001-10999
  clash_controller: 19000-19999
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(stacksDir, "edge.yaml"), []byte(`name: edge
enabled: true
role: edge
xray:
  enabled: true
  api:
    enabled: false
  stats:
    enabled: false
  policy:
    enabled: false
  outbound:
    type: direct
  inbounds:
    - name: vmess-ws
      protocol: vmess
      listen: 0.0.0.0
      port: 24001
      network: ws
      ws_opts:
        path: /vmess
        headers:
          Host: edge.example.com
      sub: true
      users:
        - user: alice
          uuid: 11111111-1111-4111-8111-111111111111
          remark: edge vmess ws
    - name: vmess-grpc
      protocol: vmess
      listen: 0.0.0.0
      port: 24002
      network: grpc
      grpc_opts:
        grpc_service_name: vmess
      sub: true
      users:
        - user: alice
          uuid: 22222222-2222-4222-8222-222222222222
          remark: edge vmess grpc
clash:
  enabled: true
  controller:
    listen: 127.0.0.1:19091
    secret: demo-secret
  listeners:
    socks:
      - name: local
        listen: 127.0.0.1
        port: 17091
  upstreams: []
  groups:
    - name: AllProxy
      type: select
      proxies: [DIRECT]
  rules:
    profile: default
`), 0o644))
	globalConfig, err := testutil.LoadConfig(filepath.Join(baseDir, "config.yaml"))
	require.NoError(t, err)
	stackSet, err := testutil.LoadStacks(globalConfig, filepath.Join(baseDir, "config.yaml"), false)
	require.NoError(t, err)

	input, err := subgen.RenderSingleStackInputAt(stackSet, "edge", fixedGeneratedAt)
	require.NoError(t, err)
	inputYAML := subgen.InputToYAML(input)
	require.Contains(t, inputYAML, "ws_opts:\n      path: /vmess\n")
	require.Contains(t, inputYAML, "grpc_opts:\n      grpc_service_name: vmess\n")
	index, err := subgen.BuildIndex(input.Nodes, []string{input.Source}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)
	clashOutput, err := subgen.RenderClashSubscription(index, "alice", "", "")
	require.NoError(t, err)
	require.Contains(t, clashOutput, "ws-opts:\n      path: /vmess\n")
	require.Contains(t, clashOutput, "grpc-opts:\n      grpc-service-name: vmess\n")
}

// TestLoadInputContentRejectsMissingServerWithoutExternalHost 验证无局部 server 且无文件级 external_host 时失败。
func TestLoadInputContentRejectsMissingServerWithoutExternalHost(t *testing.T) {
	_, err := subgen.LoadInputContent("manual.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: manual
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: manual:relay
    user: alice
    protocol: socks5
    port: 24001
    tag: socks5:24001:relay
    remark: Manual Relay
`))

	require.Error(t, err)
	require.Contains(t, err.Error(), "node.server is required")
}

// TestLoadInputContentRejectsUDPForHTTPNode 验证 pssub input 会拒绝不支持 UDP 的协议。
func TestLoadInputContentRejectsUDPForHTTPNode(t *testing.T) {
	_, err := subgen.LoadInputContent("manual.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: manual
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: manual:web
    user: alice
    protocol: http
    server: proxy.example.com
    port: 24001
    tag: http:24001:web
    remark: Web Relay
    udp: false
    auth:
      type: password
      username: demo-user
      password: demo-pass
`))

	require.Error(t, err)
	require.Contains(t, err.Error(), "udp is not supported for http node")
}

// TestLoadInputContentRejectsUnknownNodeFieldWithoutDirect 验证默认节点仍严格拒绝未知字段。
func TestLoadInputContentRejectsUnknownNodeFieldWithoutDirect(t *testing.T) {
	_, err := subgen.LoadInputContent("manual.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: manual
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: manual:vmess
    user: alice
    protocol: vmess
    server: proxy.example.com
    port: 443
    tag: vmess:443
    remark: Manual Vmess
    uuid: 11111111-1111-4111-8111-111111111111
    network: ws
    unknown_extra: true
`))

	require.Error(t, err)
	require.Contains(t, err.Error(), "field unknown_extra not found")
}

// TestLoadInputContentRejectsUnknownAuthFieldWithoutDirect 验证默认节点仍严格拒绝 auth 内未知字段。
func TestLoadInputContentRejectsUnknownAuthFieldWithoutDirect(t *testing.T) {
	_, err := subgen.LoadInputContent("manual.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: manual
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: manual:socks5
    user: alice
    protocol: socks5
    server: proxy.example.com
    port: 24001
    tag: socks5:24001:relay
    remark: Manual Relay
    auth:
      type: password
      username: demo-user
      password: demo-pass
      extra: demo
`))

	require.Error(t, err)
	require.Contains(t, err.Error(), "field extra not found in type sub.Auth")
}

// TestLoadJSONInputContentRejectsUnknownAuthFieldWithoutDirect 验证 JSON 默认节点仍严格拒绝 auth 内未知字段。
func TestLoadJSONInputContentRejectsUnknownAuthFieldWithoutDirect(t *testing.T) {
	_, err := subgen.LoadInputContent("manual.json", []byte(`{
  "input_schema": "proxystack.subscription-input",
  "input_version": 1,
  "source": "manual",
  "generated_at": "2026-06-05T12:00:00+08:00",
  "nodes": [
    {
      "id": "manual:socks5",
      "user": "alice",
      "protocol": "socks5",
      "server": "proxy.example.com",
      "port": 24001,
      "tag": "socks5:24001:relay",
      "remark": "Manual Relay",
      "auth": {
        "type": "password",
        "username": "demo-user",
        "password": "demo-pass",
        "extra": "demo"
      }
    }
  ]
}`))

	require.Error(t, err)
	require.Contains(t, err.Error(), `json: unknown field "extra"`)
}

// TestDirectNodeRendersCustomClashFields 验证 direct 节点保留并输出 Clash 自定义字段。
func TestDirectNodeRendersCustomClashFields(t *testing.T) {
	input := loadDirectVmessInput(t)
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.yaml", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	clashOutput, err := subgen.RenderClashSubscription(index, "alice", "", "")
	require.NoError(t, err)
	require.Contains(t, clashOutput, "name: Remote Vmess\n    type: vmess\n    server: remote.example.com\n    port: 443\n")
	require.Contains(t, clashOutput, "tls: true\n")
	require.Contains(t, clashOutput, "skip-cert-verify: true\n")
	require.Contains(t, clashOutput, "servername: remote.example.com\n")
	require.Contains(t, clashOutput, "ws-opts:\n      path: /vmess\n      headers:\n        Host: remote.example.com\n")
	require.Contains(t, clashOutput, "alterId: 0\n")
	require.Contains(t, clashOutput, "cipher: auto\n")
}

// TestDirectNodeRendersSurgeVmessExtensions 验证 direct vmess 节点会映射常见 TLS/WS Surge 参数。
func TestDirectNodeRendersSurgeVmessExtensions(t *testing.T) {
	input := loadDirectVmessInput(t)
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.yaml", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	surgeOutput, err := subgen.RenderSurgeSubscription(index, "alice", "", "", "", 86400, true)
	require.NoError(t, err)
	require.Contains(t, surgeOutput, "Remote Vmess = vmess, remote.example.com, 443, username=11111111-1111-4111-8111-111111111111, network=ws, vmess-aead=true, tls=true, skip-cert-verify=true, sni=remote.example.com, ws=true, ws-path=/vmess, ws-headers=Host:remote.example.com|X-Test:demo")
}

// TestDirectNodeRendersSurgeWebSocketAlias 验证 direct vmess 兼容 websocket 网络别名。
func TestDirectNodeRendersSurgeWebSocketAlias(t *testing.T) {
	input := loadDirectVmessInputWithNetwork(t, "websocket")
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.yaml", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	surgeOutput, err := subgen.RenderSurgeSubscription(index, "alice", "", "", "", 86400, true)
	require.NoError(t, err)
	require.Contains(t, surgeOutput, "network=ws, vmess-aead=true")
	require.Contains(t, surgeOutput, "ws=true")
}

// TestDirectNodeSkipsUnsupportedSurgeNodes 验证 Surge 会跳过不支持或不确认的 direct 节点并记录 warning。
func TestDirectNodeSkipsUnsupportedSurgeNodes(t *testing.T) {
	var logOutput bytes.Buffer
	originalLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logOutput, nil)))
	defer slog.SetDefault(originalLogger)
	input, err := subgen.LoadInputContent("direct.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: direct
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: remote:raw-vmess
    user: alice
    direct: true
    type: vmess
    server: raw.example.com
    port: 443
    remark: Raw Vmess
    uuid: 11111111-1111-4111-8111-111111111111
    network: raw
  - id: remote:vless
    user: alice
    direct: true
    type: vless
    server: vless.example.com
    port: 443
    remark: Remote Vless
    uuid: 22222222-2222-4222-8222-222222222222
  - id: remote:grpc-vmess
    user: alice
    direct: true
    type: vmess
    server: grpc.example.com
    port: 443
    remark: Grpc Vmess
    uuid: 33333333-3333-4333-8333-333333333333
    network: grpc
`))
	require.NoError(t, err)
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.yaml", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	clashOutput, err := subgen.RenderClashSubscription(index, "alice", "", "")
	require.NoError(t, err)
	require.Contains(t, clashOutput, "name: Remote Vless\n    type: vless\n")
	require.Contains(t, clashOutput, "name: Grpc Vmess\n    type: vmess\n")
	require.Empty(t, logOutput.String())

	surgeOutput, err := subgen.RenderSurgeSubscription(index, "alice", "", "", "", 86400, true)
	require.NoError(t, err)
	require.Contains(t, surgeOutput, "Raw Vmess = vmess, raw.example.com, 443, username=11111111-1111-4111-8111-111111111111, network=raw, vmess-aead=true")
	require.NotContains(t, surgeOutput, "Remote Vless")
	require.NotContains(t, surgeOutput, "Grpc Vmess")
	logs := logOutput.String()
	require.Contains(t, logs, "skipping unsupported surge subscription node")
	require.Contains(t, logs, "unsupported surge protocol: vless")
	require.Contains(t, logs, "unsupported vmess network: grpc")
	require.NotContains(t, logs, "vless.example.com")
	require.NotContains(t, logs, "grpc.example.com")
	require.NotContains(t, logs, "22222222-2222-4222-8222-222222222222")
	require.NotContains(t, logs, "33333333-3333-4333-8333-333333333333")
	require.NotContains(t, logs, "password")
}

// TestDirectNodeInputYAMLKeepsCustomFields 验证规范化输出不会丢失 direct 自定义字段。
func TestDirectNodeInputYAMLKeepsCustomFields(t *testing.T) {
	input := loadDirectVmessInput(t)

	output := subgen.InputToYAML(input)

	require.Contains(t, output, "direct: true\n")
	require.Contains(t, output, "protocol: vmess\n")
	require.Contains(t, output, "tls: true\n")
	require.Contains(t, output, "ws-opts:\n      path: /vmess\n")
}

// TestDirectNodeIndexJSONKeepsCustomFields 验证 index JSON 不会丢失 direct 自定义字段。
func TestDirectNodeIndexJSONKeepsCustomFields(t *testing.T) {
	input := loadDirectVmessInput(t)
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.yaml", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	output, err := subgen.IndexToJSON(index)

	require.NoError(t, err)
	require.Contains(t, output, `"direct": true`)
	require.Contains(t, output, `"tls": true`)
	require.Contains(t, output, `"skip-cert-verify": true`)
	require.Contains(t, output, `"servername": "remote.example.com"`)
	require.Contains(t, output, `"ws-opts": {`)
	require.Contains(t, output, `"Host": "remote.example.com"`)
}

// TestDirectJSONInputKeepsCustomFields 验证 JSON input 中的 direct 节点也会保留自定义字段。
func TestDirectJSONInputKeepsCustomFields(t *testing.T) {
	input, err := subgen.LoadInputContent("direct.json", []byte(`{
  "input_schema": "proxystack.subscription-input",
  "input_version": 1,
  "source": "direct-json",
  "generated_at": "2026-06-05T12:00:00+08:00",
  "nodes": [
    {
      "id": "remote:json-vmess",
      "user": "alice",
      "direct": true,
      "type": "vmess",
      "name": "JSON Remote",
      "server": "json.example.com",
      "port": 443,
      "uuid": "22222222-2222-4222-8222-222222222222",
      "network": "websocket",
      "tls": true,
      "ws-opts": {"path": "/json"}
    }
  ]
}`))
	require.NoError(t, err)
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.json", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	clashOutput, err := subgen.RenderClashSubscription(index, "alice", "", "")

	require.NoError(t, err)
	require.Contains(t, clashOutput, "name: JSON Remote\n    type: vmess\n    network: websocket\n    port: 443\n    server: json.example.com\n    tls: true\n")
	require.Contains(t, clashOutput, "uuid: 22222222-2222-4222-8222-222222222222\n")
	require.Contains(t, clashOutput, "ws-opts:\n      path: /json\n")
}

// TestDirectYAMLBoolVariants 验证 direct 开关和布尔自定义字段支持 YAML 布尔大小写。
func TestDirectYAMLBoolVariants(t *testing.T) {
	input, err := subgen.LoadInputContent("direct.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: direct
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: remote:vmess
    user: alice
    direct: True
    type: vmess
    server: remote.example.com
    port: 443
    remark: Remote Vmess
    uuid: 11111111-1111-4111-8111-111111111111
    network: ws
    tls: True
`))
	require.NoError(t, err)
	index, err := subgen.MergeInputs([]subgen.InputFile{{Name: "direct.yaml", Input: input}}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	surgeOutput, err := subgen.RenderSurgeSubscription(index, "alice", "", "", "", 86400, true)

	require.NoError(t, err)
	require.Contains(t, surgeOutput, "tls=true")
}

// TestInputYAMLIncludesExternalHost 验证 input YAML 会输出文件级 external_host 且字段顺序稳定。
func TestInputYAMLIncludesExternalHost(t *testing.T) {
	input := loadManualInput(t)
	input.ExternalHost = "default.example.com"

	output := subgen.InputToYAML(input)

	require.Contains(t, output, "generated_at: '"+fixedGeneratedAt+"'\nexternal_host: default.example.com\nnodes:\n")
}

// TestIndexJSONMatchesGolden 验证合并后的 index JSON 稳定且包含 access。
func TestIndexJSONMatchesGolden(t *testing.T) {
	index := buildManualIndex(t)

	output, err := subgen.IndexToJSON(index)

	require.NoError(t, err)
	require.Equal(t, readSubGolden(t, "index.json"), output)
}

// TestRenderSubscriptionsMatchGolden 验证默认三类订阅模板与 Python golden 对齐。
func TestRenderSubscriptionsMatchGolden(t *testing.T) {
	index := buildManualIndex(t)

	clashOutput, err := subgen.RenderClashSubscription(index, "alice", "", "")
	require.NoError(t, err)
	require.Equal(t, readSubGolden(t, "clash.yaml"), clashOutput)

	premiumOutput, err := subgen.RenderPremiumClashSubscription(index, "alice", "", "")
	require.NoError(t, err)
	require.Equal(t, readSubGolden(t, "premium-clash.yaml"), premiumOutput)

	surgeOutput, err := subgen.RenderSurgeSubscription(index, "alice", "", "", "", 86400, true)
	require.NoError(t, err)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.NoError(t, os.WriteFile(testutil.RepoPath(t, "tests", "golden", "sub", "surge.txt"), []byte(surgeOutput), 0o644))
	}
	require.Equal(t, readSubGolden(t, "surge.txt"), surgeOutput)
}

// TestMergeInputsRejectsDuplicateNodeID 验证重复 node id 会 fail fast。
func TestMergeInputsRejectsDuplicateNodeID(t *testing.T) {
	input := loadManualInput(t)

	_, err := subgen.MergeInputs([]subgen.InputFile{
		{Name: "a.yaml", Input: input},
		{Name: "b.yaml", Input: input},
	}, subgen.Access{Type: "none"}, fixedGeneratedAt)

	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate node id")
}

// TestMergeInputsRejectsDuplicateProxyNameForSameUser 验证同用户重复代理名会失败。
func TestMergeInputsRejectsDuplicateProxyNameForSameUser(t *testing.T) {
	input := loadManualInput(t)
	other := cloneInput(input)
	other.Source = "other"
	other.Nodes[0].ID = "other:relay"

	_, err := subgen.MergeInputs([]subgen.InputFile{
		{Name: "a.yaml", Input: input},
		{Name: "b.yaml", Input: other},
	}, subgen.Access{Type: "none"}, fixedGeneratedAt)

	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate proxy name for user")
}

// TestMergeInputsAllowsSameProxyNameForDifferentUsers 验证不同用户可使用相同代理名。
func TestMergeInputsAllowsSameProxyNameForDifferentUsers(t *testing.T) {
	input := loadManualInput(t)
	other := cloneInput(input)
	other.Source = "other"
	other.Nodes[0].ID = "other:relay"
	other.Nodes[0].User = "bob"

	_, err := subgen.MergeInputs([]subgen.InputFile{
		{Name: "a.yaml", Input: input},
		{Name: "b.yaml", Input: other},
	}, subgen.Access{Type: "none"}, fixedGeneratedAt)

	require.NoError(t, err)
}

// TestTemplateOverrideAndStrictUndefined 验证模板覆盖顺序和未定义变量失败。
func TestTemplateOverrideAndStrictUndefined(t *testing.T) {
	index := buildManualIndex(t)
	templateDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(templateDir, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(templateDir, "sub", subgen.ClashTemplateName), []byte("{{ user }}:{{ proxy_names | tojson }}\n"), 0o644))

	output, err := subgen.RenderClashSubscription(index, "alice", templateDir, "")
	require.NoError(t, err)
	require.Equal(t, "alice:[\"Manual Relay\"]\n", output)

	require.NoError(t, os.WriteFile(filepath.Join(templateDir, "sub", subgen.ClashTemplateName), []byte("{{ missing_value }}\n"), 0o644))
	_, err = subgen.RenderClashSubscription(index, "alice", templateDir, "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "undefined variable")

	require.NoError(t, os.WriteFile(filepath.Join(templateDir, "sub", subgen.ClashTemplateName), []byte("{% if not managed_config_url %}ok{% endif %}\n"), 0o644))
	output, err = subgen.RenderClashSubscription(index, "alice", templateDir, "")
	require.NoError(t, err)
	require.Equal(t, "ok\n", output)

	require.NoError(t, os.WriteFile(filepath.Join(templateDir, "sub", subgen.ClashTemplateName), []byte("{% for proxy_name in proxy_names %}{% endfor %}{{ proxy_name }}\n"), 0o644))
	_, err = subgen.RenderClashSubscription(index, "alice", templateDir, "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "undefined variable: proxy_name")
}

func loadManualInput(t *testing.T) subgen.Input {
	t.Helper()
	input, err := subgen.LoadInputFile(testutil.RepoPath(t, "tests", "fixtures", "sub", "manual.yaml"))
	require.NoError(t, err)
	return input
}

func loadDirectVmessInput(t *testing.T) subgen.Input {
	t.Helper()
	return loadDirectVmessInputWithNetwork(t, "ws")
}

func loadDirectVmessInputWithNetwork(t *testing.T, network string) subgen.Input {
	t.Helper()
	input, err := subgen.LoadInputContent("direct.yaml", []byte(`input_schema: proxystack.subscription-input
input_version: 1
source: direct
generated_at: "2026-06-05T12:00:00+08:00"
nodes:
  - id: remote:vmess
    user: alice
    direct: true
    type: vmess
    server: remote.example.com
    port: 443
    remark: Remote Vmess
    uuid: 11111111-1111-4111-8111-111111111111
    network: `+network+`
    tls: true
    skip-cert-verify: true
    servername: remote.example.com
    ws-opts:
      path: /vmess
      headers:
        Host: remote.example.com
        X-Test: demo
`))
	require.NoError(t, err)
	return input
}

func buildManualIndex(t *testing.T) subgen.Index {
	t.Helper()
	index, err := subgen.MergeInputs([]subgen.InputFile{
		{Name: "manual.yaml", Input: loadManualInput(t)},
	}, subgen.Access{Type: "token", Token: "demo-token"}, fixedGeneratedAt)
	require.NoError(t, err)
	return index
}

func readSubGolden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(testutil.RepoPath(t, "tests", "golden", "sub", name))
	require.NoError(t, err)
	return string(data)
}

func cloneInput(input subgen.Input) subgen.Input {
	cloned := input
	cloned.Nodes = append([]subgen.Node(nil), input.Nodes...)
	return cloned
}

// TestVlessRealitySubscriptionRendering 验证 vless reality 标准节点可生成 Clash 订阅并在 Surge 中安全跳过。
func TestVlessRealitySubscriptionRendering(t *testing.T) {
	priv, pub, err := domain.GenerateRealityKeyPair()
	require.NoError(t, err)
	stackSet := domain.StackSet{
		Config: domain.GlobalConfig{
			ExternalHost: "reality.example.com",
			Users: []domain.UserProfile{
				{User: "alice", Profile: "default", UUID: "11111111-1111-4111-8111-111111111111"},
			},
			PortRanges: domain.PortRanges{
				XrayInbound:    domain.PortRange{Start: 20000, End: 20010},
				ClashSocks:     domain.PortRange{Start: 20011, End: 20020},
				ClashHTTP:      domain.PortRange{Start: 20021, End: 20030},
				XrayAPIRange:   domain.PortRange{Start: 20031, End: 20040},
				ClashControler: domain.PortRange{Start: 20041, End: 20050},
			},
			Defaults: domain.DefaultDefaultsConfig(),
		},
		Stacks: []domain.Stack{
			{
				Name:    "edge",
				Enabled: true,
				Xray: domain.XrayConfig{
					Enabled: true,
					Inbounds: []domain.Inbound{
						{
							Name:     "vless",
							Protocol: "vless",
							Listen:   "0.0.0.0",
							Port:     443,
							Sub:      true,
							Network:  "tcp",
							Flow:     "xtls-rprx-vision",
							Security: "reality",
							Reality: &domain.RealityConfig{
								Dest:        "www.microsoft.com:443",
								ServerNames: []string{"www.microsoft.com"},
								PrivateKey:  priv,
								PublicKey:   pub,
								ShortIDs:    []string{"3be1be2c"},
								Fingerprint: "chrome",
							},
							UserRefs: []domain.InboundUserRef{{User: "alice"}},
						},
					},
				},
			},
		},
	}

	input, err := subgen.RenderStackInputAt(stackSet, "local", fixedGeneratedAt)
	require.NoError(t, err)
	require.Len(t, input.Nodes, 1)
	require.Equal(t, "vless", input.Nodes[0].Protocol)
	require.NotNil(t, input.Nodes[0].RealityOpts)
	require.Equal(t, pub, input.Nodes[0].RealityOpts.PublicKey)

	index, err := subgen.BuildIndex(input.Nodes, []string{"local"}, subgen.Access{Type: "token", Token: "t"}, fixedGeneratedAt)
	require.NoError(t, err)

	clashOut, err := subgen.Render(subgen.FormatClash, index, "alice", "", subgen.SurgeManaged{})
	require.NoError(t, err)
	require.Contains(t, clashOut, "type: vless")
	require.Contains(t, clashOut, "flow: xtls-rprx-vision")
	require.Contains(t, clashOut, "public-key: "+pub)
	require.Contains(t, clashOut, "short-id: 3be1be2c")
	require.Contains(t, clashOut, "client-fingerprint: chrome")

	surgeOut, err := subgen.Render(subgen.FormatSurge, index, "alice", "", subgen.SurgeManaged{})
	require.NoError(t, err)
	require.NotContains(t, surgeOut, "reality.example.com")
}

// TestStandardVmessTLSSubscriptionRendering 验证非 direct 的 VMess TLS 节点（如远端主机直连订阅）会正确输出 tls 与 servername/sni。
func TestStandardVmessTLSSubscriptionRendering(t *testing.T) {
	tls := true
	udp := true
	node := subgen.Node{
		ID:         "remote:yang:alice",
		User:       "alice",
		Protocol:   "vmess",
		Server:     "bwgusa.rustez.cc",
		Port:       443,
		Tag:        "remote:yang:alice",
		Remark:     "yang vmess",
		UUID:       "11111111-1111-4111-8111-111111111111",
		Network:    "ws",
		TLS:        &tls,
		ServerName: "bwgusa.rustez.cc",
		UDP:        &udp,
		WSOpts: &domain.WebSocketOptions{
			Path:    "/vmess-websocket",
			Headers: map[string]string{"Host": "bwgusa.rustez.cc"},
		},
	}
	index, err := subgen.BuildIndex([]subgen.Node{node}, []string{"local"}, subgen.Access{Type: "none"}, fixedGeneratedAt)
	require.NoError(t, err)

	clashOut, err := subgen.Render(subgen.FormatClash, index, "alice", "", subgen.SurgeManaged{})
	require.NoError(t, err)
	require.Contains(t, clashOut, "name: yang vmess\n    type: vmess\n    server: bwgusa.rustez.cc\n    port: 443\n")
	require.Contains(t, clashOut, "    tls: true\n    servername: bwgusa.rustez.cc\n")
	require.Contains(t, clashOut, "    ws-opts:\n      path: /vmess-websocket\n")

	surgeOut, err := subgen.Render(subgen.FormatSurge, index, "alice", "", subgen.SurgeManaged{})
	require.NoError(t, err)
	require.Contains(t, surgeOut, "yang vmess = vmess, bwgusa.rustez.cc, 443, username=11111111-1111-4111-8111-111111111111, network=ws, vmess-aead=true, tls=true, sni=bwgusa.rustez.cc, ws=true, ws-path=/vmess-websocket, ws-headers=Host:bwgusa.rustez.cc")
}
