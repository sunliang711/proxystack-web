package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"proxystack-web/internal/audit"
	"proxystack-web/internal/configdoc"
	"proxystack-web/internal/domain"
	"proxystack-web/internal/remotehost"
	"proxystack-web/internal/sshutil"
	"proxystack-web/internal/store/dbq"
)

const (
	ActionRemoteHost       = "remote_host.config"
	ActionRemoteHostInspect = "remote_host.inspect"
	ActionRemoteHostApply  = "remote_host.apply"
	ActionRemoteHostClient = "remote_host.client"

	remoteApplyTimeout = 10 * time.Minute
)

// RemoteHostView 返回前端展示的远端主机配置与运行状态（私钥已脱敏）。
type RemoteHostView struct {
	configdoc.RemoteHost
	ServiceName         string                    `json:"service_name"`
	Pending             bool                      `json:"pending"`
	Applying            bool                      `json:"applying"`
	LastInspectAt       time.Time                 `json:"last_inspect_at"`
	LastInspectError    string                    `json:"last_inspect_error"`
	LastInspect         *remotehost.InspectResult `json:"last_inspect,omitempty"`
	LastApplyAt         time.Time                 `json:"last_apply_at"`
	LastApplyError      string                    `json:"last_apply_error"`
	AuthorizedKeysEntry string                    `json:"authorized_keys_entry,omitempty"`
}

// RemoteHostClientConfig 返回单个独立客户端的常用连接配置片段。
type RemoteHostClientConfig struct {
	Email        string `json:"email"`
	Protocol     string `json:"protocol"`
	ClashYAML    string `json:"clash_yaml"`
	Shadowrocket string `json:"shadowrocket"`
	ShareURI     string `json:"share_uri"`
}

// ProbeSSHHostKey 探测目标 SSH 主机的 Host Key 公钥和 SHA256 指纹。
func (s *Service) ProbeSSHHostKey(ctx context.Context, host string, port int) (*sshutil.HostKeyProbeResult, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, &FieldError{Field: "ssh_host", Message: "is required"}
	}
	if port == 0 {
		port = defaultSSHPort
	}
	if port < 1 || port > 65535 {
		return nil, &FieldError{Field: "ssh_port", Message: "must be between 1 and 65535"}
	}
	res, err := sshutil.ProbeHostKey(ctx, host, port)
	if err != nil {
		return nil, &RemoteError{Message: err.Error()}
	}
	return res, nil
}

// PanelSSHIdentity 返回全系统共用的面板 SSH 公钥与指纹。
func (s *Service) PanelSSHIdentity(ctx context.Context) (*SSHPublishIdentityView, error) {
	return s.SSHPublishIdentity(ctx)
}

// GeneratePanelSSHIdentity 生成全系统共用的面板 SSH Ed25519 密钥（若已存在则直接返回）。
func (s *Service) GeneratePanelSSHIdentity(ctx context.Context, actor Actor) (*SSHPublishIdentityView, error) {
	return s.GenerateSSHPublishIdentity(ctx, actor)
}

func (s *Service) loadPanelSSHSeed(ctx context.Context) ([]byte, error) {
	var state sshIdentityState
	err := s.Store.InTx(ctx, func(q *dbq.Queries) (err error) {
		state, err = s.loadSSHIdentity(ctx, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(state.Seed) == 0 {
		return nil, errors.New("panel SSH key is not configured; generate it first")
	}
	return state.Seed, nil
}

func remoteEndpoint(host configdoc.RemoteHost) sshutil.Endpoint {
	return sshutil.Endpoint{
		SSHHost:            host.SSHHost,
		SSHPort:            host.SSHPort,
		SSHUser:            host.SSHUser,
		HostKeyAlgorithm:   host.HostKeyAlgorithm,
		HostKeyFingerprint: host.HostKeyFingerprint,
	}
}

func remoteNodeSpecHash(host configdoc.RemoteHost) string {
	type hashPayload struct {
		Enabled            bool                   `json:"enabled"`
		Protocol           string                 `json:"protocol"`
		InboundTag         string                 `json:"inbound_tag"`
		Server             string                 `json:"server"`
		Port               int                    `json:"port"`
		APIPort            int                    `json:"api_port"`
		LogLevel           string                 `json:"log_level"`
		TLSMode            string                 `json:"tls_mode"`
		Domain             string                 `json:"domain"`
		ACMEEmail          string                 `json:"acme_email"`
		WSPath             string                 `json:"ws_path"`
		LocalPort          int                    `json:"local_port"`
		ListenMode         string                 `json:"listen_mode"`
		Flow               string                 `json:"flow"`
		RealityDest        string                 `json:"reality_dest"`
		RealityServerNames []string               `json:"reality_server_names"`
		RealityPrivateKey  string                 `json:"reality_private_key"`
		RealityPublicKey   string                 `json:"reality_public_key"`
		RealityShortIDs    []string               `json:"reality_short_ids"`
		PreservedInbounds  []configdoc.RawMapping `json:"preserved_inbounds"`
	}
	raw, _ := json.Marshal(hashPayload{
		Enabled: host.Enabled, Protocol: host.Protocol, InboundTag: host.InboundTag,
		Server: host.Server, Port: host.Port, APIPort: host.APIPort, LogLevel: host.LogLevel,
		TLSMode: host.TLSMode, Domain: host.Domain, ACMEEmail: host.ACMEEmail, WSPath: host.WSPath, LocalPort: host.LocalPort,
		ListenMode: host.ListenMode, Flow: host.Flow, RealityDest: host.RealityDest,
		RealityServerNames: host.RealityServerNames, RealityPrivateKey: host.RealityPrivateKey,
		RealityPublicKey: host.RealityPublicKey, RealityShortIDs: host.RealityShortIDs,
		PreservedInbounds: host.PreservedInbounds,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func buildRemoteNodeSpec(doc *configdoc.Document, host configdoc.RemoteHost, disabled domain.DisabledUserSet) (remotehost.NodeSpec, error) {
	preserved := make([]json.RawMessage, 0, len(host.PreservedInbounds))
	for _, mapping := range host.PreservedInbounds {
		if mapping.IsZero() {
			continue
		}
		raw, err := mapping.MarshalJSON()
		if err != nil {
			return remotehost.NodeSpec{}, err
		}
		preserved = append(preserved, raw)
	}
	clients := make([]remotehost.ClientEntry, 0, len(host.Users)+len(host.Clients))
	for _, ref := range host.Users {
		if disabled.Has("remote:"+host.Name, ref.User) {
			continue
		}
		uIdx := doc.UserByName(ref.User)
		if uIdx < 0 {
			continue
		}
		user := doc.Users[uIdx]
		if !user.Enabled {
			continue
		}
		profileName := domain.NormalizeUserProfile(ref.Profile)
		var profileID int64
		uuid := user.UUID
		if profileName != configdoc.DefaultProfile {
			for _, p := range user.Profiles {
				if p.Name == profileName {
					profileID = p.ID
					uuid = p.UUID
					break
				}
			}
		}
		email := domain.UserStatsEmail(user.Name, user.ID, profileID)
		if email == "" {
			email = user.Name
		}
		clients = append(clients, remotehost.ClientEntry{
			UUID:  uuid,
			Email: email,
			Flow:  host.Flow,
		})
	}
	for _, c := range host.Clients {
		if !c.Enabled {
			continue
		}
		clients = append(clients, remotehost.ClientEntry{
			UUID:  c.UUID,
			Email: c.Email,
			Flow:  host.Flow,
		})
	}
	return remotehost.NodeSpec{
		Protocol:           host.Protocol,
		InboundTag:         host.InboundTag,
		Server:             host.Server,
		Port:               host.Port,
		APIPort:            host.APIPort,
		LogLevel:           host.LogLevel,
		TLSMode:            host.TLSMode,
		Domain:             host.Domain,
		ACMEEmail:          host.ACMEEmail,
		WSPath:             host.WSPath,
		LocalPort:          host.LocalPort,
		ListenMode:         host.ListenMode,
		Flow:               host.Flow,
		RealityDest:        host.RealityDest,
		RealityServerNames: append([]string(nil), host.RealityServerNames...),
		RealityPrivateKey:  host.RealityPrivateKey,
		RealityPublicKey:   host.RealityPublicKey,
		RealityShortIDs:    append([]string(nil), host.RealityShortIDs...),
		RealityFingerprint: host.RealityFingerprint,
		Clients:            clients,
		PreservedInbounds:  preserved,
	}, nil
}

func (s *Service) remoteHostView(ctx context.Context, host configdoc.RemoteHost, row *dbq.RemoteHost, pubKey string) RemoteHostView {
	masked := host
	configdoc.MaskRemoteHost(&masked)
	view := RemoteHostView{
		RemoteHost:  masked,
		ServiceName: remotehost.ServiceNameFor(host.Protocol),
		Pending:     true,
	}
	if pubKey != "" {
		view.AuthorizedKeysEntry = pubKey + " proxystack-web"
	}
	s.remoteApplyMu.Lock()
	view.Applying = s.remoteApplying[host.ID]
	s.remoteApplyMu.Unlock()
	if row != nil {
		if row.LastInspectAt != 0 {
			view.LastInspectAt = time.Unix(row.LastInspectAt, 0)
		}
		view.LastInspectError = row.LastInspectError
		if row.LastInspectJson != "" {
			var parsed remotehost.InspectResult
			if json.Unmarshal([]byte(row.LastInspectJson), &parsed) == nil {
				for i := range parsed.Instances {
					parsed.Instances[i].RealityPrivateKey = ""
				}
				view.LastInspect = &parsed
			}
		}
		if row.LastApplyAt != 0 {
			view.LastApplyAt = time.Unix(row.LastApplyAt, 0)
		}
		view.LastApplyError = row.LastApplyError
		view.Pending = row.LastApplyAt == 0 || row.AppliedHash != remoteNodeSpecHash(host)
	}
	return view
}

// ListRemoteHosts 返回全部远端主机及运行状态。
func (s *Service) ListRemoteHosts(ctx context.Context) ([]RemoteHostView, error) {
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	var rows []dbq.RemoteHost
	err = s.Store.InTx(ctx, func(q *dbq.Queries) (err error) {
		rows, err = q.ListRemoteHosts(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	byID := map[int64]*dbq.RemoteHost{}
	for index := range rows {
		byID[rows[index].ID] = &rows[index]
	}
	identity, _ := s.PanelSSHIdentity(ctx)
	pubKey := ""
	if identity != nil && identity.Configured {
		pubKey = identity.PublicKey
	}
	out := make([]RemoteHostView, 0, len(doc.RemoteHosts))
	for _, host := range doc.RemoteHosts {
		out = append(out, s.remoteHostView(ctx, host, byID[host.ID], pubKey))
	}
	return out, nil
}

// GetRemoteHost 返回单台远端主机的详情与运行状态。
func (s *Service) GetRemoteHost(ctx context.Context, id int64) (*RemoteHostView, error) {
	views, err := s.ListRemoteHosts(ctx)
	if err != nil {
		return nil, err
	}
	for index := range views {
		if views[index].ID == id {
			return &views[index], nil
		}
	}
	return nil, ErrNotFound
}

func fillVlessDefaults(host *configdoc.RemoteHost) error {
	if host.Protocol != remotehost.ProtocolVless {
		return nil
	}
	if strings.TrimSpace(host.RealityPrivateKey) == "" {
		priv, pub := configdoc.RandomRealityKeyPair()
		host.RealityPrivateKey = priv
		host.RealityPublicKey = pub
	} else if strings.TrimSpace(host.RealityPublicKey) == "" {
		pub, err := domain.DeriveRealityPublicKey(host.RealityPrivateKey)
		if err != nil {
			return err
		}
		host.RealityPublicKey = pub
	}
	if len(host.RealityShortIDs) == 0 {
		host.RealityShortIDs = []string{configdoc.RandomShortID()}
	}
	return nil
}

// CreateRemoteHost 新增远端主机档案。
func (s *Service) CreateRemoteHost(ctx context.Context, actor Actor, input configdoc.RemoteHost) (*RemoteHostView, error) {
	input.ID = 0
	input.Normalize()
	if err := fillVlessDefaults(&input); err != nil {
		return nil, &FieldError{Field: "reality_private_key", Message: err.Error()}
	}
	var createdID int64
	change := &ConfigChange{Action: ActionRemoteHost, Summary: "创建远端主机 " + input.Name}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		change.Scope = fmt.Sprintf("remote_hosts[%d]", len(doc.RemoteHosts))
		change.Object = input.Name
		doc.RemoteHosts = append(doc.RemoteHosts, input)
		return nil
	})
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByName(input.Name)
	if idx >= 0 {
		createdID = doc.RemoteHosts[idx].ID
	}
	return s.GetRemoteHost(ctx, createdID)
}

// UpdateRemoteHost 修改远端主机配置；若仅增删用户/独立客户端且节点配置未变，自动热同步到已应用的主机。
func (s *Service) UpdateRemoteHost(ctx context.Context, actor Actor, id int64, input configdoc.RemoteHost) (*RemoteHostView, error) {
	if err := s.reserveRemoteApply(id); err != nil {
		return nil, err
	}
	defer s.releaseRemoteApply(id)
	var beforeHost configdoc.RemoteHost
	var beforeDoc *configdoc.Document
	var appliedRow *dbq.RemoteHost
	_ = s.Store.InTx(ctx, func(q *dbq.Queries) error {
		row, err := q.GetRemoteHost(ctx, id)
		if err == nil {
			appliedRow = &row
		}
		return nil
	})

	change := &ConfigChange{Action: ActionRemoteHost, Object: fmt.Sprint(id)}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.RemoteHostByID(id)
		if idx < 0 {
			return ErrNotFound
		}
		beforeDoc = doc.Clone()
		beforeHost = doc.RemoteHosts[idx]
		change.Scope = fmt.Sprintf("remote_hosts[%d]", idx)
		input.ID = id
		configdoc.UnmaskRemoteHost(&input, &beforeHost)
		input.Normalize()
		if err := fillVlessDefaults(&input); err != nil {
			return &FieldError{Field: "reality_private_key", Message: err.Error()}
		}
		if beforeHost.Name != input.Name {
			configdoc.RenameRemoteHost(doc, beforeHost.Name, input.Name)
		}
		doc.RemoteHosts[idx] = input
		change.Object = input.Name
		change.Summary = "修改远端主机 " + input.Name
		return nil
	})
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByID(id)
	if idx >= 0 && appliedRow != nil && appliedRow.LastApplyAt > 0 {
		afterHost := doc.RemoteHosts[idx]
		if remoteNodeSpecHash(afterHost) == appliedRow.AppliedHash {
			s.syncRemoteHostClientDiff(ctx, beforeDoc, beforeHost, doc, afterHost, appliedRow.LastApplyAt)
		}
	}
	return s.GetRemoteHost(ctx, id)
}

// DeleteRemoteHost 删除远端主机档案。
func (s *Service) DeleteRemoteHost(ctx context.Context, actor Actor, id int64) error {
	if err := s.reserveRemoteApply(id); err != nil {
		return err
	}
	defer s.releaseRemoteApply(id)
	change := &ConfigChange{Action: ActionRemoteHost, Object: fmt.Sprint(id)}
	_, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.RemoteHostByID(id)
		if idx < 0 {
			return ErrNotFound
		}
		name := doc.RemoteHosts[idx].Name
		change.Object = name
		change.Summary = "删除远端主机 " + name
		doc.RemoteHosts = append(doc.RemoteHosts[:idx], doc.RemoteHosts[idx+1:]...)
		return nil
	})
	return err
}

func (s *Service) reserveRemoteApply(id int64) error {
	s.remoteApplyMu.Lock()
	defer s.remoteApplyMu.Unlock()
	if s.remoteApplying == nil {
		s.remoteApplying = map[int64]bool{}
	}
	if s.remoteApplying[id] {
		return errors.New("an operation is already running for this remote host")
	}
	s.remoteApplying[id] = true
	return nil
}

func (s *Service) releaseRemoteApply(id int64) {
	s.remoteApplyMu.Lock()
	delete(s.remoteApplying, id)
	s.remoteApplyMu.Unlock()
}

// InspectRemoteHost 通过 SSH 探测远端主机现状（系统权限、Xray/Nginx、存量配置、xray-traffic 定时器）。
func (s *Service) InspectRemoteHost(ctx context.Context, actor Actor, id int64) (*remotehost.InspectResult, error) {
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByID(id)
	if idx < 0 {
		return nil, ErrNotFound
	}
	host := doc.RemoteHosts[idx]
	seed, err := s.loadPanelSSHSeed(ctx)
	if err != nil {
		return nil, err
	}
	res, inspectErr := s.RemoteHost.Inspect(ctx, sshutil.Identity{Seed: seed}, remoteEndpoint(host))
	errText := ""
	if inspectErr != nil {
		errText = inspectErr.Error()
	}
	inspectJSON := ""
	if res != nil {
		if encoded, err := json.Marshal(res); err == nil {
			inspectJSON = string(encoded)
		}
	}
	if saveErr := s.Store.InTx(context.WithoutCancel(ctx), func(q *dbq.Queries) error {
		if err := q.UpdateRemoteHostInspectState(context.WithoutCancel(ctx), dbq.UpdateRemoteHostInspectStateParams{
			LastInspectAt:    s.Now().Unix(),
			LastInspectError: errText,
			LastInspectJson:  inspectJSON,
			ID:               id,
		}); err != nil {
			return err
		}
		return audit.Write(context.WithoutCancel(ctx), q, s.Now(), audit.Entry{
			Actor: actor.Name, SourceIP: actor.IP, Action: ActionRemoteHostInspect, Object: host.Name,
			Summary: fmt.Sprintf("探测远端主机 %s（成功=%t）", host.Name, inspectErr == nil),
		})
	}); saveErr != nil {
		return nil, saveErr
	}
	if inspectErr != nil {
		return nil, &RemoteError{Message: inspectErr.Error()}
	}
	if res != nil {
		sanitized := *res
		sanitized.Instances = append([]remotehost.DiscoveredInstance(nil), res.Instances...)
		for i := range sanitized.Instances {
			sanitized.Instances[i].RealityPrivateKey = ""
		}
		return &sanitized, nil
	}
	return nil, nil
}

// AdoptRemoteHostInstance 从探测结果中导入存量 Xray 实例参数与独立客户端。
func (s *Service) AdoptRemoteHostInstance(ctx context.Context, actor Actor, id int64, instanceName string) (*RemoteHostView, error) {
	if err := s.reserveRemoteApply(id); err != nil {
		return nil, err
	}
	defer s.releaseRemoteApply(id)
	var row dbq.RemoteHost
	err := s.Store.InTx(ctx, func(q *dbq.Queries) (err error) {
		row, err = q.GetRemoteHost(ctx, id)
		return err
	})
	if err != nil {
		return nil, ErrNotFound
	}
	var inspect *remotehost.InspectResult
	if row.LastInspectJson != "" {
		var parsed remotehost.InspectResult
		if json.Unmarshal([]byte(row.LastInspectJson), &parsed) == nil {
			inspect = &parsed
		}
	}
	if inspect == nil || len(inspect.Instances) == 0 {
		fresh, err := s.InspectRemoteHost(ctx, actor, id)
		if err != nil {
			return nil, err
		}
		inspect = fresh
	}
	if len(inspect.Instances) == 0 {
		return nil, &FieldError{Field: "instance", Message: "no Xray instance was discovered on the remote host"}
	}
	var chosen *remotehost.DiscoveredInstance
	for index := range inspect.Instances {
		if instanceName == "" || inspect.Instances[index].Name == instanceName {
			chosen = &inspect.Instances[index]
			break
		}
	}
	if chosen == nil {
		return nil, &FieldError{Field: "instance", Message: "discovered instance not found: " + instanceName}
	}

	change := &ConfigChange{Action: ActionRemoteHost, Object: row.Name, Summary: "导入远端主机存量配置 " + row.Name}
	_, err = s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.RemoteHostByID(id)
		if idx < 0 {
			return ErrNotFound
		}
		host := &doc.RemoteHosts[idx]
		change.Scope = fmt.Sprintf("remote_hosts[%d]", idx)
		host.Protocol = chosen.Protocol
		host.InboundTag = chosen.InboundTag
		if host.InboundTag == "" {
			host.InboundTag = remotehost.ServiceNameFor(chosen.Protocol)
		}
		if chosen.APIPort > 0 {
			host.APIPort = chosen.APIPort
		}
		if chosen.Port > 0 {
			host.Port = chosen.Port
		}
		if chosen.Protocol == remotehost.ProtocolVmess {
			host.TLSMode = chosen.TLSMode
			if host.TLSMode == "" {
				host.TLSMode = remotehost.TLSModeNginx
			}
			if chosen.Domain != "" {
				host.Domain = chosen.Domain
				host.Server = chosen.Domain
			}
			if chosen.WSPath != "" {
				host.WSPath = chosen.WSPath
			}
			if chosen.LocalPort > 0 {
				host.LocalPort = chosen.LocalPort
			}
		} else if chosen.Protocol == remotehost.ProtocolVless {
			host.ListenMode = chosen.ListenMode
			host.Flow = chosen.Flow
			if chosen.RealityDest != "" {
				host.RealityDest = chosen.RealityDest
			}
			if len(chosen.RealityServerNames) > 0 {
				host.RealityServerNames = append([]string(nil), chosen.RealityServerNames...)
			}
			if chosen.RealityPrivateKey != "" {
				host.RealityPrivateKey = chosen.RealityPrivateKey
			}
			if chosen.RealityPublicKey != "" {
				host.RealityPublicKey = chosen.RealityPublicKey
			}
			if len(chosen.RealityShortIDs) > 0 {
				host.RealityShortIDs = append([]string(nil), chosen.RealityShortIDs...)
			}
			if host.Server == "" {
				if inspect.PublicIPv4 != "" {
					host.Server = inspect.PublicIPv4
				} else {
					host.Server = host.SSHHost
				}
			}
		}
		host.PreservedInbounds = make([]configdoc.RawMapping, 0, len(chosen.PreservedInbounds))
		for _, raw := range chosen.PreservedInbounds {
			var mapping configdoc.RawMapping
			if mapping.UnmarshalJSON(raw) == nil {
				host.PreservedInbounds = append(host.PreservedInbounds, mapping)
			}
		}
		existingEmails := map[string]bool{}
		for _, existing := range host.Clients {
			existingEmails[existing.Email] = true
		}
		for _, c := range chosen.Clients {
			if _, _, managed := domain.ParseUserStatsEmail(c.Email); managed {
				continue
			}
			if c.Email == "" || c.UUID == "" || existingEmails[c.Email] {
				continue
			}
			existingEmails[c.Email] = true
			host.Clients = append(host.Clients, configdoc.RemoteHostClient{
				Email: c.Email, UUID: c.UUID, Enabled: true,
			})
		}
		host.Normalize()
		return fillVlessDefaults(host)
	})
	if err != nil {
		return nil, err
	}
	return s.GetRemoteHost(ctx, id)
}

// ApplyRemoteHost 在后台任务中把远端主机配置下发到远端机器（装包/停旧定时器/写配置/重启）。
func (s *Service) ApplyRemoteHost(ctx context.Context, actor Actor, id int64) (int64, error) {
	if err := s.reserveRemoteApply(id); err != nil {
		return 0, err
	}
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		s.releaseRemoteApply(id)
		return 0, err
	}
	idx := doc.RemoteHostByID(id)
	if idx < 0 {
		s.releaseRemoteApply(id)
		return 0, ErrNotFound
	}
	host := doc.RemoteHosts[idx]
	seed, err := s.loadPanelSSHSeed(ctx)
	if err != nil {
		s.releaseRemoteApply(id)
		return 0, err
	}
	auto := s.autoPaused(ctx)
	disabled := unionDisabled(configdoc.DisabledUsers(doc), auto)
	spec, err := buildRemoteNodeSpec(doc, host, disabled)
	if err != nil {
		s.releaseRemoteApply(id)
		return 0, err
	}
	hash := remoteNodeSpecHash(host)

	taskID, err := s.startTask("remote-host-apply", "应用远端主机 "+host.Name, actor.Name,
		func(ctx context.Context, logf Logf) error {
			defer s.releaseRemoteApply(id)
			applyCtx, cancel := context.WithTimeout(ctx, remoteApplyTimeout)
			defer cancel()
			res, applyErr := s.RemoteHost.ApplyNode(applyCtx, sshutil.Identity{Seed: seed}, remoteEndpoint(host), spec, func(format string, args ...any) {
				logf(format, args...)
			})
			if applyErr == nil && res != nil {
				if !res.RestartedXray && !res.RestartedNginx {
					logf("远端节点配置与服务状态已一致，无需变更或重启")
				} else {
					logf("远端节点应用完成（重启 Xray=%t，重载 Nginx=%t）", res.RestartedXray, res.RestartedNginx)
				}
			}
			errText := ""
			savedHash := hash
			if applyErr != nil {
				errText = applyErr.Error()
				savedHash = ""
			}
			saveErr := s.Store.InTx(context.WithoutCancel(ctx), func(q *dbq.Queries) error {
				if savedHash == "" {
					if current, err := q.GetRemoteHost(context.WithoutCancel(ctx), id); err == nil {
						savedHash = current.AppliedHash
					}
				}
				if err := q.UpdateRemoteHostApplyState(context.WithoutCancel(ctx), dbq.UpdateRemoteHostApplyStateParams{
					LastApplyAt: s.Now().Unix(), LastApplyError: errText, AppliedHash: savedHash, ID: id,
				}); err != nil {
					return err
				}
				return audit.Write(context.WithoutCancel(ctx), q, s.Now(), audit.Entry{
					Actor: actor.Name, SourceIP: actor.IP, Action: ActionRemoteHostApply, Object: host.Name,
					Summary: fmt.Sprintf("应用远端主机 %s（成功=%t）", host.Name, applyErr == nil),
				})
			})
			if saveErr != nil {
				return saveErr
			}
			return applyErr
		})
	if err != nil {
		s.releaseRemoteApply(id)
		return 0, err
	}
	return taskID, nil
}

// AddRemoteHostClient 为远端主机添加一个独立客户端，若主机已应用则立即热更新。
func (s *Service) AddRemoteHostClient(ctx context.Context, actor Actor, hostID int64, input configdoc.RemoteHostClient) (*RemoteHostView, error) {
	if err := s.reserveRemoteApply(hostID); err != nil {
		return nil, err
	}
	defer s.releaseRemoteApply(hostID)
	input.ID = 0
	input.Email = strings.TrimSpace(input.Email)
	if strings.TrimSpace(input.UUID) == "" {
		input.UUID = configdoc.RandomUUID()
	}
	var beforeHost configdoc.RemoteHost
	var beforeDoc *configdoc.Document
	var appliedRow *dbq.RemoteHost
	_ = s.Store.InTx(ctx, func(q *dbq.Queries) error {
		row, err := q.GetRemoteHost(ctx, hostID)
		if err == nil {
			appliedRow = &row
		}
		return nil
	})

	change := &ConfigChange{Action: ActionRemoteHostClient}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.RemoteHostByID(hostID)
		if idx < 0 {
			return ErrNotFound
		}
		beforeDoc = doc.Clone()
		beforeHost = doc.RemoteHosts[idx]
		change.Scope = fmt.Sprintf("remote_hosts[%d].clients[%d]", idx, len(doc.RemoteHosts[idx].Clients))
		change.Object = beforeHost.Name + ":" + input.Email
		change.Summary = fmt.Sprintf("在远端主机 %s 添加独立客户端 %s", beforeHost.Name, input.Email)
		doc.RemoteHosts[idx].Clients = append(doc.RemoteHosts[idx].Clients, input)
		return nil
	})
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByID(hostID)
	if idx >= 0 && appliedRow != nil && appliedRow.LastApplyAt > 0 && remoteNodeSpecHash(doc.RemoteHosts[idx]) == appliedRow.AppliedHash {
		s.syncRemoteHostClientDiff(ctx, beforeDoc, beforeHost, doc, doc.RemoteHosts[idx], appliedRow.LastApplyAt)
	}
	return s.GetRemoteHost(ctx, hostID)
}

// UpdateRemoteHostClient 更新独立客户端的启停、备注或名称，若已应用则立即热同步。
func (s *Service) UpdateRemoteHostClient(ctx context.Context, actor Actor, hostID, clientID int64, input configdoc.RemoteHostClient) (*RemoteHostView, error) {
	if err := s.reserveRemoteApply(hostID); err != nil {
		return nil, err
	}
	defer s.releaseRemoteApply(hostID)
	var beforeHost configdoc.RemoteHost
	var beforeDoc *configdoc.Document
	var appliedRow *dbq.RemoteHost
	_ = s.Store.InTx(ctx, func(q *dbq.Queries) error {
		row, err := q.GetRemoteHost(ctx, hostID)
		if err == nil {
			appliedRow = &row
		}
		return nil
	})

	change := &ConfigChange{Action: ActionRemoteHostClient}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.RemoteHostByID(hostID)
		if idx < 0 {
			return ErrNotFound
		}
		beforeDoc = doc.Clone()
		beforeHost = doc.RemoteHosts[idx]
		cIdx := -1
		for i := range doc.RemoteHosts[idx].Clients {
			if doc.RemoteHosts[idx].Clients[i].ID == clientID {
				cIdx = i
				break
			}
		}
		if cIdx < 0 {
			return ErrNotFound
		}
		input.ID = clientID
		input.Email = strings.TrimSpace(input.Email)
		if strings.TrimSpace(input.UUID) == "" {
			input.UUID = doc.RemoteHosts[idx].Clients[cIdx].UUID
		}
		oldEmail := doc.RemoteHosts[idx].Clients[cIdx].Email
		doc.RemoteHosts[idx].Clients[cIdx] = input
		if oldEmail != input.Email {
			for sIdx := range doc.Stacks {
				for uIdx := range doc.Stacks[sIdx].Mihomo.Upstreams {
					up := &doc.Stacks[sIdx].Mihomo.Upstreams[uIdx]
					if up.IsRemoteHostReference() && up.RemoteHost == beforeHost.Name && up.RemoteClient == oldEmail {
						up.RemoteClient = input.Email
					}
				}
			}
		}
		change.Scope = fmt.Sprintf("remote_hosts[%d].clients[%d]", idx, cIdx)
		change.Object = beforeHost.Name + ":" + input.Email
		change.Summary = fmt.Sprintf("更新远端主机 %s 独立客户端 %s", beforeHost.Name, input.Email)
		return nil
	})
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByID(hostID)
	if idx >= 0 && appliedRow != nil && appliedRow.LastApplyAt > 0 && remoteNodeSpecHash(doc.RemoteHosts[idx]) == appliedRow.AppliedHash {
		s.syncRemoteHostClientDiff(ctx, beforeDoc, beforeHost, doc, doc.RemoteHosts[idx], appliedRow.LastApplyAt)
	}
	return s.GetRemoteHost(ctx, hostID)
}

// DeleteRemoteHostClient 删除独立客户端，若已应用则立即热移除。
func (s *Service) DeleteRemoteHostClient(ctx context.Context, actor Actor, hostID, clientID int64) (*RemoteHostView, error) {
	if err := s.reserveRemoteApply(hostID); err != nil {
		return nil, err
	}
	defer s.releaseRemoteApply(hostID)
	var beforeHost configdoc.RemoteHost
	var beforeDoc *configdoc.Document
	var appliedRow *dbq.RemoteHost
	_ = s.Store.InTx(ctx, func(q *dbq.Queries) error {
		row, err := q.GetRemoteHost(ctx, hostID)
		if err == nil {
			appliedRow = &row
		}
		return nil
	})

	change := &ConfigChange{Action: ActionRemoteHostClient}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.RemoteHostByID(hostID)
		if idx < 0 {
			return ErrNotFound
		}
		beforeDoc = doc.Clone()
		beforeHost = doc.RemoteHosts[idx]
		cIdx := -1
		for i := range doc.RemoteHosts[idx].Clients {
			if doc.RemoteHosts[idx].Clients[i].ID == clientID {
				cIdx = i
				break
			}
		}
		if cIdx < 0 {
			return ErrNotFound
		}
		email := doc.RemoteHosts[idx].Clients[cIdx].Email
		change.Object = beforeHost.Name + ":" + email
		change.Summary = fmt.Sprintf("删除远端主机 %s 独立客户端 %s", beforeHost.Name, email)
		doc.RemoteHosts[idx].Clients = append(doc.RemoteHosts[idx].Clients[:cIdx], doc.RemoteHosts[idx].Clients[cIdx+1:]...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByID(hostID)
	if idx >= 0 && appliedRow != nil && appliedRow.LastApplyAt > 0 && remoteNodeSpecHash(doc.RemoteHosts[idx]) == appliedRow.AppliedHash {
		s.syncRemoteHostClientDiff(ctx, beforeDoc, beforeHost, doc, doc.RemoteHosts[idx], appliedRow.LastApplyAt)
	}
	return s.GetRemoteHost(ctx, hostID)
}

// GetRemoteHostClientConfig 生成独立客户端的连接片段与分享链接。
func (s *Service) GetRemoteHostClientConfig(ctx context.Context, actor Actor, hostID, clientID int64) (*RemoteHostClientConfig, error) {
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	idx := doc.RemoteHostByID(hostID)
	if idx < 0 {
		return nil, ErrNotFound
	}
	host := doc.RemoteHosts[idx]
	var client *configdoc.RemoteHostClient
	for i := range host.Clients {
		if host.Clients[i].ID == clientID {
			client = &host.Clients[i]
			break
		}
	}
	if client == nil {
		return nil, ErrNotFound
	}
	if err := s.AuditSecretView(ctx, actor, fmt.Sprintf("remote_host:%s:client:%s", host.Name, client.Email)); err != nil {
		return nil, err
	}
	return renderStandaloneClientConfig(host, *client)
}

// ResolveRemoteHostUpstreamConfig 把 remote-host 上游参数展开为等效外部节点（raw）的 mihomo 配置。
func (s *Service) ResolveRemoteHostUpstreamConfig(ctx context.Context, actor Actor, upstream configdoc.Upstream) (configdoc.RawMapping, error) {
	if strings.TrimSpace(upstream.RemoteHost) == "" {
		return configdoc.RawMapping{}, &FieldError{Field: "remote_host", Message: "is required"}
	}
	if upstream.RemoteClient != "" && (upstream.User != "" || upstream.Profile != "") {
		return configdoc.RawMapping{}, &FieldError{Field: "remote_client", Message: "cannot be combined with user/profile"}
	}
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		return configdoc.RawMapping{}, err
	}
	upstream.Type = "remote-host"
	config, err := configdoc.CompileRemoteHostUpstream(doc, upstream)
	if err != nil {
		return configdoc.RawMapping{}, &FieldError{Field: "remote_host", Message: err.Error()}
	}
	object := "remote_host:" + upstream.RemoteHost
	if upstream.RemoteClient != "" {
		object += ":client:" + upstream.RemoteClient
	} else if upstream.User != "" {
		object += ":user:" + upstream.User
	}
	if err := s.AuditSecretView(ctx, actor, object); err != nil {
		return configdoc.RawMapping{}, err
	}
	return config, nil
}

// PromoteRemoteHostUpstream 将 remote-host 上游解析并创建为一条全局独立节点，供上游改为引用。
func (s *Service) PromoteRemoteHostUpstream(ctx context.Context, actor Actor, nameHint string, upstream configdoc.Upstream) (*StandaloneNodeView, error) {
	if strings.TrimSpace(upstream.RemoteHost) == "" {
		return nil, &FieldError{Field: "remote_host", Message: "is required"}
	}
	if upstream.RemoteClient != "" && (upstream.User != "" || upstream.Profile != "") {
		return nil, &FieldError{Field: "remote_client", Message: "cannot be combined with user/profile"}
	}
	upstream.Type = "remote-host"
	base := strings.TrimSpace(nameHint)
	if base == "" {
		base = strings.TrimSpace(upstream.RemoteHost)
	}
	var createdName string
	change := &ConfigChange{Action: ActionConfigStandaloneNodes}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		cfg, err := configdoc.CompileRemoteHostUpstream(doc, upstream)
		if err != nil {
			return &FieldError{Field: "remote_host", Message: err.Error()}
		}
		nodeName := base
		if doc.StandaloneNodeByName(nodeName) >= 0 {
			for suffix := 2; ; suffix++ {
				candidate := fmt.Sprintf("%s-%d", base, suffix)
				if doc.StandaloneNodeByName(candidate) < 0 {
					nodeName = candidate
					break
				}
			}
		}
		createdName = nodeName
		change.Object = "standalone_node:" + nodeName
		change.Summary = fmt.Sprintf("将远端主机 %s 上游转为独立节点 %s", upstream.RemoteHost, nodeName)
		change.Scope = fmt.Sprintf("standalone_nodes[%d]", len(doc.StandaloneNodes))
		doc.StandaloneNodes = append(doc.StandaloneNodes, configdoc.StandaloneNode{
			Name:   nodeName,
			Config: cfg,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.AuditSecretView(ctx, actor, "remote_host:"+upstream.RemoteHost+":promote:"+createdName); err != nil {
		return nil, err
	}
	if idx := doc.StandaloneNodeByName(createdName); idx >= 0 {
		return findStandaloneNodeView(doc, doc.StandaloneNodes[idx].ID)
	}
	return nil, ErrNotFound
}

func renderStandaloneClientConfig(host configdoc.RemoteHost, client configdoc.RemoteHostClient) (*RemoteHostClientConfig, error) {
	name := host.Name + "-" + client.Email
	switch host.Protocol {
	case remotehost.ProtocolVmess:
		server := host.Server
		if server == "" {
			server = host.Domain
		}
		wsHost := host.Domain
		if wsHost == "" {
			wsHost = server
		}
		wsPath := host.WSPath
		if wsPath == "" {
			wsPath = remotehost.DefaultWSPath
		}
		clashObj := map[string]any{
			"name":       name,
			"type":       "vmess",
			"server":     server,
			"port":       host.Port,
			"uuid":       client.UUID,
			"alterId":    0,
			"cipher":     "auto",
			"udp":        true,
			"tls":        true,
			"servername": wsHost,
			"network":    "ws",
			"ws-opts": map[string]any{
				"path":    wsPath,
				"headers": map[string]string{"Host": wsHost},
			},
		}
		clashBytes, err := yaml.Marshal([]any{clashObj})
		if err != nil {
			return nil, err
		}
		srBytes, err := json.MarshalIndent(map[string]any{
			"host": server, "tls": true, "uuid": client.UUID, "type": "VMess",
			"alterId": 0, "plugin": "none", "method": "auto", "port": fmt.Sprint(host.Port),
			"obfs": "none", "peer": wsHost, "title": name, "password": client.UUID, "path": wsPath,
		}, "", "  ")
		if err != nil {
			return nil, err
		}
		vmessPayload, _ := json.Marshal(map[string]any{
			"v": "2", "ps": name, "add": server, "port": fmt.Sprint(host.Port),
			"id": client.UUID, "aid": "0", "scy": "auto", "net": "ws",
			"type": "none", "host": wsHost, "path": wsPath, "tls": "tls", "sni": wsHost,
		})
		return &RemoteHostClientConfig{
			Email:        client.Email,
			Protocol:     host.Protocol,
			ClashYAML:    "proxies:\n" + string(clashBytes),
			Shadowrocket: string(srBytes),
			ShareURI:     "vmess://" + base64.StdEncoding.EncodeToString(vmessPayload),
		}, nil

	case remotehost.ProtocolVless:
		server := host.Server
		if server == "" {
			server = host.SSHHost
		}
		flow := host.Flow
		if flow == "" {
			flow = remotehost.DefaultVlessFlow
		}
		sni := remotehost.DefaultRealitySNI
		if len(host.RealityServerNames) > 0 {
			sni = host.RealityServerNames[0]
		}
		shortID := ""
		if len(host.RealityShortIDs) > 0 {
			shortID = host.RealityShortIDs[0]
		}
		fp := host.RealityFingerprint
		if fp == "" {
			fp = remotehost.DefaultFingerprint
		}
		clashObj := map[string]any{
			"name":               name,
			"type":               "vless",
			"server":             server,
			"port":               host.Port,
			"uuid":               client.UUID,
			"network":            "tcp",
			"tls":                true,
			"udp":                true,
			"flow":               flow,
			"servername":         sni,
			"client-fingerprint": fp,
			"reality-opts": map[string]string{
				"public-key": host.RealityPublicKey,
				"short-id":   shortID,
			},
		}
		clashBytes, err := yaml.Marshal([]any{clashObj})
		if err != nil {
			return nil, err
		}
		srBytes, err := json.MarshalIndent(map[string]any{
			"host": server, "tls": true, "uuid": client.UUID, "type": "VLESS",
			"xtls": 2, "plugin": "none", "method": "auto", "port": fmt.Sprint(host.Port),
			"obfs": "none", "publicKey": host.RealityPublicKey, "peer": sni,
			"title": name, "password": client.UUID, "shortId": shortID,
		}, "", "  ")
		if err != nil {
			return nil, err
		}
		q := url.Values{}
		q.Set("encryption", "none")
		q.Set("flow", flow)
		q.Set("security", "reality")
		q.Set("sni", sni)
		q.Set("fp", fp)
		q.Set("pbk", host.RealityPublicKey)
		if shortID != "" {
			q.Set("sid", shortID)
		}
		q.Set("type", "tcp")
		hostPart := server
		if strings.Contains(hostPart, ":") && !strings.HasPrefix(hostPart, "[") {
			hostPart = "[" + hostPart + "]"
		}
		uri := fmt.Sprintf("vless://%s@%s:%d?%s#%s", client.UUID, hostPart, host.Port, q.Encode(), url.PathEscape(name))
		return &RemoteHostClientConfig{
			Email:        client.Email,
			Protocol:     host.Protocol,
			ClashYAML:    "proxies:\n" + string(clashBytes),
			Shadowrocket: string(srBytes),
			ShareURI:     uri,
		}, nil

	default:
		return nil, fmt.Errorf("unsupported protocol: %s", host.Protocol)
	}
}

func (s *Service) syncRemoteHostClientDiff(ctx context.Context, beforeDoc *configdoc.Document, beforeHost configdoc.RemoteHost, afterDoc *configdoc.Document, afterHost configdoc.RemoteHost, lastApplyAt int64) {
	if s.RemoteHost == nil {
		return
	}
	markPending := func(errMsg string) {
		slog.Warn("remote host hot sync failed", "host", afterHost.Name, "err", errMsg)
		_ = s.Store.InTx(context.WithoutCancel(ctx), func(q *dbq.Queries) error {
			return q.UpdateRemoteHostApplyState(context.WithoutCancel(ctx), dbq.UpdateRemoteHostApplyStateParams{
				LastApplyAt:    lastApplyAt,
				LastApplyError: errMsg,
				AppliedHash:    "",
				ID:             afterHost.ID,
			})
		})
	}
	seed, err := s.loadPanelSSHSeed(ctx)
	if err != nil {
		markPending(err.Error())
		return
	}
	auto := s.autoPaused(ctx)
	beforeSpec, err := buildRemoteNodeSpec(beforeDoc, beforeHost, unionDisabled(configdoc.DisabledUsers(beforeDoc), auto))
	if err != nil {
		markPending(err.Error())
		return
	}
	afterSpec, err := buildRemoteNodeSpec(afterDoc, afterHost, unionDisabled(configdoc.DisabledUsers(afterDoc), auto))
	if err != nil {
		markPending(err.Error())
		return
	}
	if notes := s.applyRemoteClientDelta(ctx, sshutil.Identity{Seed: seed}, afterHost, beforeSpec, afterSpec); len(notes) > 0 {
		markPending(strings.Join(notes, "; "))
	}
}

func (s *Service) syncRemoteHostPauses(ctx context.Context, current *configdoc.Document, oldSet, newSet domain.DisabledUserSet) []string {
	if s.RemoteHost == nil || len(current.RemoteHosts) == 0 {
		return nil
	}
	var rows []dbq.RemoteHost
	if err := s.Store.InTx(ctx, func(q *dbq.Queries) (err error) {
		rows, err = q.ListRemoteHosts(ctx)
		return err
	}); err != nil {
		return []string{err.Error()}
	}
	byID := map[int64]dbq.RemoteHost{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	seed, err := s.loadPanelSSHSeed(ctx)
	if err != nil {
		return nil
	}
	var notes []string
	for _, host := range current.RemoteHosts {
		row, ok := byID[host.ID]
		if !ok || !host.Enabled || row.LastApplyAt == 0 || row.AppliedHash != remoteNodeSpecHash(host) {
			continue
		}
		key := "remote:" + host.Name
		paused, resumed := toggled(oldSet, newSet, key)
		if len(paused) == 0 && len(resumed) == 0 {
			continue
		}
		newSpec, err := buildRemoteNodeSpec(current, host, newSet)
		if err != nil {
			notes = append(notes, fmt.Sprintf("远端主机 %s：%v", host.Name, err))
			continue
		}
		ep := remoteEndpoint(host)
		for _, ref := range host.Users {
			uIdx := current.UserByName(ref.User)
			if uIdx < 0 {
				continue
			}
			user := current.Users[uIdx]
			profileName := domain.NormalizeUserProfile(ref.Profile)
			var profileID int64
			uuid := user.UUID
			if profileName != configdoc.DefaultProfile {
				for _, p := range user.Profiles {
					if p.Name == profileName {
						profileID = p.ID
						uuid = p.UUID
						break
					}
				}
			}
			email := domain.UserStatsEmail(user.Name, user.ID, profileID)
			if email == "" {
				email = user.Name
			}
			switch {
			case slices.Contains(paused, ref.User):
				if err := s.RemoteHost.RemoveClient(ctx, sshutil.Identity{Seed: seed}, ep, newSpec, email); err != nil {
					notes = append(notes, fmt.Sprintf("远端主机 %s 移除用户 %s 失败：%v", host.Name, ref.User, err))
				}
			case slices.Contains(resumed, ref.User):
				client := remotehost.ClientEntry{UUID: uuid, Email: email, Flow: host.Flow}
				if err := s.RemoteHost.AddClient(ctx, sshutil.Identity{Seed: seed}, ep, newSpec, client); err != nil {
					notes = append(notes, fmt.Sprintf("远端主机 %s 加回用户 %s 失败：%v", host.Name, ref.User, err))
				}
			}
		}
	}
	return notes
}

func (s *Service) applyRemoteClientDelta(ctx context.Context, identity sshutil.Identity, host configdoc.RemoteHost, beforeSpec, afterSpec remotehost.NodeSpec) []string {
	beforeMap := map[string]remotehost.ClientEntry{}
	for _, c := range beforeSpec.Clients {
		beforeMap[c.Email] = c
	}
	afterMap := map[string]remotehost.ClientEntry{}
	for _, c := range afterSpec.Clients {
		afterMap[c.Email] = c
	}
	var notes []string
	ep := remoteEndpoint(host)
	for email, prev := range beforeMap {
		next, exists := afterMap[email]
		if !exists || next.UUID != prev.UUID {
			if err := s.RemoteHost.RemoveClient(ctx, identity, ep, afterSpec, email); err != nil {
				notes = append(notes, fmt.Sprintf("远端主机 %s 移除客户端 %s 失败：%v", host.Name, email, err))
			}
		}
	}
	for email, next := range afterMap {
		prev, exists := beforeMap[email]
		if !exists || prev.UUID != next.UUID {
			if err := s.RemoteHost.AddClient(ctx, identity, ep, afterSpec, next); err != nil {
				notes = append(notes, fmt.Sprintf("远端主机 %s 添加客户端 %s 失败：%v", host.Name, email, err))
			}
		}
	}
	return notes
}
