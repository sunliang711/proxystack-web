package remotehost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"proxystack-web/internal/sshutil"
	"proxystack-web/internal/xrayapi"
)

const (
	defaultKeepaliveInterval = 20 * time.Second
	defaultKeepaliveTimeout  = 5 * time.Second
	defaultPoolIdleTTL       = 5 * time.Minute
	pooledSessionOpenTimeout = 3 * time.Second
)

type sshPoolKey struct {
	seedHash    [32]byte
	address     string
	sshUser     string
	hostKeyAlgo string
	fingerprint string
}

func makePoolKey(identity sshutil.Identity, endpoint sshutil.Endpoint) sshPoolKey {
	return sshPoolKey{
		seedHash:    sha256.Sum256(identity.Seed),
		address:     endpoint.Address(),
		sshUser:     endpoint.SSHUser,
		hostKeyAlgo: endpoint.HostKeyAlgorithm,
		fingerprint: endpoint.HostKeyFingerprint,
	}
}

type pooledConn struct {
	conn      *sshutil.Conn
	done      chan struct{}
	closeOnce sync.Once
	lastUsed  time.Time
}

func (p *pooledConn) close() {
	p.closeOnce.Do(func() {
		close(p.done)
		p.conn.Close()
	})
}

type sshPool struct {
	mu                sync.Mutex
	closed            bool
	conns             map[sshPoolKey]*pooledConn
	keepaliveInterval time.Duration
	keepaliveTimeout  time.Duration
	idleTTL           time.Duration
	now               func() time.Time
	dial              func(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) (*sshutil.Conn, error)
}

func newSSHPool() *sshPool {
	return &sshPool{
		conns:             map[sshPoolKey]*pooledConn{},
		keepaliveInterval: defaultKeepaliveInterval,
		keepaliveTimeout:  defaultKeepaliveTimeout,
		idleTTL:           defaultPoolIdleTTL,
		now:               time.Now,
		dial: func(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) (*sshutil.Conn, error) {
			return sshutil.Connect(ctx, identity, endpoint, nil)
		},
	}
}

func (p *sshPool) get(key sshPoolKey) *pooledConn {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	entry := p.conns[key]
	if entry != nil {
		entry.lastUsed = p.now()
	}
	return entry
}

func (p *sshPool) put(key sshPoolKey, conn *sshutil.Conn) (*pooledConn, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		conn.Close()
		return nil, errors.New("ssh pool closed")
	}
	if prev := p.conns[key]; prev != nil {
		prev.close()
	}
	entry := &pooledConn{
		conn:     conn,
		done:     make(chan struct{}),
		lastUsed: p.now(),
	}
	p.conns[key] = entry
	p.mu.Unlock()
	go p.keepaliveLoop(key, entry)
	return entry, nil
}

func (p *sshPool) evict(key sshPoolKey, target *pooledConn) {
	p.mu.Lock()
	if current := p.conns[key]; current == target {
		delete(p.conns, key)
	}
	p.mu.Unlock()
	target.close()
}

func (p *sshPool) touch(entry *pooledConn) {
	p.mu.Lock()
	entry.lastUsed = p.now()
	p.mu.Unlock()
}

func (p *sshPool) isIdle(entry *pooledConn) bool {
	p.mu.Lock()
	idle := p.idleTTL > 0 && p.now().Sub(entry.lastUsed) >= p.idleTTL
	p.mu.Unlock()
	return idle
}

func (p *sshPool) keepaliveLoop(key sshPoolKey, entry *pooledConn) {
	if p.keepaliveInterval <= 0 {
		return
	}
	ticker := time.NewTicker(p.keepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-entry.done:
			return
		case <-ticker.C:
			if p.isIdle(entry) {
				p.evict(key, entry)
				return
			}
			if !p.ping(entry) {
				p.evict(key, entry)
				return
			}
		}
	}
}

func (p *sshPool) ping(entry *pooledConn) bool {
	errCh := make(chan error, 1)
	go func() {
		_, _, err := entry.conn.Client.SendRequest("keepalive@openssh.com", true, nil)
		errCh <- err
	}()
	timer := time.NewTimer(p.keepaliveTimeout)
	defer timer.Stop()
	select {
	case err := <-errCh:
		return err == nil
	case <-timer.C:
		return false
	case <-entry.done:
		return false
	}
}

func (p *sshPool) closeAll() {
	p.mu.Lock()
	p.closed = true
	entries := make([]*pooledConn, 0, len(p.conns))
	for k, entry := range p.conns {
		entries = append(entries, entry)
		delete(p.conns, k)
	}
	p.mu.Unlock()
	for _, entry := range entries {
		entry.close()
	}
}

func newSessionWithContext(ctx context.Context, client *ssh.Client) (*ssh.Session, error) {
	type result struct {
		session *ssh.Session
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := client.NewSession()
		ch <- result{session: s, err: err}
	}()
	select {
	case res := <-ch:
		return res.session, res.err
	case <-ctx.Done():
		go func() {
			if res := <-ch; res.session != nil {
				_ = res.session.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func (p *sshPool) openSession(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) (sshPoolKey, *pooledConn, *ssh.Session, error) {
	key := makePoolKey(identity, endpoint)
	if entry := p.get(key); entry != nil {
		// 复用连接若已在网络侧半开，限定短时打开会话，失败则立即淘汰并重拨，避免把整轮超时耗尽。
		openCtx, cancel := context.WithTimeout(ctx, pooledSessionOpenTimeout)
		session, err := newSessionWithContext(openCtx, entry.conn.Client)
		cancel()
		if err == nil {
			p.touch(entry)
			return key, entry, session, nil
		}
		p.evict(key, entry)
		if ctx.Err() != nil {
			return key, nil, nil, ctx.Err()
		}
	}

	conn, err := p.dial(ctx, identity, endpoint)
	if err != nil {
		return key, nil, nil, err
	}
	entry, err := p.put(key, conn)
	if err != nil {
		return key, nil, nil, err
	}
	session, err := newSessionWithContext(ctx, entry.conn.Client)
	if err != nil {
		p.evict(key, entry)
		return key, nil, nil, err
	}
	p.touch(entry)
	return key, entry, session, nil
}

func (p *sshPool) queryStats(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, apiPort int) ([]xrayapi.Stat, error) {
	key, entry, session, err := p.openSession(ctx, identity, endpoint)
	if err != nil {
		return nil, err
	}
	defer session.Close()

	cmd := sshutil.PrivilegedCommand(
		endpoint.SSHUser,
		fmt.Sprintf("%s api statsquery --server=127.0.0.1:%d --timeout=3 -reset=true", XrayBinaryPath, apiPort),
	)
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	done := make(chan error, 1)
	go func() {
		done <- session.Run(cmd)
	}()
	select {
	case runErr := <-done:
		if runErr != nil {
			var exitErr *ssh.ExitError
			if !errors.As(runErr, &exitErr) {
				p.evict(key, entry)
			}
			cmdErr := &sshutil.CommandError{Output: stderr.Bytes(), Err: runErr}
			return nil, fmt.Errorf("remote xray statsquery failed: %w: %s", cmdErr, strings.TrimSpace(stderr.String()))
		}
		p.touch(entry)
		return xrayapi.ParseStats(stdout.Bytes())
	case <-ctx.Done():
		_ = session.Close()
		p.evict(key, entry)
		<-done
		return nil, fmt.Errorf("remote xray statsquery failed: %w: %s", ctx.Err(), strings.TrimSpace(stderr.String()))
	}
}
