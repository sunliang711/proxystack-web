// Package remotehost 管理通过 SSH 连接的远端 Xray 主机：探测、初始化、节点配置、Client 热更新与流量采集。
package remotehost

import (
	"context"
	"encoding/json"

	"proxystack-web/internal/sshutil"
	"proxystack-web/internal/xrayapi"
)

const (
	ProtocolVmess = "vmess"
	ProtocolVless = "vless"

	ServiceVmess = "vmess-websocket"
	ServiceVless = "vless-reality"

	TLSModeNginx = "nginx"
	TLSModeXray  = "xray"

	ListenModeDual = "dual"
	ListenModeIPv4 = "ipv4"
	ListenModeIPv6 = "ipv6"

	DefaultAPIPort       = 18080
	DefaultWSPath        = "/vmess-websocket"
	DefaultVmessLocal    = 10086
	DefaultRealityDest   = "www.microsoft.com:443"
	DefaultRealitySNI    = "www.microsoft.com"
	DefaultFingerprint   = "chrome"
	DefaultVlessFlow     = "xtls-rprx-vision"
	DefaultLogLevel      = "warning"
	XrayConfigDir        = "/usr/local/etc/xray"
	XrayBinaryPath       = "/usr/local/bin/xray"
	CertDir              = "/root/certs"
	NginxSitesAvailable  = "/etc/nginx/sites-available"
	NginxSitesEnabled    = "/etc/nginx/sites-enabled"
)

// ServiceNameFor 返回协议对应的远端 systemd 实例名。
func ServiceNameFor(protocol string) string {
	if protocol == ProtocolVless {
		return ServiceVless
	}
	return ServiceVmess
}

// Logf 接收远端部署或配置应用的进度日志。
type Logf func(format string, args ...any)

func (l Logf) log(format string, args ...any) {
	if l != nil {
		l(format, args...)
	}
}

// ClientEntry 表示远端 Xray 入站配置中的单个客户端条目。
type ClientEntry struct {
	UUID    string `json:"uuid"`
	Email   string `json:"email"`
	Flow    string `json:"flow,omitempty"`
	AlterID int    `json:"alter_id,omitempty"`
}

// NodeSpec 是远端主机的完整期望节点与客户端配置。
type NodeSpec struct {
	Protocol           string
	InboundTag         string
	Server             string
	Port               int
	APIPort            int
	LogLevel           string
	TLSMode            string
	Domain             string
	ACMEEmail          string
	WSPath             string
	LocalPort          int
	ListenMode         string
	Flow               string
	RealityDest        string
	RealityServerNames []string
	RealityPrivateKey  string
	RealityPublicKey   string
	RealityShortIDs    []string
	RealityFingerprint string
	Clients            []ClientEntry
	PreservedInbounds  []json.RawMessage
}

// EffectiveTag 返回主入站使用的 tag。
func (s NodeSpec) EffectiveTag() string {
	if s.InboundTag != "" {
		return s.InboundTag
	}
	return ServiceNameFor(s.Protocol)
}

// EffectiveAPIPort 返回远端 Xray API 监听端口。
func (s NodeSpec) EffectiveAPIPort() int {
	if s.APIPort > 0 {
		return s.APIPort
	}
	return DefaultAPIPort
}

// DiscoveredInstance 表示在远端主机 /usr/local/etc/xray/*.json 发现的单个 Xray 实例。
type DiscoveredInstance struct {
	Name               string            `json:"name"`
	ConfigPath         string            `json:"config_path"`
	Active             bool              `json:"active"`
	Enabled            bool              `json:"enabled"`
	Protocol           string            `json:"protocol"`
	Listen             string            `json:"listen"`
	Port               int               `json:"port"`
	InboundTag         string            `json:"inbound_tag"`
	APIPort            int               `json:"api_port"`
	HasHandlerService  bool              `json:"has_handler_service"`
	HasStatsService    bool              `json:"has_stats_service"`
	StatsEnabled       bool              `json:"stats_enabled"`
	PolicyEnabled      bool              `json:"policy_enabled"`
	TLSMode            string            `json:"tls_mode,omitempty"`
	Domain             string            `json:"domain,omitempty"`
	WSPath             string            `json:"ws_path,omitempty"`
	LocalPort          int               `json:"local_port,omitempty"`
	ListenMode         string            `json:"listen_mode,omitempty"`
	Flow               string            `json:"flow,omitempty"`
	RealityDest        string            `json:"reality_dest,omitempty"`
	RealityServerNames []string          `json:"reality_server_names,omitempty"`
	RealityPrivateKey  string            `json:"reality_private_key,omitempty"`
	RealityPublicKey   string            `json:"reality_public_key,omitempty"`
	RealityShortIDs    []string          `json:"reality_short_ids,omitempty"`
	Clients            []ClientEntry     `json:"clients"`
	PreservedInbounds  []json.RawMessage `json:"preserved_inbounds,omitempty"`
}

// InspectResult 是对远端主机 SSH 探测与现状扫描的结果。
type InspectResult struct {
	Stages              []sshutil.Stage      `json:"stages"`
	OS                  string               `json:"os"`
	Arch                string               `json:"arch"`
	Sudo                bool                 `json:"sudo"`
	PublicIPv4          string               `json:"public_ipv4,omitempty"`
	XrayInstalled       bool                 `json:"xray_installed"`
	XrayVersion         string               `json:"xray_version,omitempty"`
	NginxInstalled      bool                 `json:"nginx_installed"`
	NginxActive         bool                 `json:"nginx_active"`
	LegacyTrafficTimers []string             `json:"legacy_traffic_timers"`
	Instances           []DiscoveredInstance `json:"instances"`
}

// ApplyResult 是向远端主机下发配置并重启服务的结果。
type ApplyResult struct {
	ServiceName           string   `json:"service_name"`
	ConfigPath            string   `json:"config_path"`
	DisabledTimers        []string `json:"disabled_timers,omitempty"`
	StoppedConflicts      []string `json:"stopped_conflicts,omitempty"`
	RestartedNginx        bool     `json:"restarted_nginx,omitempty"`
	RestartedXray         bool     `json:"restarted_xray,omitempty"`
}

// Client 抽象远端主机操作，测试时可替换为内存假实现。
type Client interface {
	Inspect(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) (*InspectResult, error)
	DisableLegacyTrafficTimers(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint) ([]string, error)
	ApplyNode(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, logf Logf) (*ApplyResult, error)
	AddClient(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, client ClientEntry) error
	RemoveClient(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, email string) error
	QueryStats(ctx context.Context, identity sshutil.Identity, endpoint sshutil.Endpoint, apiPort int) ([]xrayapi.Stat, error)
}
