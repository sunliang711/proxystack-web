package subpublish

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"proxystack-web/internal/sshutil"
)

type exitStatusError int

func (e exitStatusError) Error() string   { return "command failed" }
func (e exitStatusError) ExitStatus() int { return int(e) }

func TestNormalizeRemoteArch(t *testing.T) {
	for input, expected := range map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"} {
		actual, err := normalizeRemoteArch(input)
		require.NoError(t, err)
		require.Equal(t, expected, actual)
	}
	_, err := normalizeRemoteArch("riscv64")
	require.ErrorContains(t, err, "unsupported remote architecture")
}

func TestPrivilegedCommand(t *testing.T) {
	require.Equal(t, "/bin/true", privilegedCommand(Target{SSHUser: "root"}, "/bin/true"))
	require.Equal(t, "sudo -n /bin/true", privilegedCommand(Target{SSHUser: "deployer"}, "/bin/true"))
}

func TestRemoteTemporaryPath(t *testing.T) {
	path, err := remoteTemporaryPath()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(path, "/tmp/proxystack-web-deploy-"))
	require.Len(t, strings.TrimPrefix(path, "/tmp/proxystack-web-deploy-"), 32)
}

func TestSSHTestMissRequiresExitOneWithoutOutput(t *testing.T) {
	require.True(t, isSSHTestMiss(&sshutil.CommandError{Err: exitStatusError(1)}))
	require.False(t, isSSHTestMiss(&sshutil.CommandError{Output: []byte("sudo denied"), Err: exitStatusError(1)}))
	require.False(t, isSSHTestMiss(&sshutil.CommandError{Err: exitStatusError(255)}))
	require.False(t, isSSHTestMiss(errors.New("connection lost")))
}

func TestIsSubscriptionHealth(t *testing.T) {
	require.True(t, isSubscriptionHealth(externalHealth{Status: "ok", Version: "v1.0.5", Sources: []SourceHealth{}}))
	require.True(t, isSubscriptionHealth(externalHealth{Status: "unavailable", Version: "v1.0.5", Sources: []SourceHealth{{Name: "main"}}}))
	require.True(t, isSubscriptionHealth(externalHealth{Status: "degraded", Sources: []SourceHealth{}}))
	require.False(t, isSubscriptionHealth(externalHealth{Status: "ok"}))
	require.False(t, isSubscriptionHealth(externalHealth{Status: "healthy", Sources: []SourceHealth{}}))
}

func startForwardOnlySSHServer(t *testing.T, clientPublic ssh.PublicKey) (int, string) {
	t.Helper()
	_, hostPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	hostSigner, err := ssh.NewSignerFromKey(hostPrivate)
	require.NoError(t, err)
	serverConfig := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(key.Marshal(), clientPublic.Marshal()) {
				return nil, errors.New("unexpected client key")
			}
			return nil, nil
		},
	}
	serverConfig.AddHostKey(hostSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			raw, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				sshConn, channels, requests, err := ssh.NewServerConn(conn, serverConfig)
				if err != nil {
					return
				}
				defer sshConn.Close()
				go ssh.DiscardRequests(requests)
				for newChannel := range channels {
					if newChannel.ChannelType() != "direct-tcpip" {
						_ = newChannel.Reject(ssh.Prohibited, "shell sessions are disabled")
						continue
					}
					var payload struct {
						DestAddr   string
						DestPort   uint32
						OriginAddr string
						OriginPort uint32
					}
					if err := ssh.Unmarshal(newChannel.ExtraData(), &payload); err != nil {
						_ = newChannel.Reject(ssh.ConnectionFailed, "bad payload")
						continue
					}
					upstream, err := net.Dial("tcp", net.JoinHostPort(payload.DestAddr, strconv.Itoa(int(payload.DestPort))))
					if err != nil {
						_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
						continue
					}
					ch, chReqs, err := newChannel.Accept()
					if err != nil {
						_ = upstream.Close()
						continue
					}
					go ssh.DiscardRequests(chReqs)
					go func() {
						defer ch.Close()
						defer upstream.Close()
						_, _ = io.Copy(upstream, ch)
					}()
					go func() {
						defer ch.Close()
						defer upstream.Close()
						_, _ = io.Copy(ch, upstream)
					}()
				}
			}(raw)
		}
	}()

	return listener.Addr().(*net.TCPAddr).Port, ssh.FingerprintSHA256(hostSigner.PublicKey())
}

func TestInspectDeployDetectsExternalSubscriptionWithoutExec(t *testing.T) {
	_, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	clientPublic, err := ssh.NewPublicKey(clientPrivate.Public())
	require.NoError(t, err)
	sshPort, fingerprint := startForwardOnlySSHServer(t, clientPublic)

	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"status":"unavailable","version":"v1.0.5","users":0,"nodes":0,"sources":[{"name":"main","primary":true,"sequence":0}]}`)
	}))
	t.Cleanup(sub.Close)
	subPort := sub.Listener.Addr().(*net.TCPAddr).Port

	status, err := (SSHClient{}).InspectDeploy(context.Background(), Identity{Seed: clientPrivate.Seed()}, Target{
		SSHHost: "127.0.0.1", SSHPort: sshPort, SSHUser: "proxystack-tunnel",
		HostKeyAlgorithm: ssh.KeyAlgoED25519, HostKeyFingerprint: fingerprint,
		RemotePort: subPort, Source: "main",
	})
	require.NoError(t, err)
	require.Equal(t, "external", status.State)
	require.Equal(t, "v1.0.5", status.Version)
	require.True(t, status.ServiceActive)
	require.False(t, status.ServiceEnabled)
}

func TestInspectDeployRejectsNonSubscriptionHealthOnFallback(t *testing.T) {
	_, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	clientPublic, err := ssh.NewPublicKey(clientPrivate.Public())
	require.NoError(t, err)
	sshPort, fingerprint := startForwardOnlySSHServer(t, clientPublic)

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(other.Close)
	otherPort := other.Listener.Addr().(*net.TCPAddr).Port

	_, err = (SSHClient{}).InspectDeploy(context.Background(), Identity{Seed: clientPrivate.Seed()}, Target{
		SSHHost: "127.0.0.1", SSHPort: sshPort, SSHUser: "proxystack-tunnel",
		HostKeyAlgorithm: ssh.KeyAlgoED25519, HostKeyFingerprint: fingerprint,
		RemotePort: otherPort, Source: "main",
	})
	require.EqualError(t, err, "remote operating system detection failed")
}
