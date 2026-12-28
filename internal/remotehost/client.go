package remotehost

import (
	"context"
	"encoding/base64"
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
type SSHClient struct {
	pool *sshPool
}

// NewSSHClient 创建带 SSH 连接复用的远端主机客户端。
func NewSSHClient() *SSHClient {
	return &SSHClient{pool: newSSHPool()}
}

// Close 关闭连接池中复用的 SSH 连接。
func (c SSHClient) Close() error {
	if c.pool != nil {
		c.pool.closeAll()
	}
	return nil
}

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
// 常见更新路径合并为「预检停冲突」与「Nginx/防火墙/Xray校验重启」两次 SSH 会话，显著降低跨境延迟开销。
func (SSHClient) ApplyNode(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, logf Logf) (*ApplyResult, error) {
	if spec.Protocol != ProtocolVmess && spec.Protocol != ProtocolVless {
		return nil, fmt.Errorf("unsupported remote protocol: %s", spec.Protocol)
	}
	if spec.Protocol == ProtocolVmess && spec.Domain == "" {
		return nil, errors.New("domain is required for vmess-websocket")
	}
	configBytes, err := RenderXrayJSON(spec)
	if err != nil {
		return nil, err
	}
	var nginxConf string
	if spec.Protocol == ProtocolVmess && spec.TLSMode != TLSModeXray {
		nginxConf, err = RenderNginxSiteConf(spec.Domain, spec.WSPath, spec.Port, spec.LocalPort)
		if err != nil {
			return nil, err
		}
	}

	logf.log("Connecting to %s@%s", endpoint.SSHUser, endpoint.Address())
	conn, err := sshutil.Connect(ctx, identity, endpoint, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	res := &ApplyResult{
		ServiceName: ServiceNameFor(spec.Protocol),
		ConfigPath:  filepath.Join(XrayConfigDir, ServiceNameFor(spec.Protocol)+".json"),
	}

	preflightOut, _, err := sshutil.RunCommandStdout(ctx, conn.Client, "sh -s", strings.NewReader(buildApplyPreflightScript(spec, endpoint.SSHUser)))
	if err != nil {
		return nil, fmt.Errorf("remote preflight failed: %w", err)
	}
	pre, err := parseApplyPreflightOutput(string(preflightOut))
	if err != nil {
		return nil, err
	}
	res.DisabledTimers = pre.DisabledTimers
	res.StoppedConflicts = pre.StoppedConflicts
	if len(pre.DisabledTimers) > 0 {
		logf.log("Disabled legacy traffic units: %s", strings.Join(pre.DisabledTimers, ", "))
	}
	for _, unit := range pre.StoppedConflicts {
		logf.log("Stopped conflicting service %s", unit)
	}

	if !pre.HasXray {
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
		if spec.TLSMode == TLSModeXray {
			if !pre.HasCert {
				if spec.ACMEEmail == "" {
					return nil, fmt.Errorf("TLS certificate %s/%s.pem is missing; provide acme_email to issue one automatically", CertDir, spec.Domain)
				}
				if err := issueCertStandalone(ctx, conn.Client, endpoint, spec.ACMEEmail, spec.Domain, logf); err != nil {
					return nil, err
				}
			}
		} else {
			if !pre.HasNginx {
				logf.log("Installing nginx on remote host")
				if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, "export DEBIAN_FRONTEND=noninteractive && apt-get update -qq && apt-get install -y -qq nginx"), nil); err != nil {
					return nil, fmt.Errorf("install nginx failed: %w", err)
				}
			}
			if !pre.HasCert {
				if spec.ACMEEmail == "" {
					return nil, fmt.Errorf("TLS certificate %s/%s.pem is missing; provide acme_email to issue one automatically", CertDir, spec.Domain)
				}
				if err := issueCertNginx(ctx, conn.Client, endpoint, spec.ACMEEmail, spec.Domain, logf); err != nil {
					return nil, err
				}
			}
		}
	}

	logf.log("Checking and applying configuration for xray@%s", res.ServiceName)
	commitScript := buildApplyCommitScript(spec, configBytes, nginxConf, res.ConfigPath)
	out, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, commitScript), nil)
	if err != nil {
		return nil, fmt.Errorf("apply remote config failed: %w", err)
	}
	res.RestartedNginx, res.RestartedXray = parseApplyCommitOutput(string(out))
	if !res.RestartedXray && !res.RestartedNginx {
		logf.log("Remote configuration and services are already up to date; no restart needed")
	}
	return res, nil
}

type applyPreflightState struct {
	DisabledTimers   []string
	StoppedConflicts []string
	HasXray          bool
	HasNginx         bool
	HasCert          bool
}

func wrapPrivilegedProbe(sshUser, body string) string {
	var b strings.Builder
	b.WriteString("set +e\n")
	if sshUser != "root" && sshUser != "" {
		b.WriteString(`if ! sudo -n /bin/true 2>/dev/null; then
  echo "__PSW_NO_SUDO__"
  exit 0
fi
echo "__PSW_SUDO_OK__"
exec sudo -n sh -s <<'PSW_PRIV_EOF'
`)
		b.WriteString(body)
		b.WriteString("PSW_PRIV_EOF\n")
	} else {
		b.WriteString("echo \"__PSW_SUDO_OK__\"\n")
		b.WriteString(body)
	}
	return b.String()
}

func buildApplyPreflightScript(spec NodeSpec, sshUser string) string {
	conflictService := ServiceVless
	if spec.Protocol == ProtocolVless {
		conflictService = ServiceVmess
	}
	var body strings.Builder
	fmt.Fprintf(&body, `set -e
for unit in %s; do
  if systemctl is-active --quiet "$unit" || systemctl is-enabled --quiet "$unit"; then
    systemctl disable --now "$unit" >/dev/null 2>&1
    echo "DISABLED_TIMER=${unit}"
  fi
done
for unit in %s xray; do
  if systemctl is-active --quiet "$unit" || systemctl is-enabled --quiet "$unit"; then
    systemctl disable --now "$unit" >/dev/null 2>&1
    echo "STOPPED_CONFLICT=${unit}"
  fi
done
if [ -x %s ]; then
  echo "HAS_XRAY=1"
else
  echo "HAS_XRAY=0"
fi
`, strings.Join(legacyTrafficUnits, " "), sshutil.ShellQuote("xray@"+conflictService), XrayBinaryPath)

	if spec.Protocol == ProtocolVmess {
		certPem := sshutil.ShellQuote(fmt.Sprintf("%s/%s.pem", CertDir, spec.Domain))
		certKey := sshutil.ShellQuote(fmt.Sprintf("%s/%s.key", CertDir, spec.Domain))
		fmt.Fprintf(&body, `if /usr/bin/test -s %s && /usr/bin/test -s %s; then
  echo "HAS_CERT=1"
else
  echo "HAS_CERT=0"
fi
if command -v nginx >/dev/null 2>&1; then
  echo "HAS_NGINX=1"
else
  echo "HAS_NGINX=0"
fi
`, certPem, certKey)
	}
	return wrapPrivilegedProbe(sshUser, body.String())
}

func parseApplyPreflightOutput(raw string) (*applyPreflightState, error) {
	state := &applyPreflightState{
		DisabledTimers:   []string{},
		StoppedConflicts: []string{},
	}
	sudoOK := false
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		if line == "__PSW_NO_SUDO__" {
			return nil, errors.New("SSH user must be root or support passwordless sudo")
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
		case "DISABLED_TIMER":
			if val != "" {
				state.DisabledTimers = append(state.DisabledTimers, val)
			}
		case "STOPPED_CONFLICT":
			if val != "" {
				state.StoppedConflicts = append(state.StoppedConflicts, val)
			}
		case "HAS_XRAY":
			state.HasXray = val == "1"
		case "HAS_NGINX":
			state.HasNginx = val == "1"
		case "HAS_CERT":
			state.HasCert = val == "1"
		}
	}
	if !sudoOK {
		return nil, errors.New("SSH user must be root or support passwordless sudo")
	}
	return state, nil
}

func buildApplyCommitScript(spec NodeSpec, configBytes []byte, nginxConf, targetPath string) string {
	var b strings.Builder
	b.WriteString(`set -e
TMP_XRAY=$(mktemp /tmp/psw-xray.XXXXXX.json)
TMP_NGINX=""
cleanup_apply_tmp() {
  rm -f "$TMP_XRAY" ${TMP_NGINX:+"$TMP_NGINX"}
}
trap cleanup_apply_tmp EXIT
`)
	if nginxConf != "" {
		confAvail := filepath.Join(NginxSitesAvailable, ServiceVmess+".conf")
		confLink := filepath.Join(NginxSitesEnabled, ServiceVmess+".conf")
		qAvail := sshutil.ShellQuote(confAvail)
		qLink := sshutil.ShellQuote(confLink)
		qDefault := sshutil.ShellQuote(filepath.Join(NginxSitesEnabled, "default"))
		qDefaultAvail := sshutil.ShellQuote(filepath.Join(NginxSitesAvailable, "default"))
		b.WriteString(fmt.Sprintf(`TMP_NGINX=$(mktemp /tmp/psw-nginx.XXXXXX.conf)
chmod 644 "$TMP_NGINX"
base64 -d > "$TMP_NGINX" <<'PSW_NGINX_B64'
%s
PSW_NGINX_B64
mkdir -p /var/www/acme-challenge
NGINX_CHANGED=0
if [ ! -f %s ] || ! cmp -s "$TMP_NGINX" %s || [ ! -L %s ] || [ "$(readlink %s 2>/dev/null || true)" != %s ] || [ -e %s ] || [ -L %s ]; then
  NGINX_CHANGED=1
fi
if [ "$NGINX_CHANGED" = "1" ]; then
  BAK=""
  if [ -f %s ]; then
    BAK=%s.bak
    cp -p %s "$BAK"
  fi
  HAD_DEFAULT=0
  if [ -L %s ] || [ -f %s ]; then
    HAD_DEFAULT=1
  fi
  mv "$TMP_NGINX" %s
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
  systemctl is-enabled --quiet nginx || systemctl enable nginx >/dev/null 2>&1
  { systemctl reload nginx || systemctl restart nginx; }
  echo "RESTARTED_NGINX=1"
else
  systemctl is-enabled --quiet nginx || systemctl enable nginx >/dev/null 2>&1
  if ! systemctl is-active --quiet nginx; then
    systemctl start nginx
    echo "RESTARTED_NGINX=1"
  else
    echo "RESTARTED_NGINX=0"
  fi
fi
`,
			base64.StdEncoding.EncodeToString([]byte(nginxConf)),
			qAvail, qAvail, qLink, qLink, qAvail, qDefault, qDefault,
			qAvail, qAvail, qAvail,
			qDefault, qDefault,
			qAvail, qAvail, qLink, qDefault,
			qAvail, qAvail, qLink,
			qDefaultAvail, qDefaultAvail, qDefault))
	}

	port := spec.Port
	if port <= 0 {
		port = 443
	}
	allow80 := ""
	if spec.Protocol == ProtocolVmess {
		allow80 = "ufw allow 80/tcp >/dev/null 2>&1 || true\n  "
	}
	serviceUnit := "xray@" + ServiceNameFor(spec.Protocol)
	qTarget := sshutil.ShellQuote(targetPath)
	qUnit := sshutil.ShellQuote(serviceUnit)
	b.WriteString(fmt.Sprintf(`if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
  SSHD_PORT=$(lsof -i -P -n 2>/dev/null | awk '/sshd.*LISTEN/{print $9}' | head -n1 | grep -oE '[0-9]+$' || true)
  [ -n "$SSHD_PORT" ] && ufw allow "$SSHD_PORT/tcp" >/dev/null 2>&1 || true
  %sufw allow %d/tcp >/dev/null 2>&1 || true
fi
if command -v sysctl >/dev/null 2>&1 && [ ! -f /etc/sysctl.d/99-init-bbr.conf ]; then
  mkdir -p /etc/sysctl.d
  printf "net.core.default_qdisc=fq\nnet.ipv4.tcp_congestion_control=bbr\n" > /etc/sysctl.d/99-init-bbr.conf
  sysctl --system >/dev/null 2>&1 || true
fi
mkdir -p %s
chmod 600 "$TMP_XRAY"
base64 -d > "$TMP_XRAY" <<'PSW_XRAY_B64'
%s
PSW_XRAY_B64
%s run -test -config "$TMP_XRAY" >/dev/null
XRAY_CHANGED=0
if [ ! -f %s ] || ! cmp -s "$TMP_XRAY" %s; then
  XRAY_CHANGED=1
fi
if [ "$XRAY_CHANGED" = "1" ]; then
  [ ! -f %s ] || cp -p %s %s.bak
  mv "$TMP_XRAY" %s
  if ! systemctl is-enabled --quiet %s; then
    systemctl daemon-reload
    systemctl enable %s
  fi
  systemctl restart %s
  echo "RESTARTED_XRAY=1"
else
  if ! systemctl is-enabled --quiet %s; then
    systemctl daemon-reload
    systemctl enable %s
  fi
  if ! systemctl is-active --quiet %s; then
    systemctl start %s
    echo "RESTARTED_XRAY=1"
  else
    echo "RESTARTED_XRAY=0"
  fi
fi
`,
		allow80, port,
		XrayConfigDir,
		base64.StdEncoding.EncodeToString(configBytes),
		XrayBinaryPath,
		qTarget, qTarget,
		qTarget, qTarget, qTarget, qTarget,
		qUnit, qUnit, qUnit,
		qUnit, qUnit, qUnit, qUnit))
	return b.String()
}

func parseApplyCommitOutput(raw string) (restartedNginx, restartedXray bool) {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "RESTARTED_NGINX":
			restartedNginx = val == "1"
		case "RESTARTED_XRAY":
			restartedXray = val == "1"
		}
	}
	return restartedNginx, restartedXray
}

// AddClient 通过 HandlerService 热添加单个客户端，并同步持久化到远端 JSON 配置文件（单次 SSH 会话完成校验、落盘与热添加）。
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
	qTarget := sshutil.ShellQuote(configPath)
	script := fmt.Sprintf(`set -e
TMP_XRAY=$(mktemp /tmp/psw-xray.XXXXXX.json)
TMP_PATCH=$(mktemp /tmp/psw-adu.XXXXXX.json)
trap 'rm -f "$TMP_XRAY" "$TMP_PATCH"' EXIT
mkdir -p %s
chmod 600 "$TMP_XRAY" "$TMP_PATCH"
base64 -d > "$TMP_XRAY" <<'PSW_XRAY_B64'
%s
PSW_XRAY_B64
%s run -test -config "$TMP_XRAY" >/dev/null
if [ ! -f %s ] || ! cmp -s "$TMP_XRAY" %s; then
  [ ! -f %s ] || cp -p %s %s.bak
  mv "$TMP_XRAY" %s
fi
base64 -d > "$TMP_PATCH" <<'PSW_PATCH_B64'
%s
PSW_PATCH_B64
if ! %s api adu --server=127.0.0.1:%d --timeout=3 "$TMP_PATCH" >/dev/null 2>&1; then
  systemctl restart xray@%s
fi
`,
		XrayConfigDir,
		base64.StdEncoding.EncodeToString(configBytes),
		XrayBinaryPath,
		qTarget, qTarget,
		qTarget, qTarget, qTarget, qTarget,
		base64.StdEncoding.EncodeToString(patchBytes),
		XrayBinaryPath, spec.EffectiveAPIPort(), serviceName)

	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil); err != nil {
		return fmt.Errorf("sync client %s failed: %w", client.Email, err)
	}
	return nil
}

// RemoveClient 通过 HandlerService 热移除单个客户端，并同步持久化到远端 JSON 配置文件（单次 SSH 会话完成校验、落盘与热移除）。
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
	qTarget := sshutil.ShellQuote(configPath)
	script := fmt.Sprintf(`set -e
TMP_XRAY=$(mktemp /tmp/psw-xray.XXXXXX.json)
trap 'rm -f "$TMP_XRAY"' EXIT
mkdir -p %s
chmod 600 "$TMP_XRAY"
base64 -d > "$TMP_XRAY" <<'PSW_XRAY_B64'
%s
PSW_XRAY_B64
%s run -test -config "$TMP_XRAY" >/dev/null
if [ ! -f %s ] || ! cmp -s "$TMP_XRAY" %s; then
  [ ! -f %s ] || cp -p %s %s.bak
  mv "$TMP_XRAY" %s
fi
if ! %s api rmu --server=127.0.0.1:%d --timeout=3 -tag=%s %s >/dev/null 2>&1; then
  systemctl restart xray@%s
fi
`,
		XrayConfigDir,
		base64.StdEncoding.EncodeToString(configBytes),
		XrayBinaryPath,
		qTarget, qTarget,
		qTarget, qTarget, qTarget, qTarget,
		XrayBinaryPath, spec.EffectiveAPIPort(), sshutil.ShellQuote(spec.EffectiveTag()), sshutil.ShellQuote(email),
		serviceName)

	if _, err := sshutil.RunCommand(ctx, conn.Client, sshutil.PrivilegedShell(endpoint.SSHUser, script), nil); err != nil {
		return fmt.Errorf("remove client %s failed: %w", email, err)
	}
	return nil
}

// QueryStats 通过 SSH 执行远端 xray api statsquery -reset=true 并解析计数。
func (c SSHClient) QueryStats(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, apiPort int) ([]xrayapi.Stat, error) {
	if apiPort <= 0 {
		apiPort = DefaultAPIPort
	}
	if c.pool != nil {
		return c.pool.queryStats(ctx, identity, endpoint, apiPort)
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

// ParseAPIPortFromListen 从 127.0.0.1:18080 提取端口。
func ParseAPIPortFromListen(listen string) int {
	if match := listenPortPattern.FindStringSubmatch(strings.TrimSpace(listen)); match != nil {
		port, _ := strconv.Atoi(match[1])
		return port
	}
	return 0
}
