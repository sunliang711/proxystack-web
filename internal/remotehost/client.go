package remotehost

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"proxystack-web/internal/sshutil"
	"proxystack-web/internal/xrayapi"
)

const (
	xrayInstallScriptURL = "https://github.com/XTLS/Xray-install/raw/main/install-release.sh"
	acmeInstallURL       = "https://get.acme.sh"
)

var legacyTrafficUnits = []string{
	"xray-traffic-hourly.timer",
	"xray-traffic-daily.timer",
	"xray-traffic-hourly.service",
	"xray-traffic-daily.service",
}

// SSHClient 通过 SSH 管理远端 Ubuntu/Debian 主机上的 Xray 实例与流量采集。
type SSHClient struct{}

// Inspect 通过单次 SSH 会话批量探测远端主机的系统、权限、Xray/Nginx 状态、存量实例和遗留 xray-traffic 定时器。
func (SSHClient) Inspect(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) (*InspectResult, error) {
	result := &InspectResult{
		Stages:              []sshutil.Stage{},
		LegacyTrafficTimers: []string{},
		Instances:           []DiscoveredInstance{},
	}
	conn, err := sshutil.Connect(ctx, identity, endpoint, &result.Stages)
	if err != nil {
		return result, err
	}
	defer conn.Close()

	probeStarted := time.Now()
	script := buildInspectProbeScript(endpoint.SSHUser)
	out, _, err := sshutil.RunCommandStdout(ctx, conn.Client, "sh -s", strings.NewReader(script))
	if err != nil {
		result.Stages = append(result.Stages, sshutil.FailedStage("inspect", probeStarted, err.Error()))
		return result, fmt.Errorf("remote inspect probe failed: %w", err)
	}
	if err := parseInspectOutput(string(out), result, probeStarted); err != nil {
		return result, err
	}
	result.Stages = append(result.Stages, sshutil.SucceededStage("inspect", probeStarted, "Remote inspection completed"))
	return result, nil
}

func buildInspectProbeScript(sshUser string) string {
	inner := fmt.Sprintf(`set +e
PUB_IP=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}')
case "$PUB_IP" in
  ""|10.*|127.*|192.168.*|169.254.*|172.1[6-9].*|172.2[0-9].*|172.3[0-1].*|100.6[4-9].*|100.[7-9][0-9].*|100.1[01][0-9].*|100.12[0-7].*)
    PUB_IP=$(curl -4 -fsS --max-time 1 ifconfig.me 2>/dev/null || true)
    ;;
esac
echo "PUBLIC_IPV4=${PUB_IP}"
if [ -x %s ]; then
  echo "XRAY_INSTALLED=1"
  echo "XRAY_VERSION=$(%s version 2>/dev/null | head -n 1)"
else
  echo "XRAY_INSTALLED=0"
fi
if command -v nginx >/dev/null 2>&1; then
  echo "NGINX_INSTALLED=1"
  if systemctl is-active --quiet nginx; then
    echo "NGINX_ACTIVE=1"
  else
    echo "NGINX_ACTIVE=0"
  fi
else
  echo "NGINX_INSTALLED=0"
  echo "NGINX_ACTIVE=0"
fi
for unit in %s; do
  if systemctl is-active --quiet "$unit" || systemctl is-enabled --quiet "$unit"; then
    echo "TIMER=${unit}"
  fi
done
find %s -maxdepth 1 -type f -name '*.json' 2>/dev/null | LC_ALL=C sort | while IFS= read -r path; do
  [ -z "$path" ] && continue
  base=$(basename "$path")
  name=${base%%.json}
  case "$name" in ""|.*) continue ;; esac
  unit="xray@${name}"
  [ "$name" = "config" ] && unit="xray"
  act=0
  systemctl is-active --quiet "$unit" && act=1
  ena=0
  systemctl is-enabled --quiet "$unit" && ena=1
  b64=$(base64 < "$path" 2>/dev/null | tr -d '\r\n')
  [ -n "$b64" ] && echo "CONFIG=${name}|${path}|${act}|${ena}|${b64}"
done
`, XrayBinaryPath, XrayBinaryPath, strings.Join(legacyTrafficUnits, " "), XrayConfigDir)

	var b strings.Builder
	b.WriteString(`set +e
PSW_OS=$(uname -s 2>/dev/null | tr '[:upper:]' '[:lower:]')
PSW_ARCH=$(uname -m 2>/dev/null)
echo "OS=${PSW_OS}"
echo "ARCH=${PSW_ARCH}"
if [ "$PSW_OS" != "linux" ]; then
  exit 0
fi
`)
	if sshUser != "root" && sshUser != "" {
		b.WriteString(`if ! sudo -n /bin/true 2>/dev/null; then
  echo "__PSW_NO_SUDO__"
  exit 0
fi
echo "__PSW_SUDO_OK__"
exec sudo -n sh -s <<'PSW_PRIV_EOF'
`)
		b.WriteString(inner)
		b.WriteString("PSW_PRIV_EOF\n")
	} else {
		b.WriteString("echo \"__PSW_SUDO_OK__\"\n")
		b.WriteString(inner)
	}
	return b.String()
}

func parseInspectOutput(raw string, result *InspectResult, started time.Time) error {
	sawOS := false
	sudoOK := false
	noSudo := false

	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		if line == "__PSW_NO_SUDO__" {
			noSudo = true
			continue
		}
		if line == "__PSW_SUDO_OK__" {
			sudoOK = true
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "OS":
			result.OS = strings.TrimSpace(val)
			sawOS = result.OS != ""
		case "ARCH":
			result.Arch = strings.TrimSpace(val)
		case "PUBLIC_IPV4":
			result.PublicIPv4 = strings.TrimSpace(val)
		case "XRAY_INSTALLED":
			result.XrayInstalled = val == "1"
		case "XRAY_VERSION":
			result.XrayVersion = strings.TrimSpace(val)
		case "NGINX_INSTALLED":
			result.NginxInstalled = val == "1"
		case "NGINX_ACTIVE":
			result.NginxActive = val == "1"
		case "TIMER":
			if val != "" {
				result.LegacyTrafficTimers = append(result.LegacyTrafficTimers, val)
			}
		case "CONFIG":
			parts := strings.SplitN(val, "|", 5)
			if len(parts) != 5 {
				continue
			}
			name, path, active, enabled := parts[0], parts[1], parts[2] == "1", parts[3] == "1"
			decoded, err := base64.StdEncoding.DecodeString(parts[4])
			if err != nil {
				continue
			}
			inst, parseErr := ParseRemoteXrayConfig(name, path, decoded, active, enabled, result.NginxActive)
			if parseErr == nil && inst != nil {
				result.Instances = append(result.Instances, *inst)
			}
		}
	}

	if !sawOS {
		return errors.New("remote OS detection failed")
	}
	if result.OS != "linux" {
		return errors.New("remote host must run Linux")
	}
	if noSudo || !sudoOK {
		result.Stages = append(result.Stages, sshutil.FailedStage("privilege", started, "SSH user is neither root nor passwordless sudo"))
		return errors.New("SSH user must be root or support passwordless sudo")
	}
	result.Sudo = true
	result.Stages = append(result.Stages, sshutil.SucceededStage("privilege", started, "Privilege check passed"))
	return nil
}

// DisableLegacyTrafficTimers 停用并禁用远端主机原有的 xray-traffic 定时器和服务。
func (SSHClient) DisableLegacyTrafficTimers(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) ([]string, error) {
	conn, err := sshutil.Connect(ctx, identity, endpoint, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return disableTimers(ctx, conn.Client, endpoint)
}

func disableTimers(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint) ([]string, error) {
	disabled := []string{}
	for _, unit := range legacyTrafficUnits {
		active, _ := sshutil.RunTest(ctx, client, "systemctl is-active --quiet "+unit)
		enabled, _ := sshutil.RunTest(ctx, client, "systemctl is-enabled --quiet "+unit)
		if !active && !enabled {
			continue
		}
		if _, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedCommand(endpoint.SSHUser, "systemctl disable --now "+unit), nil); err != nil {
			return disabled, fmt.Errorf("disable %s: %w", unit, err)
		}
		disabled = append(disabled, unit)
	}
	return disabled, nil
}

// ApplyNode 在远端主机上部署或更新节点配置（vmess-websocket 与 vless-reality 二选一），并确保开启 HandlerService 与 tag。
func (SSHClient) ApplyNode(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, logf Logf) (*ApplyResult, error) {
	if spec.Protocol != ProtocolVmess && spec.Protocol != ProtocolVless {
		return nil, fmt.Errorf("unsupported remote protocol: %s", spec.Protocol)
	}
	configBytes, err := RenderXrayJSON(spec)
	if err != nil {
		return nil, err
	}

	logf.log("Connecting to %s@%s", endpoint.SSHUser, endpoint.Address())
	conn, err := sshutil.Connect(ctx, identity, endpoint, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, "/bin/true"), nil); err != nil {
		return nil, errors.New("SSH user must be root or support passwordless sudo")
	}

	res := &ApplyResult{
		ServiceName: ServiceNameFor(spec.Protocol),
		ConfigPath:  filepath.Join(XrayConfigDir, ServiceNameFor(spec.Protocol)+".json"),
	}

	disabledTimers, err := disableTimers(ctx, conn.Client, endpoint)
	if err != nil {
		return nil, err
	}
	res.DisabledTimers = disabledTimers
	if len(disabledTimers) > 0 {
		logf.log("Disabled legacy traffic units: %s", strings.Join(disabledTimers, ", "))
	}

	// 停掉互斥的另一种协议和单文件 xray.service，避免 443 或 18080 端口冲突。
	conflictService := ServiceVless
	if spec.Protocol == ProtocolVless {
		conflictService = ServiceVmess
	}
	for _, unit := range []string{"xray@" + conflictService, "xray"} {
		active, _ := sshutil.RunTest(ctx, conn.Client, "systemctl is-active --quiet "+unit)
		enabled, _ := sshutil.RunTest(ctx, conn.Client, "systemctl is-enabled --quiet "+unit)
		if active || enabled {
			logf.log("Stopping conflicting service %s", unit)
			if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, "systemctl disable --now "+unit), nil); err != nil {
				return nil, fmt.Errorf("stop conflicting service %s failed: %w", unit, err)
			}
			res.StoppedConflicts = append(res.StoppedConflicts, unit)
		}
	}

	hasXray, _ := sshutil.RunTest(ctx, conn.Client, "/usr/bin/test -x "+XrayBinaryPath)
	if !hasXray {
		logf.log("Installing xray on remote host")
		if err := ensureBasePackages(ctx, conn.Client, endpoint); err != nil {
			return nil, err
		}
		installCmd := fmt.Sprintf("bash -c \"$(curl -fsSL %s)\" @ install -u root", xrayInstallScriptURL)
		if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, installCmd), nil); err != nil {
			return nil, fmt.Errorf("install xray failed: %w", err)
		}
	}

	if spec.Protocol == ProtocolVmess {
		restartedNginx, err := ensureVmessTLSAndNginx(ctx, conn.Client, endpoint, spec, logf)
		if err != nil {
			return nil, err
		}
		res.RestartedNginx = restartedNginx
	}

	if err := ensureFirewallAndBBR(ctx, conn.Client, endpoint, spec, logf); err != nil {
		logf.log("Firewall/BBR setup warning: %v", err)
	}

	logf.log("Writing and validating %s", res.ConfigPath)
	if err := writeValidatedXrayConfig(ctx, conn.Client, endpoint, res.ConfigPath, configBytes); err != nil {
		return nil, err
	}

	unit := "xray@" + res.ServiceName
	logf.log("Enabling and restarting %s", unit)
	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, fmt.Sprintf("systemctl daemon-reload && systemctl enable %s && systemctl restart %s", unit, unit)), nil); err != nil {
		return nil, fmt.Errorf("restart %s failed: %w", unit, err)
	}
	res.RestartedXray = true
	return res, nil
}

// AddClient 通过 HandlerService 热添加单个客户端，并同步持久化到远端 JSON 配置文件。
func (SSHClient) AddClient(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, client ClientEntry) error {
	patchBytes, err := RenderAddUserPatch(spec, client)
	if err != nil {
		return err
	}
	configBytes, err := RenderXrayJSON(spec)
	if err != nil {
		return err
	}
	conn, err := sshutil.Connect(ctx, identity, endpoint, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	serviceName := ServiceNameFor(spec.Protocol)
	configPath := filepath.Join(XrayConfigDir, serviceName+".json")
	if err := writeValidatedXrayConfig(ctx, conn.Client, endpoint, configPath, configBytes); err != nil {
		return err
	}
	tmpPatch := randomTempFile(".adu", ".json")
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = sshutil.RunCommand(cleanCtx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, "rm -f "+tmpPatch), nil)
	}()
	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, "umask 077 && cat > "+tmpPatch), strings.NewReader(string(patchBytes))); err != nil {
		return err
	}
	aduCmd := fmt.Sprintf("%s api adu --server=127.0.0.1:%d --timeout=3 %s", XrayBinaryPath, spec.EffectiveAPIPort(), tmpPatch)
	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, aduCmd), nil); err != nil {
		// 热更新失败（如刚加完 HandlerService 尚未重启过）时回退为重启实例以立即生效。
		if _, restartErr := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, "systemctl restart xray@"+serviceName), nil); restartErr != nil {
			return fmt.Errorf("adu failed (%v) and restart failed (%w)", err, restartErr)
		}
	}
	return nil
}

// RemoveClient 通过 HandlerService 热移除单个客户端，并同步持久化到远端 JSON 配置文件。
func (SSHClient) RemoveClient(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, email string) error {
	if email == "" || strings.HasPrefix(email, "-") {
		return fmt.Errorf("invalid client email: %q", email)
	}
	configBytes, err := RenderXrayJSON(spec)
	if err != nil {
		return err
	}
	conn, err := sshutil.Connect(ctx, identity, endpoint, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	serviceName := ServiceNameFor(spec.Protocol)
	configPath := filepath.Join(XrayConfigDir, serviceName+".json")
	if err := writeValidatedXrayConfig(ctx, conn.Client, endpoint, configPath, configBytes); err != nil {
		return err
	}
	rmuCmd := fmt.Sprintf("%s api rmu --server=127.0.0.1:%d --timeout=3 -tag=%s %s",
		XrayBinaryPath, spec.EffectiveAPIPort(), sshutil.ShellQuote(spec.EffectiveTag()), sshutil.ShellQuote(email))
	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, rmuCmd), nil); err != nil {
		if _, restartErr := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, "systemctl restart xray@"+serviceName), nil); restartErr != nil {
			return fmt.Errorf("rmu failed (%v) and restart failed (%w)", err, restartErr)
		}
	}
	return nil
}

// QueryStats 通过 SSH 执行远端 xray api statsquery -reset=true 并解析计数。
func (SSHClient) QueryStats(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, apiPort int) ([]xrayapi.Stat, error) {
	if apiPort <= 0 {
		apiPort = DefaultAPIPort
	}
	conn, err := sshutil.Connect(ctx, identity, endpoint, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	cmd := fmt.Sprintf("%s api statsquery --server=127.0.0.1:%d --timeout=3 -reset=true", XrayBinaryPath, apiPort)
	stdout, stderr, err := sshutil.RunCommandStdout(ctx, conn.Client, sshutil.PrivilegedCommand(endpoint.SSHUser, cmd), nil)
	if err != nil {
		return nil, fmt.Errorf("remote xray statsquery failed: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	return xrayapi.ParseStats(stdout)
}

func ensureBasePackages(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint) error {
	script := `export DEBIAN_FRONTEND=noninteractive
for cmd in curl jq lsof socat; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    apt-get update -qq && apt-get install -y -qq curl jq lsof socat dnsutils
    break
  fi
done`
	_, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil)
	return err
}

func ensureFirewallAndBBR(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint, spec NodeSpec, logf Logf) error {
	port := spec.Port
	if port <= 0 {
		port = 443
	}
	allow80 := ""
	if spec.Protocol == ProtocolVmess {
		allow80 = "ufw allow 80/tcp >/dev/null 2>&1 || true\n"
	}
	script := fmt.Sprintf(`if command -v ufw >/dev/null 2>&1; then
  SSHD_PORT=$(lsof -i -P -n 2>/dev/null | awk '/sshd.*LISTEN/{print $9}' | head -n1 | grep -oE '[0-9]+$' || true)
  [ -n "$SSHD_PORT" ] && ufw allow "$SSHD_PORT/tcp" >/dev/null 2>&1 || true
  %sufw allow %d/tcp >/dev/null 2>&1 || true
fi
if command -v sysctl >/dev/null 2>&1 && [ ! -f /etc/sysctl.d/99-init-bbr.conf ]; then
  mkdir -p /etc/sysctl.d
  printf "net.core.default_qdisc=fq\nnet.ipv4.tcp_congestion_control=bbr\n" > /etc/sysctl.d/99-init-bbr.conf
  sysctl --system >/dev/null 2>&1 || true
fi`, allow80, port)
	_, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil)
	if err == nil {
		logf.log("Verified firewall rules and BBR settings")
	}
	return err
}

func ensureVmessTLSAndNginx(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint, spec NodeSpec, logf Logf) (bool, error) {
	if spec.Domain == "" {
		return false, errors.New("domain is required for vmess-websocket")
	}
	certPem := fmt.Sprintf("%s/%s.pem", CertDir, spec.Domain)
	certKey := fmt.Sprintf("%s/%s.key", CertDir, spec.Domain)
	hasCert, err := sshutil.RunTest(ctx, client, sshutil.PrivilegedCommand(endpoint.SSHUser, fmt.Sprintf("/usr/bin/test -s %s && /usr/bin/test -s %s", sshutil.ShellQuote(certPem), sshutil.ShellQuote(certKey))))
	if err != nil {
		return false, err
	}

	if spec.TLSMode == TLSModeXray {
		if !hasCert {
			if spec.ACMEEmail == "" {
				return false, fmt.Errorf("TLS certificate %s is missing; provide acme_email to issue one automatically", certPem)
			}
			if err := issueCertStandalone(ctx, client, endpoint, spec.ACMEEmail, spec.Domain, logf); err != nil {
				return false, err
			}
		}
		return false, nil
	}

	// nginx reverse proxy mode
	hasNginx, _ := sshutil.RunTest(ctx, client, "command -v nginx >/dev/null 2>&1")
	if !hasNginx {
		logf.log("Installing nginx on remote host")
		if _, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, "export DEBIAN_FRONTEND=noninteractive && apt-get update -qq && apt-get install -y -qq nginx"), nil); err != nil {
			return false, fmt.Errorf("install nginx failed: %w", err)
		}
	}
	if !hasCert {
		if spec.ACMEEmail == "" {
			return false, fmt.Errorf("TLS certificate %s is missing; provide acme_email to issue one automatically", certPem)
		}
		if err := issueCertNginx(ctx, client, endpoint, spec.ACMEEmail, spec.Domain, logf); err != nil {
			return false, err
		}
	}

	confText, err := RenderNginxSiteConf(spec.Domain, spec.WSPath, spec.Port, spec.LocalPort)
	if err != nil {
		return false, err
	}
	confAvail := filepath.Join(NginxSitesAvailable, ServiceVmess+".conf")
	confLink := filepath.Join(NginxSitesEnabled, ServiceVmess+".conf")
	tmpConf := randomTempFile(".nginx", ".conf")
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = sshutil.RunCommand(cleanCtx, client, sshutil.PrivilegedCommand(endpoint.SSHUser, "rm -f "+tmpConf), nil)
	}()
	if _, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, "umask 022 && cat > "+tmpConf), strings.NewReader(confText)); err != nil {
		return false, err
	}
	qAvail := sshutil.ShellQuote(confAvail)
	qLink := sshutil.ShellQuote(confLink)
	qDefault := sshutil.ShellQuote(filepath.Join(NginxSitesEnabled, "default"))
	qDefaultAvail := sshutil.ShellQuote(filepath.Join(NginxSitesAvailable, "default"))
	applyNginx := fmt.Sprintf(`set -e
mkdir -p /var/www/acme-challenge
BAK=""
if [ -f %s ]; then
  BAK=%s.bak
  cp -p %s "$BAK"
fi
HAD_DEFAULT=0
if [ -L %s ] || [ -f %s ]; then
  HAD_DEFAULT=1
fi
mv %s %s
ln -sf %s %s
rm -f %s
if ! nginx -t; then
  if [ -n "$BAK" ] && [ -f "$BAK" ]; then
    mv "$BAK" %s
  else
    rm -f %s %s
  fi
  if [ "$HAD_DEFAULT" = "1" ] && [ -f %s ]; then
    ln -sf %s %s
  fi
  exit 1
fi
rm -f "$BAK"
systemctl enable nginx
{ systemctl reload nginx || systemctl restart nginx; }`,
		qAvail, qAvail, qAvail,
		qDefault, qDefault,
		tmpConf, qAvail, qAvail, qLink, qDefault,
		qAvail, qAvail, qLink,
		qDefaultAvail, qDefaultAvail, qDefault)
	if _, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, applyNginx), nil); err != nil {
		return false, fmt.Errorf("configure nginx failed: %w", err)
	}
	logf.log("Nginx reverse proxy configured for %s", spec.Domain)
	return true, nil
}

func ensureAcmeInstalled(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint, email string, logf Logf) error {
	hasAcme, _ := sshutil.RunTest(ctx, client, sshutil.PrivilegedCommand(endpoint.SSHUser, "/usr/bin/test -x /root/.acme.sh/acme.sh"))
	if hasAcme {
		return nil
	}
	logf.log("Installing acme.sh")
	script := fmt.Sprintf("export HOME=/root DEBIAN_FRONTEND=noninteractive && (command -v socat >/dev/null 2>&1 || (apt-get update -qq && apt-get install -y -qq socat)) && curl -fsSL %s | sh -s email=%s",
		acmeInstallURL, sshutil.ShellQuote(email))
	_, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil)
	return err
}

func issueCertStandalone(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint, email, domain string, logf Logf) error {
	if err := ensureAcmeInstalled(ctx, client, endpoint, email, logf); err != nil {
		return err
	}
	logf.log("Issuing TLS certificate via acme.sh standalone for %s", domain)
	hook := "#!/bin/bash\nsystemctl restart xray@" + ServiceVmess + " >/dev/null 2>&1 || true\nexit 0\n"
	qDom := sshutil.ShellQuote(domain)
	qKey := sshutil.ShellQuote(fmt.Sprintf("%s/%s.key", CertDir, domain))
	qPem := sshutil.ShellQuote(fmt.Sprintf("%s/%s.pem", CertDir, domain))
	script := fmt.Sprintf(`set -e
export HOME=/root
cat > /usr/local/bin/acme_reload_hook.sh <<'HOOKEOF'
%sHOOKEOF
chmod +x /usr/local/bin/acme_reload_hook.sh
/root/.acme.sh/acme.sh --home /root/.acme.sh --issue -d %s --standalone
mkdir -p %s
/root/.acme.sh/acme.sh --home /root/.acme.sh --install-cert -d %s --key-file %s --fullchain-file %s --reloadcmd /usr/local/bin/acme_reload_hook.sh`,
		hook, qDom, CertDir, qDom, qKey, qPem)
	_, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil)
	return err
}

func issueCertNginx(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint, email, domain string, logf Logf) error {
	if err := ensureAcmeInstalled(ctx, client, endpoint, email, logf); err != nil {
		return err
	}
	logf.log("Issuing TLS certificate via acme.sh webroot for %s", domain)
	hook := "#!/bin/bash\nnginx -t >/dev/null 2>&1 || exit 0\nsystemctl reload nginx >/dev/null 2>&1 || systemctl restart nginx >/dev/null 2>&1 || true\nexit 0\n"
	tempConf := fmt.Sprintf("server {\n    listen 80;\n    server_name %s;\n    location /.well-known/acme-challenge/ {\n        root /var/www/acme-challenge;\n    }\n}\n", domain)
	qDom := sshutil.ShellQuote(domain)
	qKey := sshutil.ShellQuote(fmt.Sprintf("%s/%s.key", CertDir, domain))
	qPem := sshutil.ShellQuote(fmt.Sprintf("%s/%s.pem", CertDir, domain))
	script := fmt.Sprintf(`set -e
export HOME=/root
cleanup_acme_temp() {
  rm -f /etc/nginx/sites-available/acme-temp.conf /etc/nginx/sites-enabled/acme-temp.conf
}
trap cleanup_acme_temp EXIT
cat > /usr/local/bin/acme_reload_hook.sh <<'HOOKEOF'
%sHOOKEOF
chmod +x /usr/local/bin/acme_reload_hook.sh
mkdir -p /var/www/acme-challenge
cat > /etc/nginx/sites-available/acme-temp.conf <<'ACMEEOF'
%sACMEEOF
ln -sf /etc/nginx/sites-available/acme-temp.conf /etc/nginx/sites-enabled/acme-temp.conf
rm -f /etc/nginx/sites-enabled/default
nginx -t && systemctl enable --now nginx && { systemctl reload nginx || systemctl restart nginx; }
/root/.acme.sh/acme.sh --home /root/.acme.sh --issue -d %s -w /var/www/acme-challenge
mkdir -p %s
/root/.acme.sh/acme.sh --home /root/.acme.sh --install-cert -d %s --key-file %s --fullchain-file %s --reloadcmd /usr/local/bin/acme_reload_hook.sh`,
		hook, tempConf, qDom, CertDir, qDom, qKey, qPem)
	_, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil)
	return err
}

func writeValidatedXrayConfig(ctx context.Context, client *ssh.Client, endpoint sshutil.Endpoint, targetPath string, content []byte) error {
	tmpPath := randomTempFile(".xray", ".json")
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = sshutil.RunCommand(cleanCtx, client, sshutil.PrivilegedCommand(endpoint.SSHUser, "rm -f "+tmpPath), nil)
	}()
	if _, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, "mkdir -p "+XrayConfigDir+" && umask 077 && cat > "+tmpPath), strings.NewReader(string(content))); err != nil {
		return fmt.Errorf("write temporary xray config: %w", err)
	}
	validateAndMove := fmt.Sprintf("%s run -test -config %s >/dev/null && ([ ! -f %s ] || cp %s %s.bak) && mv %s %s",
		XrayBinaryPath, tmpPath, sshutil.ShellQuote(targetPath), sshutil.ShellQuote(targetPath), sshutil.ShellQuote(targetPath), tmpPath, sshutil.ShellQuote(targetPath))
	if _, err := sshutil.RunCommand(ctx, client, sshutil.PrivilegedShell(endpoint.SSHUser, validateAndMove), nil); err != nil {
		return fmt.Errorf("validate remote xray config failed: %w", err)
	}
	return nil
}

func randomTempFile(prefix, suffix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "/tmp/psw-" + strings.TrimPrefix(prefix, ".") + "-" + hex.EncodeToString(b) + suffix
}

// ParseAPIPortFromListen 从 127.0.0.1:18080 提取端口。
func ParseAPIPortFromListen(listen string) int {
	if match := listenPortPattern.FindStringSubmatch(strings.TrimSpace(listen)); match != nil {
		port, _ := strconv.Atoi(match[1])
		return port
	}
	return 0
}
