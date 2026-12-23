// Package sshutil 提供全局 SSH 客户端身份、严格 Host Key 校验与命令执行能力。
package sshutil

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	TCPTimeout       = 5 * time.Second
	HandshakeTimeout = 10 * time.Second
)

var hostKeyAlgorithms = map[string][]string{
	ssh.KeyAlgoED25519:  {ssh.KeyAlgoED25519},
	ssh.KeyAlgoECDSA256: {ssh.KeyAlgoECDSA256},
	ssh.KeyAlgoRSA:      {ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256},
}

// Identity 是面板共用的 SSH Ed25519 客户端身份。
type Identity struct {
	Seed []byte
}

// Endpoint 描述一台目标 SSH 主机及其固定的 Host Key 指纹。
type Endpoint struct {
	SSHHost            string
	SSHPort            int
	SSHUser            string
	HostKeyAlgorithm   string
	HostKeyFingerprint string
}

// Stage 是 SSH 连接测试的一个阶段。
type Stage struct {
	Name       string `json:"name"`
	Status     string `json:"status" enum:"succeeded,failed,skipped"`
	DurationMS int64  `json:"duration_ms"`
	Message    string `json:"message"`
}

// HostKeyProbeResult 是探测目标主机 SSH 公钥的结果。
type HostKeyProbeResult struct {
	Algorithm   string `json:"host_key_algorithm"`
	Fingerprint string `json:"host_key_fingerprint"`
	PublicKey   string `json:"public_key"`
}

// Conn 包装已建立的 SSH 客户端及其底层 TCP 连接。
type Conn struct {
	Client *ssh.Client
	TCP    net.Conn
}

// Close 关闭 SSH 会话与底层 TCP 连接。
func (c *Conn) Close() {
	if c == nil {
		return
	}
	if c.Client != nil {
		_ = c.Client.Close()
	}
	if c.TCP != nil {
		_ = c.TCP.Close()
	}
}

// SupportedHostKeyType 报告面板是否支持该 SSH Host Key 公钥类型。
func SupportedHostKeyType(keyType string) bool {
	_, ok := hostKeyAlgorithms[keyType]
	return ok
}

// HostKeyAlgorithms 返回给定公钥类型允许协商的 SSH 算法列表。
func HostKeyAlgorithms(keyType string) []string {
	algorithms, ok := hostKeyAlgorithms[keyType]
	if !ok {
		return nil
	}
	return append([]string(nil), algorithms...)
}

// Signer 返回 Ed25519 SSH 签名器。
func (i Identity) Signer() (ssh.Signer, error) {
	if len(i.Seed) != ed25519.SeedSize {
		return nil, errors.New("SSH identity is not configured")
	}
	return ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(i.Seed))
}

// Address 返回 host:port 形式的 SSH 目标地址。
func (e Endpoint) Address() string {
	port := e.SSHPort
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(e.SSHHost, strconv.Itoa(port))
}

// ProbeHostKey 建立一次仅做 Host Key 握手的连接，读取对端主机公钥与 SHA256 指纹供管理员确认。
func ProbeHostKey(ctx context.Context, host string, port int) (*HostKeyProbeResult, error) {
	if port == 0 {
		port = 22
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	tcp, err := (&net.Dialer{Timeout: TCPTimeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, errors.New("SSH TCP connection failed")
	}
	defer tcp.Close()

	var captured ssh.PublicKey
	algorithms := []string{
		ssh.KeyAlgoED25519,
		ssh.KeyAlgoECDSA256,
		ssh.KeyAlgoRSASHA512,
		ssh.KeyAlgoRSASHA256,
	}
	config := &ssh.ClientConfig{
		User:              "probe",
		HostKeyAlgorithms: algorithms,
		Timeout:           HandshakeTimeout,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			captured = key
			return errors.New("host key captured")
		},
	}
	_ = tcp.SetDeadline(time.Now().Add(HandshakeTimeout))
	_, _, _, _ = ssh.NewClientConn(tcp, address, config)
	_ = tcp.SetDeadline(time.Time{})
	if captured == nil {
		return nil, errors.New("failed to read SSH host key")
	}
	if !SupportedHostKeyType(captured.Type()) {
		return nil, errors.New("unsupported SSH host key algorithm: " + captured.Type())
	}
	return &HostKeyProbeResult{
		Algorithm:   captured.Type(),
		Fingerprint: ssh.FingerprintSHA256(captured),
		PublicKey:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(captured))),
	}, nil
}

// Connect 使用面板 SSH 密钥和固定 Host Key 指纹建立 SSH 连接，并记录分阶段诊断信息。
func Connect(ctx context.Context, identity Identity, endpoint Endpoint, stages *[]Stage) (*Conn, error) {
	sshSigner, err := identity.Signer()
	if err != nil {
		return nil, err
	}
	algorithms, ok := hostKeyAlgorithms[endpoint.HostKeyAlgorithm]
	if !ok {
		return nil, errors.New("unsupported SSH host key algorithm")
	}

	started := time.Now()
	address := endpoint.Address()
	tcp, err := (&net.Dialer{Timeout: TCPTimeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		if stages != nil {
			*stages = append(*stages, FailedStage("tcp", started, "SSH TCP connection failed"))
		}
		return nil, errors.New("SSH TCP connection failed")
	}
	if stages != nil {
		*stages = append(*stages, SucceededStage("tcp", started, "SSH TCP connection established"))
	}

	verifiedHostKey := false
	config := &ssh.ClientConfig{
		User:              endpoint.SSHUser,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(sshSigner)},
		Timeout:           HandshakeTimeout,
		HostKeyAlgorithms: append([]string(nil), algorithms...),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if key.Type() != endpoint.HostKeyAlgorithm || ssh.FingerprintSHA256(key) != endpoint.HostKeyFingerprint {
				return errors.New("SSH host key does not match the configured fingerprint")
			}
			verifiedHostKey = true
			return nil
		},
	}
	_ = tcp.SetDeadline(time.Now().Add(HandshakeTimeout))
	handshakeStarted := time.Now()
	conn, chans, reqs, err := ssh.NewClientConn(tcp, address, config)
	_ = tcp.SetDeadline(time.Time{})
	if err != nil {
		_ = tcp.Close()
		if !verifiedHostKey {
			if stages != nil {
				*stages = append(*stages, FailedStage("host_key", handshakeStarted, "SSH host key verification failed"))
				*stages = append(*stages, SkippedStage("ssh_auth", "SSH authentication was not attempted"))
			}
			return nil, errors.New("SSH host key verification failed")
		}
		if stages != nil {
			*stages = append(*stages, SucceededStage("host_key", handshakeStarted, "SSH host key verified"))
			*stages = append(*stages, FailedStage("ssh_auth", handshakeStarted, "SSH public key authentication failed"))
		}
		return nil, errors.New("SSH public key authentication failed")
	}
	if stages != nil {
		*stages = append(*stages, SucceededStage("host_key", handshakeStarted, "SSH host key verified"))
		*stages = append(*stages, SucceededStage("ssh_auth", handshakeStarted, "SSH public key authentication succeeded"))
	}
	return &Conn{Client: ssh.NewClient(conn, chans, reqs), TCP: tcp}, nil
}

// SucceededStage 构造成功阶段记录。
func SucceededStage(name string, started time.Time, message string) Stage {
	return Stage{Name: name, Status: "succeeded", DurationMS: time.Since(started).Milliseconds(), Message: message}
}

// FailedStage 构造失败阶段记录。
func FailedStage(name string, started time.Time, message string) Stage {
	return Stage{Name: name, Status: "failed", DurationMS: time.Since(started).Milliseconds(), Message: message}
}

// SkippedStage 构造跳过阶段记录。
func SkippedStage(name, message string) Stage {
	return Stage{Name: name, Status: "skipped", Message: message}
}

// CommandError 保留远程命令的退出码与输出文本。
type CommandError struct {
	Output []byte
	Err    error
}

func (e *CommandError) Error() string {
	if output := strings.TrimSpace(string(e.Output)); output != "" {
		return output
	}
	return e.Err.Error()
}

func (e *CommandError) Unwrap() error { return e.Err }

// RunCommand 执行一条远程命令，合并 stdout/stderr 返回。
func RunCommand(ctx context.Context, client interface {
	NewSession() (*ssh.Session, error)
}, command string, stdin io.Reader) ([]byte, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if stdin != nil {
		session.Stdin = stdin
	}
	type result struct {
		output []byte
		err    error
	}
	done := make(chan result, 1)
	go func() {
		output, runErr := session.CombinedOutput(command)
		done <- result{output: output, err: runErr}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			return nil, &CommandError{Output: res.output, Err: res.err}
		}
		return res.output, nil
	case <-ctx.Done():
		_ = session.Close()
		return nil, ctx.Err()
	}
}

// RunCommandStdout 执行远程命令并分别返回 stdout 与 stderr（适合解析 JSON 输出）。
func RunCommandStdout(ctx context.Context, client interface {
	NewSession() (*ssh.Session, error)
}, command string, stdin io.Reader) ([]byte, []byte, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, nil, err
	}
	defer session.Close()
	if stdin != nil {
		session.Stdin = stdin
	}
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	done := make(chan error, 1)
	go func() {
		done <- session.Run(command)
	}()
	select {
	case runErr := <-done:
		if runErr != nil {
			return stdout.Bytes(), stderr.Bytes(), &CommandError{Output: stderr.Bytes(), Err: runErr}
		}
		return stdout.Bytes(), stderr.Bytes(), nil
	case <-ctx.Done():
		_ = session.Close()
		return nil, nil, ctx.Err()
	}
}

// RunTest 执行退出码为 0/1 的布尔探测命令。
func RunTest(ctx context.Context, client interface {
	NewSession() (*ssh.Session, error)
}, command string) (bool, error) {
	_, err := RunCommand(ctx, client, command, nil)
	if err == nil {
		return true, nil
	}
	var commandErr *CommandError
	if errors.As(err, &commandErr) && strings.TrimSpace(string(commandErr.Output)) == "" {
		var exitErr interface{ ExitStatus() int }
		if errors.As(commandErr, &exitErr) && exitErr.ExitStatus() == 1 {
			return false, nil
		}
	}
	return false, err
}

// PrivilegedCommand 在非 root 用户时包装 sudo -n。
func PrivilegedCommand(sshUser, command string) string {
	if sshUser == "root" {
		return command
	}
	return "sudo -n " + command
}

// PrivilegedShell 在远端以 root shell 执行一段完整脚本（自动处理非 root 时的 sudo -n sh -c）。
func PrivilegedShell(sshUser, script string) string {
	quoted := ShellQuote(script)
	if sshUser == "root" {
		return "sh -c " + quoted
	}
	return "sudo -n sh -c " + quoted
}

// ShellQuote 将字符串转义为 POSIX shell 单引号字面量。
func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
