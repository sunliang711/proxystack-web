package remotehost

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/domain"
	"proxystack-web/internal/sshutil"
)

func TestRenderXrayJSONIncludesHandlerServiceAndInboundTag(t *testing.T) {
	priv, pub, err := domain.GenerateRealityKeyPair()
	require.NoError(t, err)

	vlessBytes, err := RenderXrayJSON(NodeSpec{
		Protocol:           ProtocolVless,
		Server:             "1.2.3.4",
		Port:               443,
		APIPort:            18080,
		RealityDest:        "www.microsoft.com:443",
		RealityServerNames: []string{"www.microsoft.com"},
		RealityPrivateKey:  priv,
		RealityPublicKey:   pub,
		RealityShortIDs:    []string{"3be1be2c"},
		Clients: []ClientEntry{
			{UUID: "11111111-1111-4111-8111-111111111111", Email: "alice.u1"},
		},
	})
	require.NoError(t, err)
	var vlessDoc map[string]any
	require.NoError(t, json.Unmarshal(vlessBytes, &vlessDoc))
	apiObj := vlessDoc["api"].(map[string]any)
	require.Equal(t, []any{"HandlerService", "StatsService"}, apiObj["services"])
	inbounds := vlessDoc["inbounds"].([]any)
	ib0 := inbounds[0].(map[string]any)
	require.Equal(t, "vless-reality", ib0["tag"])
	require.Equal(t, "vless", ib0["protocol"])

	vmessBytes, err := RenderXrayJSON(NodeSpec{
		Protocol:          ProtocolVmess,
		TLSMode:           TLSModeNginx,
		Domain:            "bwgusa.rustez.cc",
		WSPath:            "/vmess-websocket",
		LocalPort:         10086,
		APIPort:           18080,
		Clients:           []ClientEntry{{UUID: "22222222-2222-4222-8222-222222222222", Email: "kefu"}},
		PreservedInbounds: []json.RawMessage{json.RawMessage(`{"listen":"0.0.0.0","port":10080,"protocol":"socks","settings":{"auth":"noauth"}}`)},
	})
	require.NoError(t, err)
	var vmessDoc map[string]any
	require.NoError(t, json.Unmarshal(vmessBytes, &vmessDoc))
	vmessInbounds := vmessDoc["inbounds"].([]any)
	require.Len(t, vmessInbounds, 2)
	vm0 := vmessInbounds[0].(map[string]any)
	require.Equal(t, "vmess-websocket", vm0["tag"])
	require.Equal(t, float64(10086), vm0["port"])
	vm1 := vmessInbounds[1].(map[string]any)
	require.Equal(t, "socks", vm1["protocol"])
}

func TestParseRemoteXrayConfigDiscoversYangShape(t *testing.T) {
	raw := []byte(`{
  "api": { "tag": "api", "listen": "127.0.0.1:18080", "services": ["StatsService"] },
  "stats": {},
  "policy": {},
  "inbounds": [
    { "listen": "0.0.0.0", "port": 10080, "protocol": "socks", "settings": { "auth": "noauth" } },
    {
      "listen": "127.0.0.1",
      "port": 10086,
      "protocol": "vmess",
      "settings": { "clients": [{ "email": "default@example.com", "id": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "alterId": 0 }, { "email": "kefu", "id": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "alterId": 0 }] },
      "streamSettings": { "network": "ws", "wsSettings": { "path": "/vmess-websocket", "headers": { "Host": "bwgusa.rustez.cc" } } }
    }
  ]
}`)
	inst, err := ParseRemoteXrayConfig("vmess-websocket", "/usr/local/etc/xray/vmess-websocket.json", raw, true, true, true)
	require.NoError(t, err)
	require.NotNil(t, inst)
	require.Equal(t, ProtocolVmess, inst.Protocol)
	require.Equal(t, TLSModeNginx, inst.TLSMode)
	require.Equal(t, "bwgusa.rustez.cc", inst.Domain)
	require.Equal(t, 10086, inst.LocalPort)
	require.Equal(t, 443, inst.Port)
	require.Equal(t, 18080, inst.APIPort)
	require.False(t, inst.HasHandlerService)
	require.True(t, inst.HasStatsService)
	require.Equal(t, "", inst.InboundTag)
	require.Len(t, inst.Clients, 2)
	require.Len(t, inst.PreservedInbounds, 1)
}

func TestVlessListenModesAndNginxConfValidation(t *testing.T) {
	priv, pub, err := domain.GenerateRealityKeyPair()
	require.NoError(t, err)

	render := func(mode string) map[string]any {
		raw, rErr := RenderXrayJSON(NodeSpec{
			Protocol:           ProtocolVless,
			Server:             "vless.example.com",
			Port:               8443,
			ListenMode:         mode,
			RealityDest:        "www.microsoft.com:443",
			RealityServerNames: []string{"www.microsoft.com"},
			RealityPrivateKey:  priv,
			RealityPublicKey:   pub,
			RealityShortIDs:    []string{"3be1be2c"},
			Clients:            []ClientEntry{{UUID: "11111111-1111-4111-8111-111111111111", Email: "alice.u1"}},
		})
		require.NoError(t, rErr)
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		ib0 := doc["inbounds"].([]any)[0].(map[string]any)

		inst, pErr := ParseRemoteXrayConfig("vless-reality", "/usr/local/etc/xray/vless-reality.json", raw, true, true, false)
		require.NoError(t, pErr)
		require.Equal(t, mode, inst.ListenMode)
		return ib0
	}

	dual := render(ListenModeDual)
	require.Equal(t, "::", dual["listen"])
	_, hasSockopt := dual["streamSettings"].(map[string]any)["sockopt"]
	require.False(t, hasSockopt)

	v4 := render(ListenModeIPv4)
	require.Equal(t, "0.0.0.0", v4["listen"])

	v6 := render(ListenModeIPv6)
	require.Equal(t, "::", v6["listen"])
	sockopt := v6["streamSettings"].(map[string]any)["sockopt"].(map[string]any)
	require.Equal(t, true, sockopt["v6only"])

	conf, err := RenderNginxSiteConf("node.example.com", "/ws-safe", 8443, 10086)
	require.NoError(t, err)
	require.Contains(t, conf, "listen 8443 ssl http2;")
	require.Contains(t, conf, "location /ws-safe {")

	_, err = RenderNginxSiteConf("node.example.com", "/ws { return 200; } #", 443, 10086)
	require.Error(t, err)
}

func TestParseInspectOutputSingleProbe(t *testing.T) {
	priv, pub, err := domain.GenerateRealityKeyPair()
	require.NoError(t, err)
	rawCfg, err := RenderXrayJSON(NodeSpec{
		Protocol:           ProtocolVless,
		Server:             "203.0.113.5",
		Port:               443,
		ListenMode:         ListenModeDual,
		RealityDest:        "www.microsoft.com:443",
		RealityServerNames: []string{"www.microsoft.com"},
		RealityPrivateKey:  priv,
		RealityPublicKey:   pub,
		RealityShortIDs:    []string{"abcd1234"},
		Clients:            []ClientEntry{{UUID: "11111111-1111-4111-8111-111111111111", Email: "kefu"}},
	})
	require.NoError(t, err)

	output := "" +
		"OS=linux\n" +
		"ARCH=x86_64\n" +
		"__PSW_SUDO_OK__\n" +
		"PUBLIC_IPV4=203.0.113.5\n" +
		"XRAY_INSTALLED=1\n" +
		"XRAY_VERSION=Xray 26.3.27\n" +
		"NGINX_INSTALLED=1\n" +
		"NGINX_ACTIVE=1\n" +
		"TIMER=xray-traffic-hourly.timer\n" +
		"CONFIG=vless-reality|/usr/local/etc/xray/vless-reality.json|1|1|" + base64.StdEncoding.EncodeToString(rawCfg) + "\n"

	res := &InspectResult{Stages: []sshutil.Stage{}, LegacyTrafficTimers: []string{}, Instances: []DiscoveredInstance{}}
	require.NoError(t, parseInspectOutput(output, res, time.Now()))
	require.Equal(t, "linux", res.OS)
	require.Equal(t, "x86_64", res.Arch)
	require.True(t, res.Sudo)
	require.Equal(t, "203.0.113.5", res.PublicIPv4)
	require.True(t, res.XrayInstalled)
	require.Equal(t, "Xray 26.3.27", res.XrayVersion)
	require.True(t, res.NginxInstalled)
	require.True(t, res.NginxActive)
	require.Equal(t, []string{"xray-traffic-hourly.timer"}, res.LegacyTrafficTimers)
	require.Len(t, res.Instances, 1)
	require.Equal(t, ProtocolVless, res.Instances[0].Protocol)
	require.True(t, res.Instances[0].Active)

	noSudo := &InspectResult{Stages: []sshutil.Stage{}}
	err = parseInspectOutput("OS=linux\nARCH=x86_64\n__PSW_NO_SUDO__\n", noSudo, time.Now())
	require.ErrorContains(t, err, "passwordless sudo")
	require.False(t, noSudo.Sudo)
}

func TestBuildAndParseApplyScripts(t *testing.T) {
	preOut := "__PSW_SUDO_OK__\nDISABLED_TIMER=xray-traffic-hourly.timer\nSTOPPED_CONFLICT=xray@vless-reality\nHAS_XRAY=1\nHAS_CERT=1\nHAS_NGINX=1\n"
	state, err := parseApplyPreflightOutput(preOut)
	require.NoError(t, err)
	require.True(t, state.HasXray)
	require.True(t, state.HasCert)
	require.True(t, state.HasNginx)
	require.Equal(t, []string{"xray-traffic-hourly.timer"}, state.DisabledTimers)
	require.Equal(t, []string{"xray@vless-reality"}, state.StoppedConflicts)

	_, err = parseApplyPreflightOutput("__PSW_NO_SUDO__\n")
	require.ErrorContains(t, err, "passwordless sudo")

	script := buildApplyCommitScript(NodeSpec{
		Protocol:  ProtocolVmess,
		Domain:    "node.example.com",
		Port:      443,
		LocalPort: 10086,
		TLSMode:   TLSModeNginx,
	}, []byte(`{"inbounds":[]}`), "server { listen 443 ssl http2; }", "/usr/local/etc/xray/vmess-websocket.json")
	require.Contains(t, script, "nginx -t")
	require.Contains(t, script, "cmp -s \"$TMP_NGINX\"")
	require.Contains(t, script, "xray run -test -config")
	require.Contains(t, script, "cmp -s \"$TMP_XRAY\"")
	require.Contains(t, script, "systemctl is-enabled --quiet 'xray@vmess-websocket'")
	require.Contains(t, script, "systemctl is-active --quiet 'xray@vmess-websocket'")
	require.Contains(t, script, "RESTARTED_XRAY=0")
	require.Contains(t, script, "RESTARTED_NGINX=0")

	restartedNginx, restartedXray := parseApplyCommitOutput("RESTARTED_NGINX=0\nRESTARTED_XRAY=0\n")
	require.False(t, restartedNginx)
	require.False(t, restartedXray)

	restartedNginx, restartedXray = parseApplyCommitOutput("nginx: ok\nRESTARTED_NGINX=1\nRESTARTED_XRAY=1\n")
	require.True(t, restartedNginx)
	require.True(t, restartedXray)
}
