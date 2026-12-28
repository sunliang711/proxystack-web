package remotehost

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"proxystack-web/internal/sshutil"
)

type fakeSSHServer struct {
	endpoint sshutil.Endpoint
	accepts  atomic.Int64
	execs    atomic.Int64
	mu       sync.Mutex
	conns    []net.Conn
	hangNext atomic.Bool
	hangWait chan struct{}
	listener net.Listener
}

func startFakeSSHServer(t *testing.T, clientPub ssh.PublicKey) *fakeSSHServer {
	t.Helper()
	_, hostPrivRaw, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	hostSigner, err := ssh.NewSignerFromKey(hostPrivRaw)
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	srv := &fakeSSHServer{
		endpoint: sshutil.Endpoint{
			SSHHost:            host,
			SSHPort:            port,
			SSHUser:            "root",
			HostKeyAlgorithm:   ssh.KeyAlgoED25519,
			HostKeyFingerprint: ssh.FingerprintSHA256(hostSigner.PublicKey()),
		},
		listener: ln,
		hangWait: make(chan struct{}),
	}

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), clientPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unauthorized")
		},
	}
	cfg.AddHostKey(hostSigner)

	go func() {
		for {
			tcp, err := ln.Accept()
			if err != nil {
				return
			}
			srv.accepts.Add(1)
			srv.mu.Lock()
			srv.conns = append(srv.conns, tcp)
			srv.mu.Unlock()
			go srv.serveConn(tcp, cfg)
		}
	}()

	t.Cleanup(func() {
		_ = ln.Close()
		close(srv.hangWait)
		srv.dropAll()
	})
	return srv
}

func (s *fakeSSHServer) dropAll() {
	s.mu.Lock()
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (s *fakeSSHServer) serveConn(tcp net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(tcp, cfg)
	if err != nil {
		_ = tcp.Close()
		return
	}
	go func() {
		for req := range reqs {
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		}
	}()
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.serveSession(ch, requests)
	}
}

func (s *fakeSSHServer) serveSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer ch.Close()
	for req := range requests {
		if req.Type != "exec" {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			continue
		}
		if req.WantReply {
			_ = req.Reply(true, nil)
		}
		s.execs.Add(1)
		if s.hangNext.Swap(false) {
			<-s.hangWait
			return
		}
		_, _ = ch.Write([]byte(`{"stat":[{"name":"inbound>>>vmess-websocket>>>traffic>>>uplink","value":100}]}`))
		var exitStatus [4]byte
		binary.BigEndian.PutUint32(exitStatus[:], 0)
		_, _ = ch.SendRequest("exit-status", false, exitStatus[:])
		return
	}
}

func TestSSHClientQueryStatsReusesAndRecoversConnections(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	clientPub, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	identity := sshutil.Identity{Seed: priv.Seed()}

	srv := startFakeSSHServer(t, clientPub)
	client := NewSSHClient()
	defer func() { _ = client.Close() }()

	ctx := context.Background()
	for range 3 {
		stats, err := client.QueryStats(ctx, identity, srv.endpoint, 18080)
		require.NoError(t, err)
		require.Len(t, stats, 1)
		require.EqualValues(t, 100, stats[0].Value)
	}
	require.EqualValues(t, 1, srv.accepts.Load(), "expected multiple queries to reuse a single SSH connection")
	require.EqualValues(t, 3, srv.execs.Load())

	// 服务端断开空闲连接后，下一次采集应自动淘汰死连接并重拨成功。
	srv.dropAll()
	require.Eventually(t, func() bool {
		client.pool.mu.Lock()
		defer client.pool.mu.Unlock()
		return len(client.pool.conns) > 0
	}, time.Second, 10*time.Millisecond)

	stats, err := client.QueryStats(ctx, identity, srv.endpoint, 18080)
	require.NoError(t, err)
	require.Len(t, stats, 1)
	require.EqualValues(t, 2, srv.accepts.Load(), "expected redial after dropped connection")
	require.EqualValues(t, 4, srv.execs.Load())

	// 命令执行超时后应淘汰该连接，后续查询重新建立健康连接。
	srv.hangNext.Store(true)
	timeoutCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	_, err = client.QueryStats(timeoutCtx, identity, srv.endpoint, 18080)
	cancel()
	require.Error(t, err)

	stats, err = client.QueryStats(ctx, identity, srv.endpoint, 18080)
	require.NoError(t, err)
	require.Len(t, stats, 1)
	require.EqualValues(t, 3, srv.accepts.Load(), "expected fresh connection after timed out query")
	require.EqualValues(t, 6, srv.execs.Load())
}
