package remotehost

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
)

var nginxSafeWSPath = regexp.MustCompile(`^/[A-Za-z0-9._~:@!()*+,=%/-]+$`)

// ValidNginxWSPath 检查 WS 路径是否安全（不含空白、分号、花括号、$ 等可能注入 Nginx 指令的字符）。
func ValidNginxWSPath(path string) bool {
	return nginxSafeWSPath.MatchString(path)
}

type xrayConfigDoc struct {
	Log       xrayLog       `json:"log"`
	Routing   xrayRouting   `json:"routing"`
	Inbounds  []any         `json:"inbounds"`
	Outbounds []any         `json:"outbounds"`
	API       xrayAPI       `json:"api"`
	Stats     struct{}      `json:"stats"`
	Policy    xrayPolicy    `json:"policy"`
}

type xrayLog struct {
	LogLevel string `json:"loglevel"`
}

type xrayRouting struct {
	DomainStrategy string            `json:"domainStrategy"`
	Rules          []xrayRoutingRule `json:"rules"`
}

type xrayRoutingRule struct {
	Type        string   `json:"type"`
	Domain      []string `json:"domain,omitempty"`
	IP          []string `json:"ip,omitempty"`
	OutboundTag string   `json:"outboundTag"`
}

type xrayAPI struct {
	Tag      string   `json:"tag"`
	Listen   string   `json:"listen"`
	Services []string `json:"services"`
}

type xrayPolicy struct {
	Levels map[string]xrayPolicyLevel `json:"levels"`
	System xrayPolicySystem           `json:"system"`
}

type xrayPolicyLevel struct {
	Handshake         int  `json:"handshake"`
	ConnIdle          int  `json:"connIdle"`
	StatsUserUplink   bool `json:"statsUserUplink"`
	StatsUserDownlink bool `json:"statsUserDownlink"`
	StatsUserOnline   bool `json:"statsUserOnline"`
}

type xrayPolicySystem struct {
	StatsInboundUplink    bool `json:"statsInboundUplink"`
	StatsInboundDownlink  bool `json:"statsInboundDownlink"`
	StatsOutboundUplink   bool `json:"statsOutboundUplink"`
	StatsOutboundDownlink bool `json:"statsOutboundDownlink"`
}

// RenderXrayJSON 生成远端 Xray 实例的完整配置文件，包含 HandlerService、StatsService 与入站 tag。
func RenderXrayJSON(spec NodeSpec) ([]byte, error) {
	primary, err := buildPrimaryInbound(spec, spec.Clients)
	if err != nil {
		return nil, err
	}
	inbounds := make([]any, 0, 1+len(spec.PreservedInbounds))
	inbounds = append(inbounds, primary)
	for _, raw := range spec.PreservedInbounds {
		if len(raw) > 0 {
			inbounds = append(inbounds, json.RawMessage(raw))
		}
	}
	logLevel := spec.LogLevel
	if logLevel == "" {
		logLevel = DefaultLogLevel
	}
	doc := xrayConfigDoc{
		Log: xrayLog{LogLevel: logLevel},
		Routing: xrayRouting{
			DomainStrategy: "IPIfNonMatch",
			Rules: []xrayRoutingRule{
				{Type: "field", Domain: []string{"geosite:category-ads-all"}, OutboundTag: "block"},
				{Type: "field", IP: []string{"geoip:cn"}, OutboundTag: "block"},
			},
		},
		Inbounds: inbounds,
		Outbounds: []any{
			map[string]any{"protocol": "freedom", "tag": "direct"},
			map[string]any{"protocol": "blackhole", "tag": "block"},
		},
		API: xrayAPI{
			Tag:      "api",
			Listen:   fmt.Sprintf("127.0.0.1:%d", spec.EffectiveAPIPort()),
			Services: []string{"HandlerService", "StatsService"},
		},
		Policy: xrayPolicy{
			Levels: map[string]xrayPolicyLevel{
				"0": {
					Handshake:         3,
					ConnIdle:          180,
					StatsUserUplink:   true,
					StatsUserDownlink: true,
					StatsUserOnline:   true,
				},
			},
			System: xrayPolicySystem{
				StatsInboundUplink:    true,
				StatsInboundDownlink:  true,
				StatsOutboundUplink:   true,
				StatsOutboundDownlink: true,
			},
		},
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// RenderAddUserPatch 生成供 xray api adu 使用的单客户端 JSON 片段。
func RenderAddUserPatch(spec NodeSpec, client ClientEntry) ([]byte, error) {
	primary, err := buildPrimaryInbound(spec, []ClientEntry{client})
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(map[string]any{"inbounds": []any{primary}}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func buildPrimaryInbound(spec NodeSpec, clients []ClientEntry) (map[string]any, error) {
	tag := spec.EffectiveTag()
	switch spec.Protocol {
	case ProtocolVmess:
		wsPath := spec.WSPath
		if wsPath == "" {
			wsPath = DefaultWSPath
		}
		if spec.Domain == "" {
			return nil, fmt.Errorf("domain is required for vmess-websocket")
		}
		vmessClients := make([]map[string]any, 0, len(clients))
		for _, c := range clients {
			vmessClients = append(vmessClients, map[string]any{
				"email":   c.Email,
				"id":      c.UUID,
				"alterId": 0,
			})
		}
		wsSettings := map[string]any{
			"path": wsPath,
			"headers": map[string]string{
				"Host": spec.Domain,
			},
		}
		listen := "127.0.0.1"
		port := spec.LocalPort
		if port <= 0 {
			port = DefaultVmessLocal
		}
		stream := map[string]any{
			"network":    "ws",
			"wsSettings": wsSettings,
		}
		if spec.TLSMode == TLSModeXray {
			listen = "0.0.0.0"
			port = spec.Port
			if port <= 0 {
				port = 443
			}
			stream["security"] = "tls"
			stream["tlsSettings"] = map[string]any{
				"certificates": []map[string]string{
					{
						"certificateFile": fmt.Sprintf("%s/%s.pem", CertDir, spec.Domain),
						"keyFile":         fmt.Sprintf("%s/%s.key", CertDir, spec.Domain),
					},
				},
			}
		}
		return map[string]any{
			"tag":      tag,
			"listen":   listen,
			"port":     port,
			"protocol": "vmess",
			"settings": map[string]any{
				"clients": vmessClients,
			},
			"streamSettings": stream,
			"sniffing": map[string]any{
				"enabled":      true,
				"destOverride": []string{"http", "tls"},
			},
		}, nil

	case ProtocolVless:
		if spec.RealityPrivateKey == "" || spec.RealityPublicKey == "" {
			return nil, fmt.Errorf("reality keypair is required for vless-reality")
		}
		dest := spec.RealityDest
		if dest == "" {
			dest = DefaultRealityDest
		}
		serverNames := spec.RealityServerNames
		if len(serverNames) == 0 {
			serverNames = []string{DefaultRealitySNI}
		}
		shortIDs := spec.RealityShortIDs
		if len(shortIDs) == 0 {
			return nil, fmt.Errorf("reality short_ids is required for vless-reality")
		}
		flow := spec.Flow
		if flow == "" {
			flow = DefaultVlessFlow
		}
		vlessClients := make([]map[string]any, 0, len(clients))
		for _, c := range clients {
			cFlow := c.Flow
			if cFlow == "" {
				cFlow = flow
			}
			vlessClients = append(vlessClients, map[string]any{
				"id":    c.UUID,
				"flow":  cFlow,
				"email": c.Email,
			})
		}
		listen := "::"
		stream := map[string]any{
			"network":  "tcp",
			"security": "reality",
			"realitySettings": map[string]any{
				"show":         false,
				"dest":         dest,
				"xver":         0,
				"serverNames":  append([]string(nil), serverNames...),
				"privateKey":   spec.RealityPrivateKey,
				"publicKey":    spec.RealityPublicKey,
				"minClientVer": "",
				"maxClientVer": "",
				"maxTimeDiff":  0,
				"shortIds":     append([]string(nil), shortIDs...),
			},
		}
		switch spec.ListenMode {
		case ListenModeIPv6:
			listen = "::"
			stream["sockopt"] = map[string]any{"v6only": true}
		case ListenModeIPv4:
			listen = "0.0.0.0"
		case ListenModeDual, "":
			listen = "::"
		}
		port := spec.Port
		if port <= 0 {
			port = 443
		}
		return map[string]any{
			"tag":      tag,
			"listen":   listen,
			"port":     port,
			"protocol": "vless",
			"settings": map[string]any{
				"clients":    vlessClients,
				"decryption": "none",
			},
			"streamSettings": stream,
			"sniffing": map[string]any{
				"enabled":      true,
				"destOverride": []string{"http", "tls"},
			},
		}, nil

	default:
		return nil, fmt.Errorf("unsupported remote node protocol: %s", spec.Protocol)
	}
}

// RenderNginxSiteConf 生成 vmess-websocket 的 Nginx 反代配置（与 vmessWebsocket.sh 保持一致）。
func RenderNginxSiteConf(domain, wsPath string, port, localPort int) (string, error) {
	if wsPath == "" {
		wsPath = DefaultWSPath
	}
	if !ValidNginxWSPath(wsPath) {
		return "", fmt.Errorf("invalid nginx ws_path: %q", wsPath)
	}
	if port <= 0 {
		port = 443
	}
	if localPort <= 0 {
		localPort = DefaultVmessLocal
	}
	return fmt.Sprintf(`server {
    listen 80;
    server_name %s;

    # ACME challenge
    location /.well-known/acme-challenge/ {
        root /var/www/acme-challenge;
    }

    # 其余请求重定向到HTTPS
    location / {
        return 301 https://$host$request_uri;
    }
}

server {
    listen %d ssl http2;
    server_name %s;

    ssl_certificate     %s/%s.pem;
    ssl_certificate_key %s/%s.key;

    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305;
    ssl_prefer_server_ciphers on;
    ssl_session_cache shared:SSL:10m;
    ssl_session_timeout 10m;

    # websocket反代到xray
    location %s {
        proxy_redirect off;
        proxy_pass http://127.0.0.1:%d;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        proxy_connect_timeout 60s;
        proxy_read_timeout 86400s;
        proxy_send_timeout 60s;
    }

    # 默认返回一个伪装页面
    location / {
        default_type text/html;
        return 200 '<!DOCTYPE html><html><head><title>Welcome</title></head><body><h1>It works!</h1></body></html>';
    }
}
`, domain, port, domain, CertDir, domain, CertDir, domain, wsPath, localPort), nil
}

var listenPortPattern = regexp.MustCompile(`^[^:]*:(\d+)$`)

// ParseRemoteXrayConfig 解析远端 /usr/local/etc/xray/<name>.json，识别主节点与未纳管的附加 inbound。
func ParseRemoteXrayConfig(name, configPath string, data []byte, active, enabled, nginxActive bool) (*DiscoveredInstance, error) {
	var raw struct {
		API *struct {
			Tag      string   `json:"tag"`
			Listen   string   `json:"listen"`
			Services []string `json:"services"`
		} `json:"api"`
		Stats    any               `json:"stats"`
		Policy   any               `json:"policy"`
		Inbounds []json.RawMessage `json:"inbounds"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	inst := &DiscoveredInstance{
		Name:         name,
		ConfigPath:   configPath,
		Active:       active,
		Enabled:      enabled,
		StatsEnabled: raw.Stats != nil,
		PolicyEnabled: raw.Policy != nil,
		Clients:      []ClientEntry{},
	}
	if raw.API != nil {
		for _, svc := range raw.API.Services {
			switch svc {
			case "HandlerService":
				inst.HasHandlerService = true
			case "StatsService":
				inst.HasStatsService = true
			}
		}
		if match := listenPortPattern.FindStringSubmatch(raw.API.Listen); match != nil {
			inst.APIPort, _ = strconv.Atoi(match[1])
		}
	}

	primaryFound := false
	for _, ibRaw := range raw.Inbounds {
		var ib struct {
			Tag      string `json:"tag"`
			Listen   string `json:"listen"`
			Port     int    `json:"port"`
			Protocol string `json:"protocol"`
			Settings struct {
				Clients []struct {
					ID      string `json:"id"`
					Email   string `json:"email"`
					Flow    string `json:"flow"`
					AlterID int    `json:"alterId"`
				} `json:"clients"`
			} `json:"settings"`
			StreamSettings *struct {
				Network         string `json:"network"`
				Security        string `json:"security"`
				Sockopt         *struct {
					V6Only bool `json:"v6only"`
				} `json:"sockopt"`
				WSSettings *struct {
					Path    string            `json:"path"`
					Headers map[string]string `json:"headers"`
				} `json:"wsSettings"`
				RealitySettings *struct {
					Dest        string   `json:"dest"`
					ServerNames []string `json:"serverNames"`
					PrivateKey  string   `json:"privateKey"`
					PublicKey   string   `json:"publicKey"`
					ShortIDs    []string `json:"shortIds"`
				} `json:"realitySettings"`
			} `json:"streamSettings"`
		}
		if err := json.Unmarshal(ibRaw, &ib); err != nil {
			inst.PreservedInbounds = append(inst.PreservedInbounds, ibRaw)
			continue
		}
		if !primaryFound && (ib.Protocol == ProtocolVmess || ib.Protocol == ProtocolVless) {
			primaryFound = true
			inst.Protocol = ib.Protocol
			inst.Listen = ib.Listen
			inst.Port = ib.Port
			inst.InboundTag = ib.Tag
			for _, c := range ib.Settings.Clients {
				inst.Clients = append(inst.Clients, ClientEntry{
					UUID:    c.ID,
					Email:   c.Email,
					Flow:    c.Flow,
					AlterID: c.AlterID,
				})
			}
			if ib.Protocol == ProtocolVmess && ib.StreamSettings != nil {
				if ib.StreamSettings.WSSettings != nil {
					inst.WSPath = ib.StreamSettings.WSSettings.Path
					if host := ib.StreamSettings.WSSettings.Headers["Host"]; host != "" {
						inst.Domain = host
					}
				}
				if ib.StreamSettings.Security == "tls" {
					inst.TLSMode = TLSModeXray
				} else if ib.Listen == "127.0.0.1" || nginxActive {
					inst.TLSMode = TLSModeNginx
					inst.LocalPort = ib.Port
					inst.Port = 443
				}
			}
			if ib.Protocol == ProtocolVless && ib.StreamSettings != nil {
				if ib.StreamSettings.Sockopt != nil && ib.StreamSettings.Sockopt.V6Only {
					inst.ListenMode = ListenModeIPv6
				} else if ib.Listen == "0.0.0.0" {
					inst.ListenMode = ListenModeIPv4
				} else {
					inst.ListenMode = ListenModeDual
				}
				if len(ib.Settings.Clients) > 0 && ib.Settings.Clients[0].Flow != "" {
					inst.Flow = ib.Settings.Clients[0].Flow
				} else {
					inst.Flow = DefaultVlessFlow
				}
				if ib.StreamSettings.RealitySettings != nil {
					rs := ib.StreamSettings.RealitySettings
					inst.RealityDest = rs.Dest
					inst.RealityServerNames = append([]string(nil), rs.ServerNames...)
					inst.RealityPrivateKey = rs.PrivateKey
					inst.RealityPublicKey = rs.PublicKey
					inst.RealityShortIDs = append([]string(nil), rs.ShortIDs...)
				}
			}
			continue
		}
		inst.PreservedInbounds = append(inst.PreservedInbounds, ibRaw)
	}
	if !primaryFound {
		return nil, nil
	}
	return inst, nil
}
