package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/app"
	"proxystack-web/internal/configdoc"
	"proxystack-web/internal/domain"
	"proxystack-web/internal/remotehost"
	"proxystack-web/internal/runtime"
	"proxystack-web/internal/xrayapi"
)

func TestRemoteHostLifecycleClientsTrafficAndIntegrations(t *testing.T) {
	h := newTrafficHarness(t)
	ctx := context.Background()
	actor := app.Actor{Name: "admin", IP: "127.0.0.1"}

	fake := &remotehost.Fake{
		InspectResult: &remotehost.InspectResult{
			OS:             "linux",
			Arch:           "x86_64",
			Sudo:           true,
			PublicIPv4:     "203.0.113.20",
			XrayInstalled:  true,
			XrayVersion:    "Xray 25.6.8",
			NginxInstalled: true,
			NginxActive:    true,
			LegacyTrafficTimers: []string{
				"xray-traffic-hourly.timer",
				"xray-traffic-daily.timer",
			},
			Instances: []remotehost.DiscoveredInstance{
				{
					Name:              "vmess-websocket",
					ConfigPath:        "/usr/local/etc/xray/vmess-websocket.json",
					Active:            true,
					Enabled:           true,
					Protocol:          remotehost.ProtocolVmess,
					Listen:            "127.0.0.1",
					Port:              443,
					APIPort:           18080,
					HasHandlerService: false,
					HasStatsService:   true,
					StatsEnabled:      true,
					PolicyEnabled:     true,
					TLSMode:           remotehost.TLSModeNginx,
					Domain:            "bwgusa.rustez.cc",
					WSPath:            "/vmess-websocket",
					LocalPort:         10086,
					Clients: []remotehost.ClientEntry{
						{UUID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Email: "default@example.com"},
						{UUID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Email: "kefu"},
					},
					PreservedInbounds: []json.RawMessage{
						json.RawMessage(`{"listen":"0.0.0.0","port":10080,"protocol":"socks","settings":{"auth":"noauth"}}`),
					},
				},
			},
		},
	}
	h.svc.RemoteHost = fake

	// 1. 共用一把面板 SSH 密钥。
	id1, err := h.svc.GeneratePanelSSHIdentity(ctx, actor)
	require.NoError(t, err)
	require.True(t, id1.Configured)
	id2, err := h.svc.SSHPublishIdentity(ctx)
	require.NoError(t, err)
	require.Equal(t, id1.PublicKey, id2.PublicKey)

	// 2. 创建 VLESS-Reality 远端主机时自动生成 Reality 密钥对和 ShortID。
	vlessView, err := h.svc.CreateRemoteHost(ctx, actor, configdoc.RemoteHost{
		Name:               "tokyo-vless",
		Enabled:            true,
		SSHHost:            "198.51.100.10",
		SSHPort:            22,
		SSHUser:            "root",
		HostKeyAlgorithm:   "ssh-ed25519",
		HostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		Protocol:           remotehost.ProtocolVless,
		Port:               443,
		APIPort:            18080,
		DirectSub:          true,
		Users:              []configdoc.UserRef{{User: "alice"}},
	})
	require.NoError(t, err)
	require.NotEmpty(t, vlessView.RealityPublicKey)
	require.Len(t, vlessView.RealityShortIDs, 1)
	require.Equal(t, configdoc.MaskedValue, vlessView.RealityPrivateKey)

	// 验证 VLESS-Reality 直连订阅已进入 alice 的 Clash 预览。
	preview, err := h.svc.PreviewSubscription(ctx, h.alice(t).ID, "clash", nil)
	require.NoError(t, err)
	require.Contains(t, preview, "type: vless")
	require.Contains(t, preview, vlessView.RealityPublicKey)

	// 3. 创建 VMess 主机并探测、导入存量配置。
	yangView, err := h.svc.CreateRemoteHost(ctx, actor, configdoc.RemoteHost{
		Name:               "yang",
		Enabled:            true,
		SSHHost:            "203.0.113.20",
		SSHPort:            22,
		SSHUser:            "root",
		HostKeyAlgorithm:   "ssh-ed25519",
		HostKeyFingerprint: "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
		Protocol:           remotehost.ProtocolVmess,
		Domain:             "temp.example.com",
		Server:             "temp.example.com",
		Port:               443,
		APIPort:            18080,
	})
	require.NoError(t, err)

	inspectRes, err := h.svc.InspectRemoteHost(ctx, actor, yangView.ID)
	require.NoError(t, err)
	require.Len(t, inspectRes.Instances, 1)
	require.Len(t, inspectRes.LegacyTrafficTimers, 2)

	adopted, err := h.svc.AdoptRemoteHostInstance(ctx, actor, yangView.ID, "vmess-websocket")
	require.NoError(t, err)
	require.Equal(t, "bwgusa.rustez.cc", adopted.Domain)
	require.Equal(t, "/vmess-websocket", adopted.WSPath)
	require.Len(t, adopted.Clients, 2)
	require.Len(t, adopted.PreservedInbounds, 1)
	require.True(t, adopted.Pending)

	// 绑定系统用户 alice 后下发应用。
	adopted.Users = []configdoc.UserRef{{User: "alice"}}
	adopted.DirectSub = true
	_, err = h.svc.UpdateRemoteHost(ctx, actor, yangView.ID, adopted.RemoteHost)
	require.NoError(t, err)

	taskID, err := h.svc.ApplyRemoteHost(ctx, actor, yangView.ID)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		task, err := h.svc.GetTask(ctx, taskID)
		return err == nil && task.Status == app.TaskSucceeded
	}, 5*time.Second, 20*time.Millisecond)

	appliedView, err := h.svc.GetRemoteHost(ctx, yangView.ID)
	require.NoError(t, err)
	require.False(t, appliedView.Pending)

	// 验证 VMess-WS-TLS 直连订阅已进入 alice 的 Clash 与 Surge 预览，且包含 tls 与 servername/sni。
	vmessClashPreview, err := h.svc.PreviewSubscription(ctx, h.alice(t).ID, "clash", nil)
	require.NoError(t, err)
	require.Contains(t, vmessClashPreview, "name: yang vmess\n    type: vmess\n    server: bwgusa.rustez.cc\n    port: 443\n")
	require.Contains(t, vmessClashPreview, "    tls: true\n    servername: bwgusa.rustez.cc\n")
	vmessSurgePreview, err := h.svc.PreviewSubscription(ctx, h.alice(t).ID, "surge", nil)
	require.NoError(t, err)
	require.Contains(t, vmessSurgePreview, "yang vmess = vmess, bwgusa.rustez.cc, 443, username="+h.alice(t).UUID+", network=ws, vmess-aead=true, tls=true, sni=bwgusa.rustez.cc, ws=true, ws-path=/vmess-websocket, ws-headers=Host:bwgusa.rustez.cc")

	// 4. 添加/删除独立客户端会立即触发 HandlerService 热更新，并可导出配置片段。
	withGuest, err := h.svc.AddRemoteHostClient(ctx, actor, yangView.ID, configdoc.RemoteHostClient{
		Email:   "guest1",
		Enabled: true,
		Note:    "测试独立客户端",
	})
	require.NoError(t, err)
	require.Len(t, withGuest.Clients, 3)
	require.Contains(t, fake.Calls, "add-client:203.0.113.20:guest1")

	guestID := withGuest.Clients[2].ID
	cfg, err := h.svc.GetRemoteHostClientConfig(ctx, actor, yangView.ID, guestID)
	require.NoError(t, err)
	require.Contains(t, cfg.ClashYAML, "bwgusa.rustez.cc")
	require.Contains(t, cfg.ShareURI, "vmess://")

	// 5. 本地 Stack 上游可直接引用远端主机（选用独立客户端 kefu）并正确渲染 Mihomo 配置。
	doc, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	usa1Idx := doc.StackByName("usa1")
	require.GreaterOrEqual(t, usa1Idx, 0)
	enabled := true
	doc.Stacks[usa1Idx].Mihomo.Upstreams = append(doc.Stacks[usa1Idx].Mihomo.Upstreams, configdoc.Upstream{
		Enabled:      &enabled,
		Name:         "yang-kefu",
		Type:         "remote-host",
		RemoteHost:   "yang",
		RemoteClient: "kefu",
	})
	_, err = h.svc.UpdateStack(ctx, actor, doc.Stacks[usa1Idx].ID, doc.Stacks[usa1Idx])
	require.NoError(t, err)
	updatedDoc, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	rendered, err := runtime.Render(updatedDoc, nil)
	require.NoError(t, err)
	require.Contains(t, string(rendered.Files["usa1"].Mihomo), "name: yang-kefu")
	require.Contains(t, string(rendered.Files["usa1"].Mihomo), "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")

	// 6. 远端主机流量采集：系统用户归入用户统计与额度，独立/野生客户端单独统计展示。
	aliceID := h.alice(t).ID
	aliceEmail := domain.UserStatsEmail("alice", aliceID, 0)
	fake.AddStats("203.0.113.20",
		xrayapi.Stat{Name: "inbound>>>vmess-websocket>>>traffic>>>uplink", Value: 500},
		xrayapi.Stat{Name: "inbound>>>vmess-websocket>>>traffic>>>downlink", Value: 1500},
		xrayapi.Stat{Name: "user>>>" + aliceEmail + ">>>traffic>>>uplink", Value: 200},
		xrayapi.Stat{Name: "user>>>" + aliceEmail + ">>>traffic>>>downlink", Value: 800},
		xrayapi.Stat{Name: "user>>>kefu>>>traffic>>>uplink", Value: 300},
		xrayapi.Stat{Name: "user>>>kefu>>>traffic>>>downlink", Value: 700},
	)
	h.svc.TrafficTick(ctx)

	overview, err := h.svc.TrafficOverviewData(ctx)
	require.NoError(t, err)
	require.Zero(t, overview.Today.Total.Total())
	require.Zero(t, overview.Today.Users.Total())
	require.Zero(t, overview.Month.Total.Total())
	require.Zero(t, overview.Month.Users.Total())
	require.Empty(t, overview.TopToday)
	var yangOverview *app.OverviewRemoteHost
	for i := range overview.RemoteHosts {
		if overview.RemoteHosts[i].Name == "yang" {
			yangOverview = &overview.RemoteHosts[i]
			break
		}
	}
	require.NotNil(t, yangOverview)
	require.EqualValues(t, 2000, yangOverview.Today.Total.Total())
	require.EqualValues(t, 1000, yangOverview.Today.Users.Total())
	require.EqualValues(t, 1000, yangOverview.Today.Clients.Total())
	require.Len(t, yangOverview.Today.ByClient, 1)
	require.Equal(t, "kefu", yangOverview.Today.ByClient[0].Email)
	require.EqualValues(t, 1000, yangOverview.Today.ByClient[0].Total())

	stats, err := h.svc.TrafficStats(ctx, app.TrafficStatsQuery{
		View:  app.StatsViewRemoteHost,
		Level: "day",
		From:  h.now.Add(-24 * time.Hour),
		To:    h.now.Add(24 * time.Hour),
	})
	require.NoError(t, err)
	var yangRow *app.TrafficStatsRow
	for i := range stats.Rows {
		if stats.Rows[i].Name == "yang" {
			yangRow = &stats.Rows[i]
			break
		}
	}
	require.NotNil(t, yangRow)
	require.Equal(t, app.StatsRowRemoteHost, yangRow.Kind)
	require.EqualValues(t, 2000, yangRow.Total())
	var sawAlice, sawKefu bool
	for _, child := range yangRow.Children {
		if child.Kind == app.StatsRowUser && child.ID == aliceID {
			sawAlice = true
			require.EqualValues(t, 1000, child.Total())
		}
		if child.Kind == app.StatsRowClient && child.Name == "kefu" {
			sawKefu = true
			require.EqualValues(t, 1000, child.Total())
		}
	}
	require.True(t, sawAlice)
	require.True(t, sawKefu)

	// 7. 停用用户会热移除远端主机上的对应客户端。
	aliceUser := updatedDoc.Users[updatedDoc.UserByName("alice")]
	aliceUser.Enabled = false
	_, err = h.svc.UpdateUser(ctx, actor, aliceUser.ID, aliceUser)
	require.NoError(t, err)
	require.Contains(t, fake.RemovedEmails, aliceEmail)

	// 8. 探测结果返回时剥离 RealityPrivateKey，但接管仍可完整导入，且探测失败返回错误而非 200。
	priv, pub, err := domain.GenerateRealityKeyPair()
	require.NoError(t, err)
	fake.InspectResult = &remotehost.InspectResult{
		OS:   "linux",
		Arch: "amd64",
		Sudo: true,
		Instances: []remotehost.DiscoveredInstance{
			{
				Name:               "vless-reality",
				Protocol:           remotehost.ProtocolVless,
				Port:               443,
				ListenMode:         remotehost.ListenModeDual,
				Flow:               remotehost.DefaultVlessFlow,
				RealityDest:        "www.microsoft.com:443",
				RealityServerNames: []string{"www.microsoft.com"},
				RealityPrivateKey:  priv,
				RealityPublicKey:   pub,
				RealityShortIDs:    []string{"abcd1234"},
			},
		},
	}
	vlessInspect, err := h.svc.InspectRemoteHost(ctx, actor, vlessView.ID)
	require.NoError(t, err)
	require.Empty(t, vlessInspect.Instances[0].RealityPrivateKey)

	fake.InspectErr = context.DeadlineExceeded
	_, err = h.svc.InspectRemoteHost(ctx, actor, vlessView.ID)
	require.Error(t, err)
	fake.InspectErr = nil

	// 9. 一键解析远端主机上游为外部节点配置：同时支持独立客户端（vmess）和托管用户（vless），并校验互斥参数。
	vmessRaw, err := h.svc.ResolveRemoteHostUpstreamConfig(ctx, actor, configdoc.Upstream{
		RemoteHost:   "yang",
		RemoteClient: "kefu",
	})
	require.NoError(t, err)
	vmessType, _ := vmessRaw.Get("type")
	vmessUUID, _ := vmessRaw.Get("uuid")
	require.Equal(t, "vmess", vmessType)
	require.Equal(t, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", vmessUUID)

	vlessRaw, err := h.svc.ResolveRemoteHostUpstreamConfig(ctx, actor, configdoc.Upstream{
		RemoteHost: "tokyo-vless",
		User:       "alice",
	})
	require.NoError(t, err)
	vlessType, _ := vlessRaw.Get("type")
	vlessUUID, _ := vlessRaw.Get("uuid")
	require.Equal(t, "vless", vlessType)
	require.Equal(t, aliceUser.UUID, vlessUUID)

	_, err = h.svc.ResolveRemoteHostUpstreamConfig(ctx, actor, configdoc.Upstream{
		RemoteHost:   "yang",
		RemoteClient: "kefu",
		User:         "alice",
	})
	require.Error(t, err)
}
