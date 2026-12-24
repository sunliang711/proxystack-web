package configdoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// 文件格式。
const (
	FormatYAML = "yaml"
	FormatJSON = "json"
)

// Parse 解析 YAML 或 JSON 文档并检查文件头。未知字段视为错误。
func Parse(data []byte) (*Document, error) {
	doc := &Document{}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(doc); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
	} else {
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(doc); err != nil {
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
	}
	if doc.Schema != Schema {
		return nil, fmt.Errorf("schema must be %s", Schema)
	}
	if doc.Version != Version {
		return nil, fmt.Errorf("unsupported version %d", doc.Version)
	}
	doc.Normalize()
	return doc, nil
}

// Marshal 按格式输出文档。
func Marshal(doc *Document, format string) ([]byte, error) {
	switch format {
	case FormatJSON:
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, err
		}
		return append(data, '\n'), nil
	case FormatYAML, "":
		var buf bytes.Buffer
		encoder := yaml.NewEncoder(&buf)
		encoder.SetIndent(2)
		if err := encoder.Encode(doc); err != nil {
			return nil, err
		}
		if err := encoder.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf("unsupported format: %s", format)
	}
}

// Normalize 补齐空列表和缺省枚举值，使 JSON 输出稳定（空列表输出为 [] 而不是 null）。
func (d *Document) Normalize() {
	if d.Settings != nil {
		d.Settings.Normalize()
	}
	for index := range d.Users {
		d.Users[index].Normalize()
	}
	for index := range d.Stacks {
		d.Stacks[index].Normalize()
	}
	for index := range d.RemoteHosts {
		d.RemoteHosts[index].Normalize()
	}
	if d.RemoteHosts == nil {
		d.RemoteHosts = []RemoteHost{}
	}
	if d.StandaloneNodes == nil {
		d.StandaloneNodes = []StandaloneNode{}
	}
	if d.Providers == nil {
		d.Providers = []Provider{}
	}
	for index := range d.Providers {
		d.Providers[index].Normalize()
	}
	promoteInlineResources(d)
	if d.Templates == nil {
		d.Templates = &Templates{}
	} else {
		d.Templates.Normalize()
	}
	if d.Safekeep != nil {
		d.Safekeep.Normalize()
	}
	for index := range d.ManualNodes {
		node := &d.ManualNodes[index]
		if node.Mode == "" {
			node.Mode = NodeStandard
		}
		if node.WSHeaders == nil {
			node.WSHeaders = map[string]string{}
		}
	}
}

// Normalize 用默认值补齐设置中缺失的分组和字段（例如较早版本导出的文件）。
func (s *Settings) Normalize() {
	defaults := DefaultSettings()
	// 旧配置未包含访问日志开关时，保留原有的开启行为。
	if s.Defaults.Xray.AccessLog == nil {
		s.Defaults.Xray.AccessLog = defaults.Defaults.Xray.AccessLog
	}
	if s.Defaults.Xray.APIServices == nil {
		s.Defaults.Xray.APIServices = []string{}
	}
	for _, pair := range []struct{ value, fallback *DepSource }{
		{&s.Deps.Xray, &defaults.Deps.Xray}, {&s.Deps.Mihomo, &defaults.Deps.Mihomo}, {&s.Deps.Geo, &defaults.Deps.Geo},
	} {
		if pair.value.Version == "" {
			pair.value.Version = pair.fallback.Version
		}
		if pair.value.Source == "" {
			pair.value.Source = pair.fallback.Source
		}
	}
	fill := func(target *string, value string) {
		if *target == "" {
			*target = value
		}
	}
	fill(&s.Deps.MihomoVariant, defaults.Deps.MihomoVariant)
	fill(&s.Deps.WindowStart, defaults.Deps.WindowStart)
	fill(&s.Deps.WindowEnd, defaults.Deps.WindowEnd)
	if s.Subscription.SourceName == "" && s.Subscription.Interval == 0 && s.Subscription.DisabledResponse == "" {
		s.Subscription = defaults.Subscription
	}
	if s.Subscription.StackOrder == nil {
		s.Subscription.StackOrder = []string{}
	}
	fill(&s.Subscription.DisabledResponse, defaults.Subscription.DisabledResponse)
	if s.Traffic.Interval == 0 {
		s.Traffic = defaults.Traffic
	}
	s.Traffic.PauseWindows = normalizePauseWindows(s.Traffic.PauseWindows)
	s.Traffic.BlockedDomains = normalizeBlockedDomains(s.Traffic.BlockedDomains)
	s.Traffic.AccessGroups = normalizeAccessGroups(s.Traffic.AccessGroups)
	if s.Traffic.AccessRetentionDays == 0 {
		s.Traffic.AccessRetentionDays = DefaultAccessRetentionDays
	}
	if s.Notify.WarnPercent == 0 {
		s.Notify = defaults.Notify
	}
	if s.Notify.To == nil {
		s.Notify.To = []string{}
	}
	if s.Notify.Events == nil {
		s.Notify.Events = []string{}
	}
	if s.Notify.DBWarnMB == 0 {
		s.Notify.DBWarnMB = DefaultDBWarnMB
	}
	if s.DownloadProxy.Mode == "" {
		s.DownloadProxy = defaults.DownloadProxy
	}
	fill(&s.DownloadProxy.Listener, defaults.DownloadProxy.Listener)
	fill(&s.DownloadProxy.Protocol, defaults.DownloadProxy.Protocol)
}

// Normalize 规范化 SafeKeep 备份任务配置并补齐缺省计划和超时。
func (s *Safekeep) Normalize() {
	if s.Schedule == "" {
		s.Schedule = DefaultSafekeepSchedule
	}
	if s.Timeout == 0 {
		s.Timeout = DefaultSafekeepTimeout
	}
	s.URL = strings.TrimSpace(s.URL)
	s.APIKey = strings.TrimSpace(s.APIKey)
	s.Path = strings.Trim(strings.TrimSpace(s.Path), "/")
	targets := make([]string, 0, len(s.Targets))
	for _, target := range s.Targets {
		if target = strings.TrimSpace(target); target != "" {
			targets = append(targets, target)
		}
	}
	s.Targets = targets
}

// Normalize 补齐用户的空列表和缺省值。
func (u *User) Normalize() {
	if u.Profiles == nil {
		u.Profiles = []Profile{}
	}
	if u.PausedStacks == nil {
		u.PausedStacks = []string{}
	}
	if u.ResetMode == "" {
		u.ResetMode = "none"
	}
	if u.DailyLimitAction == "" {
		u.DailyLimitAction = DailyActionPause
	}
	u.BlockedDomains = normalizeBlockedDomains(u.BlockedDomains)
	if u.PauseWindowMode == "" {
		u.PauseWindowMode = PauseWindowInherit
	}
	// 只有自定义模式使用自己的时段，其他模式不保留，避免隐藏的旧值参与校验。
	if u.PauseWindowMode == PauseWindowCustom {
		u.PauseWindows = normalizePauseWindows(u.PauseWindows)
	} else {
		u.PauseWindows = []string{}
	}
}

// Normalize 补齐 stack 的空列表和缺省枚举值。
func (s *Stack) Normalize() {
	if s.DirectSuffix == "" {
		s.DirectSuffix = DefaultDirectSuffix
	}
	if s.DirectUsers == nil {
		s.DirectUsers = []string{}
	}
	if s.DirectOverrides == nil {
		s.DirectOverrides = []DirectOverride{}
	}
	if s.Labels == nil {
		s.Labels = []string{}
	}
	if s.Role == "" {
		s.Role = "edge"
	}
	for _, field := range []*string{&s.Xray.LogLevel, &s.Xray.AccessLog, &s.Xray.API, &s.Xray.Stats, &s.Xray.Policy, &s.Mihomo.Mode, &s.Mihomo.LogLevel} {
		if *field == "" {
			*field = Inherit
		}
	}
	if s.Xray.Inbounds == nil {
		s.Xray.Inbounds = []Inbound{}
	}
	for index := range s.Xray.Inbounds {
		inbound := &s.Xray.Inbounds[index]
		if inbound.Users == nil {
			inbound.Users = []UserRef{}
		}
		if inbound.WSHeaders == nil {
			inbound.WSHeaders = map[string]string{}
		}
		if inbound.RealityServerNames == nil {
			inbound.RealityServerNames = []string{}
		}
		if inbound.RealityShortIDs == nil {
			inbound.RealityShortIDs = []string{}
		}
		if inbound.Protocol == "vless" {
			if inbound.Network == "" || inbound.Network == "raw" {
				inbound.Network = "tcp"
			}
			if inbound.Security == "" {
				inbound.Security = "reality"
			}
			if inbound.Flow == "" {
				inbound.Flow = "xtls-rprx-vision"
			}
			if inbound.RealityFingerprint == "" {
				inbound.RealityFingerprint = "chrome"
			}
		}
		if (inbound.Protocol == "socks5" || inbound.Protocol == "http") && inbound.AuthType == "" {
			inbound.AuthType = "noauth"
		}
	}
	s.Mihomo.Socks.Enabled = true
	for _, listener := range []*Listener{&s.Mihomo.Socks, &s.Mihomo.HTTP} {
		if listener.Auth == "" {
			listener.Auth = ListenerAuthInherit
		}
		if listener.Accounts == nil {
			listener.Accounts = []ListenerAccount{}
		}
	}
	if s.Mihomo.ProviderRefs == nil {
		s.Mihomo.ProviderRefs = []string{}
	}
	for index := range s.Mihomo.Providers {
		s.Mihomo.Providers[index].Normalize()
	}
	if s.Mihomo.Upstreams == nil {
		s.Mihomo.Upstreams = []Upstream{}
	}
	for index := range s.Mihomo.Upstreams {
		if s.Mihomo.Upstreams[index].IsInboundReference() && s.Mihomo.Upstreams[index].Profile == DefaultProfile {
			s.Mihomo.Upstreams[index].Profile = ""
		}
		if s.Mihomo.Upstreams[index].IsRemoteHostReference() && s.Mihomo.Upstreams[index].Profile == DefaultProfile {
			s.Mihomo.Upstreams[index].Profile = ""
		}
		if s.Mihomo.Upstreams[index].Enabled == nil {
			enabled := true
			s.Mihomo.Upstreams[index].Enabled = &enabled
		}
	}
	if s.Mihomo.Groups == nil {
		s.Mihomo.Groups = []Group{}
	}
	for index := range s.Mihomo.Groups {
		if s.Mihomo.Groups[index].Proxies == nil {
			s.Mihomo.Groups[index].Proxies = []string{}
		}
	}
	if s.Mihomo.Rules.Profile == "" {
		s.Mihomo.Rules.Profile = "default"
	}
	if s.Mihomo.Rules.Final == "" {
		s.Mihomo.Rules.Final = SelectGroup
	}
	if s.Mihomo.Rules.Extra == nil {
		s.Mihomo.Rules.Extra = []Rule{}
	}
}

// Normalize 补齐订阅来源的缺省字段。
func (p *Provider) Normalize() {
	if p.FetchMode == "" {
		p.FetchMode = "direct"
	}
	if p.Interval == 0 {
		p.Interval = 3600
	}
	if p.DirectNodes == nil {
		p.DirectNodes = []ProviderDirectNode{}
	}
}

// promoteInlineResources 将旧版内联在 Stack 里的 raw 上游和 providers 自动提升为全局资源引用。
func promoteInlineResources(d *Document) {
	for stackIdx := range d.Stacks {
		stack := &d.Stacks[stackIdx]
		for upIdx := range stack.Mihomo.Upstreams {
			up := &stack.Mihomo.Upstreams[upIdx]
			if up.Type != "raw" {
				continue
			}
			nodeName := uniquePromotedName(up.Name, stack.Name, func(name string) bool {
				return d.StandaloneNodeByName(name) >= 0
			})
			d.StandaloneNodes = append(d.StandaloneNodes, StandaloneNode{
				Name:   nodeName,
				Config: up.Config.Clone(),
			})
			up.Type = "node"
			up.Node = nodeName
			up.Config = RawMapping{}
		}
		if len(stack.Mihomo.Providers) == 0 {
			continue
		}
		for pIdx := range stack.Mihomo.Providers {
			provider := stack.Mihomo.Providers[pIdx]
			provider.Normalize()
			targetName := provider.Name
			if existingIdx := -1; provider.ID > 0 {
				existingIdx = d.ProviderByID(provider.ID)
				if existingIdx >= 0 {
					targetName = d.Providers[existingIdx].Name
				}
			}
			if provider.ID == 0 || d.ProviderByID(provider.ID) < 0 {
				targetName = uniquePromotedName(provider.Name, stack.Name, func(name string) bool {
					return d.ProviderByName(name) >= 0
				})
				if targetName != provider.Name {
					oldName := provider.Name
					provider.Name = targetName
					for gIdx := range stack.Mihomo.Groups {
						for uIdx, used := range stack.Mihomo.Groups[gIdx].Use {
							if used == oldName {
								stack.Mihomo.Groups[gIdx].Use[uIdx] = targetName
							}
						}
					}
				}
				d.Providers = append(d.Providers, provider)
			}
			if targetName != "" && !containsString(stack.Mihomo.ProviderRefs, targetName) {
				stack.Mihomo.ProviderRefs = append(stack.Mihomo.ProviderRefs, targetName)
			}
		}
		stack.Mihomo.Providers = nil
	}
}

func uniquePromotedName(base, stackName string, taken func(string) bool) string {
	if base != "" && !taken(base) {
		return base
	}
	candidate := stackName + "-" + base
	if base == "" {
		candidate = stackName + "-item"
	}
	if !taken(candidate) {
		return candidate
	}
	for suffix := 2; ; suffix++ {
		next := fmt.Sprintf("%s-%d", candidate, suffix)
		if !taken(next) {
			return next
		}
	}
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

// Normalize 补齐远端主机的空列表与默认值。
func (h *RemoteHost) Normalize() {
	if h.SSHPort == 0 {
		h.SSHPort = 22
	}
	if h.SSHUser == "" {
		h.SSHUser = "root"
	}
	if h.Port == 0 {
		h.Port = 443
	}
	if h.APIPort == 0 {
		h.APIPort = 18080
	}
	if h.LogLevel == "" {
		h.LogLevel = "warning"
	}
	if h.Protocol == "vmess" {
		if h.TLSMode == "" {
			h.TLSMode = "nginx"
		}
		if h.WSPath == "" {
			h.WSPath = "/vmess-websocket"
		}
		if h.LocalPort == 0 {
			h.LocalPort = 10086
		}
		if h.Server == "" && h.Domain != "" {
			h.Server = h.Domain
		}
		if h.InboundTag == "" {
			h.InboundTag = "vmess-websocket"
		}
	}
	if h.Protocol == "vless" {
		if h.ListenMode == "" {
			h.ListenMode = "dual"
		}
		if h.Flow == "" {
			h.Flow = "xtls-rprx-vision"
		}
		if h.RealityDest == "" {
			h.RealityDest = "www.microsoft.com:443"
		}
		if len(h.RealityServerNames) == 0 {
			h.RealityServerNames = []string{"www.microsoft.com"}
		}
		if h.RealityFingerprint == "" {
			h.RealityFingerprint = "chrome"
		}
		if h.InboundTag == "" {
			h.InboundTag = "vless-reality"
		}
		if h.Server == "" && h.SSHHost != "" {
			h.Server = h.SSHHost
		}
	}
	if h.RealityServerNames == nil {
		h.RealityServerNames = []string{}
	}
	if h.RealityShortIDs == nil {
		h.RealityShortIDs = []string{}
	}
	if h.PreservedInbounds == nil {
		h.PreservedInbounds = []RawMapping{}
	}
	if h.Users == nil {
		h.Users = []UserRef{}
	}
	if h.Clients == nil {
		h.Clients = []RemoteHostClient{}
	}
}
