package subserver

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/generator/sub"
	"proxystack-web/internal/subscription"
	"proxystack-web/internal/version"
)

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func testBundleWithNode(t *testing.T, key ed25519.PrivateKey, source string, sequence int64, token string) []byte {
	t.Helper()
	data, err := subscription.Seal(&subscription.Snapshot{
		Source:      source,
		Sequence:    sequence,
		GeneratedAt: time.Unix(sequence, 0).UTC(),
		Settings:    subscription.Settings{DisabledResponse: subscription.DisabledNotFound},
		Users:       []subscription.User{{Name: "alice", Token: token, Enabled: true}},
		Nodes: []sub.Node{
			{
				ID: "s1:socks:alice", User: "alice", Protocol: "socks5",
				Server: "1.2.3.4", Port: 1080, Tag: "socks-alice", Remark: "HK-1",
				Auth: &sub.Auth{Type: "noauth"},
			},
		},
	}, key)
	require.NoError(t, err)
	return data
}

func TestSubserverStartupLogsVersion(t *testing.T) {
	logs := captureSlog(t)
	layout := Layout{Dir: t.TempDir()}
	require.NoError(t, os.MkdirAll(layout.DataDir(), 0o750))
	require.NoError(t, os.MkdirAll(layout.InboxDir(), 0o750))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())

	cfg := DefaultConfig()
	cfg.Listen = "127.0.0.1"
	cfg.Port = port
	require.NoError(t, SaveConfig(layout, cfg))

	srv, err := New(layout)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.NoError(t, srv.Run(ctx))

	out := logs.String()
	require.Contains(t, out, "subscription server started")
	require.Contains(t, out, "version="+version.Current().Version)
	require.Contains(t, out, "commit="+version.Current().Commit)
	require.Contains(t, out, "subscription data loaded")
	require.Contains(t, out, "reason=startup")
}

func TestSubserverPullAndImportLogsExcludeToken(t *testing.T) {
	logs := captureSlog(t)
	server, _, primaryKey, _ := testOnlineServer(t)
	handler := server.Handler()

	const userToken = "secret-alice-sub-token-xyz"
	bundle := testBundleWithNode(t, primaryKey, "main", 5, userToken)

	importRec := httptest.NewRecorder()
	handler.ServeHTTP(importRec, importRequest(http.MethodPost, "/api/v1/subscription-bundles/import", testPublishToken, "application/octet-stream", bundle))
	require.Equal(t, http.StatusCreated, importRec.Code)
	require.Contains(t, logs.String(), "subscription bundle imported")
	require.Contains(t, logs.String(), "sequence=5")
	require.Contains(t, logs.String(), "reason=publish")
	require.Contains(t, logs.String(), "sequences=main:5")

	// 1. 合法订阅拉取：经本机反代，取 X-Forwarded-For 最后一跳并记录用户与格式，不泄露 token。
	req := httptest.NewRequest(http.MethodGet, "/s/fake-label/"+userToken+"/surge", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.5")
	req.Header.Set("User-Agent", "Surge/5.0")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	out := logs.String()
	require.Contains(t, out, "subscription served")
	require.Contains(t, out, "user=alice")
	require.Contains(t, out, "format=surge")
	require.Contains(t, out, "remote=203.0.113.5")
	require.Contains(t, out, "ua=Surge/5.0")
	require.NotContains(t, out, userToken)

	// 2. 非法 token 拉取且非回环直连：忽略伪造的 X-Forwarded-For，记录拒绝原因且不泄露 token。
	const badToken = "bad-secret-token-999"
	badReq := httptest.NewRequest(http.MethodGet, "/s/"+badToken+"/clash", nil)
	badReq.RemoteAddr = "192.0.2.88:40000"
	badReq.Header.Set("X-Forwarded-For", "10.0.0.1")
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	require.Equal(t, http.StatusForbidden, badRec.Code)

	out = logs.String()
	require.Contains(t, out, "subscription request rejected")
	require.Contains(t, out, "code=forbidden")
	require.Contains(t, out, "remote=192.0.2.88")
	require.NotContains(t, out, badToken)
}
