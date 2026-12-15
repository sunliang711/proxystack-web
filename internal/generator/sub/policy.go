package sub

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultRuleSetBaseURL 是内置规则集默认的源站前缀。
	DefaultRuleSetBaseURL = "https://pub-dd72fbc6e3904a7faf46f1599a3a4f6c.r2.dev"

	// TokenRegionGroups 在代理组 proxies 或分组排序中展开为地区自动分组。
	TokenRegionGroups = "@region_groups"
	// TokenAllProxies 在代理组 proxies 中展开为用户的全部代理节点名。
	TokenAllProxies = "@all_proxies"

	rulePlacementPrepend = "prepend"
	rulePlacementAppend  = "append"
)

// Customization 保存三种订阅格式的结构化精细配置（增量覆盖）。
type Customization struct {
	Clash   FormatPolicy `json:"clash,omitempty" yaml:"clash,omitempty"`
	Premium FormatPolicy `json:"premium,omitempty" yaml:"premium,omitempty"`
	Surge   FormatPolicy `json:"surge,omitempty" yaml:"surge,omitempty"`
}

// FormatPolicy 描述单一订阅格式的精细化控制覆盖层；全空时等价于内置默认清单。
type FormatPolicy struct {
	HeaderOverride string             `json:"header_override,omitempty" yaml:"header_override,omitempty"`
	TestURL        string             `json:"test_url,omitempty" yaml:"test_url,omitempty"`
	RuleSetBaseURL string             `json:"rule_set_base_url,omitempty" yaml:"rule_set_base_url,omitempty"`
	FinalTarget    string             `json:"final_target,omitempty" yaml:"final_target,omitempty"`
	RegionGroups   RegionGroupsConfig `json:"region_groups,omitempty" yaml:"region_groups,omitempty"`

	DisabledExtraProxies []string         `json:"disabled_extra_proxies,omitempty" yaml:"disabled_extra_proxies,omitempty"`
	EnabledExtraProxies  []string         `json:"enabled_extra_proxies,omitempty" yaml:"enabled_extra_proxies,omitempty"`
	ExtraProxyOverrides  []ExtraProxySpec `json:"extra_proxy_overrides,omitempty" yaml:"extra_proxy_overrides,omitempty"`
	CustomExtraProxies   []ExtraProxySpec `json:"custom_extra_proxies,omitempty" yaml:"custom_extra_proxies,omitempty"`

	DisabledGroups []string         `json:"disabled_groups,omitempty" yaml:"disabled_groups,omitempty"`
	EnabledGroups  []string         `json:"enabled_groups,omitempty" yaml:"enabled_groups,omitempty"`
	GroupOverrides []ProxyGroupSpec `json:"group_overrides,omitempty" yaml:"group_overrides,omitempty"`
	CustomGroups   []ProxyGroupSpec `json:"custom_groups,omitempty" yaml:"custom_groups,omitempty"`
	GroupOrder     []string         `json:"group_order,omitempty" yaml:"group_order,omitempty"`

	DisabledRuleProviders []string           `json:"disabled_rule_providers,omitempty" yaml:"disabled_rule_providers,omitempty"`
	RuleProviderOverrides []RuleProviderSpec `json:"rule_provider_overrides,omitempty" yaml:"rule_provider_overrides,omitempty"`
	CustomRuleProviders   []RuleProviderSpec `json:"custom_rule_providers,omitempty" yaml:"custom_rule_providers,omitempty"`

	DisabledRules []string       `json:"disabled_rules,omitempty" yaml:"disabled_rules,omitempty"`
	EnabledRules  []string       `json:"enabled_rules,omitempty" yaml:"enabled_rules,omitempty"`
	RuleOverrides []RuleOverride `json:"rule_overrides,omitempty" yaml:"rule_overrides,omitempty"`
	CustomRules   []RuleSpec     `json:"custom_rules,omitempty" yaml:"custom_rules,omitempty"`
	RuleOrder     []string       `json:"rule_order,omitempty" yaml:"rule_order,omitempty"`
}

// RegionGroupsConfig 控制自动生成的地区分组（如 🇭🇰 香港节点）。
type RegionGroupsConfig struct {
	Enabled   *bool  `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	URL       string `json:"url,omitempty" yaml:"url,omitempty"`
	Interval  int    `json:"interval,omitempty" yaml:"interval,omitempty"`
	Tolerance int    `json:"tolerance,omitempty" yaml:"tolerance,omitempty"`
	Timeout   int    `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Comment   string `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// ExtraProxySpec 描述内置或自定义的静态代理（如 Surge 的 wgHome/ts，Mihomo 的 tailscale 节点）。
type ExtraProxySpec struct {
	ID           string         `json:"id" yaml:"id"`
	Name         string         `json:"name" yaml:"name"`
	Type         string         `json:"type" yaml:"type"`
	SectionName  string         `json:"section_name,omitempty" yaml:"section_name,omitempty"`
	SectionLines []string       `json:"section_lines,omitempty" yaml:"section_lines,omitempty"`
	Options      map[string]any `json:"options,omitempty" yaml:"options,omitempty"`
	RawLine      string         `json:"raw_line,omitempty" yaml:"raw_line,omitempty"`
	Comment      string         `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// ProxyGroupSpec 描述一个策略组（支持 @region_groups 与 @all_proxies 动态占位符）。
type ProxyGroupSpec struct {
	Name      string   `json:"name" yaml:"name"`
	Type      string   `json:"type" yaml:"type"`
	Proxies   []string `json:"proxies" yaml:"proxies"`
	URL       string   `json:"url,omitempty" yaml:"url,omitempty"`
	Interval  int      `json:"interval,omitempty" yaml:"interval,omitempty"`
	Tolerance int      `json:"tolerance,omitempty" yaml:"tolerance,omitempty"`
	Timeout   int      `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Strategy  string   `json:"strategy,omitempty" yaml:"strategy,omitempty"`
	Icon      string   `json:"icon,omitempty" yaml:"icon,omitempty"`
	Comment   string   `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// RuleProviderSpec 描述 Clash Premium/Mihomo 的 rule-provider。
type RuleProviderSpec struct {
	Name     string `json:"name" yaml:"name"`
	Behavior string `json:"behavior,omitempty" yaml:"behavior,omitempty"`
	Type     string `json:"type,omitempty" yaml:"type,omitempty"`
	URL      string `json:"url,omitempty" yaml:"url,omitempty"`
	Path     string `json:"path,omitempty" yaml:"path,omitempty"`
	Interval int    `json:"interval,omitempty" yaml:"interval,omitempty"`
	Comment  string `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// RuleSpec 描述用户自定义规则。
type RuleSpec struct {
	ID        string `json:"id" yaml:"id"`
	Rule      string `json:"rule" yaml:"rule"`
	Placement string `json:"placement,omitempty" yaml:"placement,omitempty"`
	Comment   string `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// RuleOverride 覆盖一条内置规则或内置规则包。
type RuleOverride struct {
	ID      string `json:"id" yaml:"id"`
	Rule    string `json:"rule,omitempty" yaml:"rule,omitempty"`
	Target  string `json:"target,omitempty" yaml:"target,omitempty"`
	Comment string `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// BuiltinExtraProxy 描述内置清单中的静态代理项及其默认启停状态。
type BuiltinExtraProxy struct {
	ExtraProxySpec `json:",inline" yaml:",inline"`
	DefaultEnabled bool `json:"default_enabled" yaml:"default_enabled"`
}

// BuiltinProxyGroup 描述内置清单中的代理组及其默认启停状态。
type BuiltinProxyGroup struct {
	ProxyGroupSpec `json:",inline" yaml:",inline"`
	DefaultEnabled bool `json:"default_enabled" yaml:"default_enabled"`
}

// BuiltinRuleItem 描述内置清单中的单条规则或规则包摘要。
type BuiltinRuleItem struct {
	ID             string   `json:"id" yaml:"id"`
	Label          string   `json:"label" yaml:"label"`
	Rule           string   `json:"rule,omitempty" yaml:"rule,omitempty"`
	Target         string   `json:"target,omitempty" yaml:"target,omitempty"`
	Comment        string   `json:"comment,omitempty" yaml:"comment,omitempty"`
	DefaultEnabled bool     `json:"default_enabled" yaml:"default_enabled"`
	IsPack         bool     `json:"is_pack,omitempty" yaml:"is_pack,omitempty"`
	RuleCount      int      `json:"rule_count,omitempty" yaml:"rule_count,omitempty"`
	SampleRules    []string `json:"sample_rules,omitempty" yaml:"sample_rules,omitempty"`
	packRules      []string
}

// BuiltinManifest 是单个订阅格式的内置默认结构清单（供后端渲染与前端表单展示）。
type BuiltinManifest struct {
	Format                string              `json:"format"`
	SupportsRuleProviders bool                `json:"supports_rule_providers"`
	SupportsExtraProxies  bool                `json:"supports_extra_proxies"`
	DefaultHeader         string              `json:"default_header"`
	DefaultTestURL        string              `json:"default_test_url"`
	DefaultRuleSetBaseURL string              `json:"default_rule_set_base_url,omitempty"`
	DefaultFinalTarget    string              `json:"default_final_target"`
	DefaultRegionGroups   RegionGroupsConfig  `json:"default_region_groups"`
	ExtraProxies          []BuiltinExtraProxy `json:"extra_proxies"`
	ProxyGroups           []BuiltinProxyGroup `json:"proxy_groups"`
	GroupOrder            []string            `json:"group_order"`
	RuleProviders         []RuleProviderSpec  `json:"rule_providers"`
	Rules                 []BuiltinRuleItem   `json:"rules"`
}

// ResolvedPolicy 是内置清单与用户覆盖合并后的最终可执行策略。
type ResolvedPolicy struct {
	Format         string
	Header         string
	TestURL        string
	RuleSetBaseURL string
	FinalTarget    string
	RegionGroups   RegionGroupsConfig
	ExtraProxies   []ExtraProxySpec
	ProxyGroups    []ProxyGroupSpec
	GroupOrder     []string // 包含组名和可选的 TokenRegionGroups 槽位
	RuleProviders  []RuleProviderSpec
	Rules          []resolvedRuleItem
}

type resolvedRuleItem struct {
	ID      string
	Comment string
	Lines   []string
}

// IsZero 判断格式策略是否完全未做定制。
func (p FormatPolicy) IsZero() bool {
	return p.HeaderOverride == "" &&
		p.TestURL == "" &&
		p.RuleSetBaseURL == "" &&
		p.FinalTarget == "" &&
		p.RegionGroups.Enabled == nil &&
		p.RegionGroups.URL == "" &&
		p.RegionGroups.Interval == 0 &&
		p.RegionGroups.Tolerance == 0 &&
		p.RegionGroups.Timeout == 0 &&
		p.RegionGroups.Comment == "" &&
		len(p.DisabledExtraProxies) == 0 &&
		len(p.EnabledExtraProxies) == 0 &&
		len(p.ExtraProxyOverrides) == 0 &&
		len(p.CustomExtraProxies) == 0 &&
		len(p.DisabledGroups) == 0 &&
		len(p.EnabledGroups) == 0 &&
		len(p.GroupOverrides) == 0 &&
		len(p.CustomGroups) == 0 &&
		len(p.GroupOrder) == 0 &&
		len(p.DisabledRuleProviders) == 0 &&
		len(p.RuleProviderOverrides) == 0 &&
		len(p.CustomRuleProviders) == 0 &&
		len(p.DisabledRules) == 0 &&
		len(p.EnabledRules) == 0 &&
		len(p.RuleOverrides) == 0 &&
		len(p.CustomRules) == 0 &&
		len(p.RuleOrder) == 0
}

// IsZero 判断三种格式的精细定制是否全部为空。
func (c Customization) IsZero() bool {
	return c.Clash.IsZero() && c.Premium.IsZero() && c.Surge.IsZero()
}

// ForFormat 返回指定格式的精细定制策略。
func (c Customization) ForFormat(format string) FormatPolicy {
	switch format {
	case FormatPremium:
		return c.Premium
	case FormatSurge:
		return c.Surge
	default:
		return c.Clash
	}
}

// SetForFormat 设置指定格式的精细定制策略。
func (c *Customization) SetForFormat(format string, policy FormatPolicy) {
	switch format {
	case FormatPremium:
		c.Premium = policy
	case FormatSurge:
		c.Surge = policy
	default:
		c.Clash = policy
	}
}

// Normalize 确保切片字段非 nil，使 JSON 序列化稳定。
func (c *Customization) Normalize() {
	c.Clash.Normalize()
	c.Premium.Normalize()
	c.Surge.Normalize()
}

// Normalize 确保切片字段非 nil。
func (p *FormatPolicy) Normalize() {
	if p.DisabledExtraProxies == nil {
		p.DisabledExtraProxies = []string{}
	}
	if p.EnabledExtraProxies == nil {
		p.EnabledExtraProxies = []string{}
	}
	if p.ExtraProxyOverrides == nil {
		p.ExtraProxyOverrides = []ExtraProxySpec{}
	}
	if p.CustomExtraProxies == nil {
		p.CustomExtraProxies = []ExtraProxySpec{}
	}
	if p.DisabledGroups == nil {
		p.DisabledGroups = []string{}
	}
	if p.EnabledGroups == nil {
		p.EnabledGroups = []string{}
	}
	if p.GroupOverrides == nil {
		p.GroupOverrides = []ProxyGroupSpec{}
	}
	if p.CustomGroups == nil {
		p.CustomGroups = []ProxyGroupSpec{}
	}
	if p.GroupOrder == nil {
		p.GroupOrder = []string{}
	}
	if p.DisabledRuleProviders == nil {
		p.DisabledRuleProviders = []string{}
	}
	if p.RuleProviderOverrides == nil {
		p.RuleProviderOverrides = []RuleProviderSpec{}
	}
	if p.CustomRuleProviders == nil {
		p.CustomRuleProviders = []RuleProviderSpec{}
	}
	if p.DisabledRules == nil {
		p.DisabledRules = []string{}
	}
	if p.EnabledRules == nil {
		p.EnabledRules = []string{}
	}
	if p.RuleOverrides == nil {
		p.RuleOverrides = []RuleOverride{}
	}
	if p.CustomRules == nil {
		p.CustomRules = []RuleSpec{}
	}
	if p.RuleOrder == nil {
		p.RuleOrder = []string{}
	}
	for index := range p.ExtraProxyOverrides {
		normalizeExtraProxy(&p.ExtraProxyOverrides[index])
	}
	for index := range p.CustomExtraProxies {
		normalizeExtraProxy(&p.CustomExtraProxies[index])
	}
	for index := range p.GroupOverrides {
		if p.GroupOverrides[index].Proxies == nil {
			p.GroupOverrides[index].Proxies = []string{}
		}
	}
	for index := range p.CustomGroups {
		if p.CustomGroups[index].Proxies == nil {
			p.CustomGroups[index].Proxies = []string{}
		}
	}
}

func normalizeExtraProxy(ep *ExtraProxySpec) {
	if ep.SectionLines == nil {
		ep.SectionLines = []string{}
	}
	if ep.Options == nil {
		ep.Options = map[string]any{}
	}
}

// ResolvePolicy 将指定格式的内置清单与用户精细覆盖合并并校验。
func ResolvePolicy(format string, policy FormatPolicy) (*ResolvedPolicy, error) {
	manifest, err := GetBuiltinManifest(format)
	if err != nil {
		return nil, err
	}
	if err := validateOverlayInputs(format, manifest, policy); err != nil {
		return nil, err
	}

	resolved := &ResolvedPolicy{
		Format:         format,
		Header:         manifest.DefaultHeader,
		TestURL:        manifest.DefaultTestURL,
		RuleSetBaseURL: manifest.DefaultRuleSetBaseURL,
		FinalTarget:    manifest.DefaultFinalTarget,
		RegionGroups:   manifest.DefaultRegionGroups,
	}
	if strings.TrimSpace(policy.HeaderOverride) != "" {
		resolved.Header = strings.TrimRight(policy.HeaderOverride, "\n") + "\n"
	}
	if strings.TrimSpace(policy.TestURL) != "" {
		resolved.TestURL = strings.TrimSpace(policy.TestURL)
	}
	if strings.TrimSpace(policy.RuleSetBaseURL) != "" {
		resolved.RuleSetBaseURL = strings.TrimRight(strings.TrimSpace(policy.RuleSetBaseURL), "/")
	}
	if strings.TrimSpace(policy.FinalTarget) != "" {
		resolved.FinalTarget = strings.TrimSpace(policy.FinalTarget)
	}
	if policy.RegionGroups.Enabled != nil {
		v := *policy.RegionGroups.Enabled
		resolved.RegionGroups.Enabled = &v
	}
	if strings.TrimSpace(policy.RegionGroups.URL) != "" {
		resolved.RegionGroups.URL = strings.TrimSpace(policy.RegionGroups.URL)
	}
	if policy.RegionGroups.Interval > 0 {
		resolved.RegionGroups.Interval = policy.RegionGroups.Interval
	}
	if policy.RegionGroups.Tolerance > 0 {
		resolved.RegionGroups.Tolerance = policy.RegionGroups.Tolerance
	}
	if policy.RegionGroups.Timeout > 0 {
		resolved.RegionGroups.Timeout = policy.RegionGroups.Timeout
	}
	if strings.TrimSpace(policy.RegionGroups.Comment) != "" {
		resolved.RegionGroups.Comment = strings.TrimSpace(policy.RegionGroups.Comment)
	}

	resolved.ExtraProxies = resolveExtraProxies(manifest, policy)
	resolved.ProxyGroups, resolved.GroupOrder = resolveProxyGroups(manifest, policy, resolved.TestURL)
	resolved.RuleProviders = resolveRuleProviders(manifest, policy, resolved.RuleSetBaseURL)
	resolved.Rules = resolveRules(manifest, policy, resolved.RuleSetBaseURL)

	if err := validateResolvedPolicy(resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

// ValidateCustomization 校验三种格式的精细定制策略，返回按格式索引的错误。
func ValidateCustomization(c Customization) map[string]error {
	errs := map[string]error{}
	for _, item := range []struct {
		format string
		policy FormatPolicy
	}{
		{FormatClash, c.Clash},
		{FormatPremium, c.Premium},
		{FormatSurge, c.Surge},
	} {
		if item.policy.IsZero() {
			continue
		}
		if _, err := ResolvePolicy(item.format, item.policy); err != nil {
			errs[item.format] = err
		}
	}
	return errs
}

func validateOverlayInputs(format string, manifest BuiltinManifest, policy FormatPolicy) error {
	if policy.TestURL != "" && !isHTTPURL(policy.TestURL) {
		return fmt.Errorf("test_url must be an http(s) URL")
	}
	if policy.RuleSetBaseURL != "" && !isHTTPURL(policy.RuleSetBaseURL) {
		return fmt.Errorf("rule_set_base_url must be an http(s) URL")
	}
	if policy.RegionGroups.URL != "" && !isHTTPURL(policy.RegionGroups.URL) {
		return fmt.Errorf("region_groups.url must be an http(s) URL")
	}
	if policy.HeaderOverride != "" && format != FormatSurge {
		var parsed map[string]any
		if err := yaml.Unmarshal([]byte(policy.HeaderOverride), &parsed); err != nil || len(parsed) == 0 {
			return fmt.Errorf("header_override must be valid YAML mapping")
		}
	}

	builtinExtra := map[string]bool{}
	for _, item := range manifest.ExtraProxies {
		builtinExtra[item.ID] = true
	}
	for _, item := range policy.ExtraProxyOverrides {
		if !builtinExtra[item.ID] {
			return fmt.Errorf("extra_proxy_overrides references unknown built-in extra proxy %q", item.ID)
		}
	}
	for _, item := range policy.CustomExtraProxies {
		if item.ID == "" {
			return fmt.Errorf("custom extra proxy id is required")
		}
		if builtinExtra[item.ID] {
			return fmt.Errorf("custom extra proxy id %q conflicts with built-in extra proxy", item.ID)
		}
	}

	builtinGroups := map[string]bool{}
	for _, item := range manifest.ProxyGroups {
		builtinGroups[item.Name] = true
	}
	for _, item := range policy.GroupOverrides {
		if !builtinGroups[item.Name] {
			return fmt.Errorf("group_overrides references unknown built-in group %q", item.Name)
		}
	}
	for _, item := range policy.CustomGroups {
		if item.Name == "" {
			return fmt.Errorf("custom group name is required")
		}
		if builtinGroups[item.Name] {
			return fmt.Errorf("custom group %q conflicts with built-in group", item.Name)
		}
	}

	builtinProviders := map[string]bool{}
	for _, item := range manifest.RuleProviders {
		builtinProviders[item.Name] = true
	}
	if !manifest.SupportsRuleProviders && (len(policy.RuleProviderOverrides) > 0 || len(policy.CustomRuleProviders) > 0 || len(policy.DisabledRuleProviders) > 0) {
		return fmt.Errorf("format %s does not support rule-providers", format)
	}
	for _, item := range policy.RuleProviderOverrides {
		if !builtinProviders[item.Name] {
			return fmt.Errorf("rule_provider_overrides references unknown built-in rule provider %q", item.Name)
		}
	}
	for _, item := range policy.CustomRuleProviders {
		if item.Name == "" {
			return fmt.Errorf("custom rule provider name is required")
		}
		if builtinProviders[item.Name] {
			return fmt.Errorf("custom rule provider %q conflicts with built-in rule provider", item.Name)
		}
	}

	builtinRules := map[string]bool{}
	for _, item := range manifest.Rules {
		builtinRules[item.ID] = true
	}
	for _, item := range policy.RuleOverrides {
		if !builtinRules[item.ID] {
			return fmt.Errorf("rule_overrides references unknown built-in rule %q", item.ID)
		}
	}
	seenCustomRules := map[string]bool{}
	for _, item := range policy.CustomRules {
		if item.ID == "" {
			return fmt.Errorf("custom rule id is required")
		}
		if builtinRules[item.ID] || seenCustomRules[item.ID] {
			return fmt.Errorf("duplicate rule id %q", item.ID)
		}
		seenCustomRules[item.ID] = true
		if item.Placement != "" && item.Placement != rulePlacementPrepend && item.Placement != rulePlacementAppend {
			return fmt.Errorf("custom rule %q placement must be prepend or append", item.ID)
		}
	}
	return nil
}

func resolveExtraProxies(manifest BuiltinManifest, policy FormatPolicy) []ExtraProxySpec {
	disabled := toSet(policy.DisabledExtraProxies)
	enabled := toSet(policy.EnabledExtraProxies)
	overrides := map[string]ExtraProxySpec{}
	for _, item := range policy.ExtraProxyOverrides {
		overrides[item.ID] = item
	}
	result := make([]ExtraProxySpec, 0, len(manifest.ExtraProxies)+len(policy.CustomExtraProxies))
	for _, item := range manifest.ExtraProxies {
		isEnabled := item.DefaultEnabled
		if enabled[item.ID] {
			isEnabled = true
		}
		if disabled[item.ID] {
			isEnabled = false
		}
		if !isEnabled {
			continue
		}
		spec := cloneExtraProxy(item.ExtraProxySpec)
		if ov, ok := overrides[item.ID]; ok {
			spec = mergeExtraProxy(spec, ov)
		}
		result = append(result, spec)
	}
	for _, item := range policy.CustomExtraProxies {
		result = append(result, cloneExtraProxy(item))
	}
	return result
}

func mergeExtraProxy(base, ov ExtraProxySpec) ExtraProxySpec {
	if ov.Name != "" {
		base.Name = ov.Name
	}
	if ov.Type != "" {
		base.Type = ov.Type
	}
	if ov.SectionName != "" {
		base.SectionName = ov.SectionName
	}
	if len(ov.SectionLines) > 0 {
		base.SectionLines = append([]string(nil), ov.SectionLines...)
	}
	if len(ov.Options) > 0 {
		merged := make(map[string]any, len(base.Options)+len(ov.Options))
		for k, v := range base.Options {
			merged[k] = v
		}
		for k, v := range ov.Options {
			merged[k] = v
		}
		base.Options = merged
	}
	if ov.RawLine != "" {
		base.RawLine = ov.RawLine
	}
	if strings.TrimSpace(ov.Comment) != "" {
		base.Comment = strings.TrimSpace(ov.Comment)
	}
	return base
}

func cloneExtraProxy(item ExtraProxySpec) ExtraProxySpec {
	out := item
	out.SectionLines = append([]string(nil), item.SectionLines...)
	if item.Options != nil {
		out.Options = make(map[string]any, len(item.Options))
		for k, v := range item.Options {
			out.Options[k] = v
		}
	}
	return out
}

func resolveProxyGroups(manifest BuiltinManifest, policy FormatPolicy, testURL string) ([]ProxyGroupSpec, []string) {
	disabled := toSet(policy.DisabledGroups)
	enabled := toSet(policy.EnabledGroups)
	overrides := map[string]ProxyGroupSpec{}
	for _, item := range policy.GroupOverrides {
		overrides[item.Name] = item
	}

	byName := map[string]ProxyGroupSpec{}
	defaultOrder := make([]string, 0, len(manifest.GroupOrder)+len(policy.CustomGroups))
	seenOrder := map[string]bool{}

	for _, item := range manifest.ProxyGroups {
		isEnabled := item.DefaultEnabled
		if enabled[item.Name] {
			isEnabled = true
		}
		if disabled[item.Name] {
			isEnabled = false
		}
		if !isEnabled {
			continue
		}
		spec := cloneProxyGroup(item.ProxyGroupSpec)
		if ov, ok := overrides[item.Name]; ok {
			spec = mergeProxyGroup(spec, ov)
		}
		if spec.URL == "" && (spec.Type == "url-test" || spec.Type == "load-balance" || spec.Type == "fallback") {
			spec.URL = testURL
		}
		byName[spec.Name] = spec
	}
	for _, item := range policy.CustomGroups {
		spec := cloneProxyGroup(item)
		if spec.URL == "" && (spec.Type == "url-test" || spec.Type == "load-balance" || spec.Type == "fallback") {
			spec.URL = testURL
		}
		byName[spec.Name] = spec
	}

	for _, name := range manifest.GroupOrder {
		if name == TokenRegionGroups || byName[name].Name != "" {
			defaultOrder = append(defaultOrder, name)
			seenOrder[name] = true
		}
	}
	for _, item := range policy.CustomGroups {
		if !seenOrder[item.Name] {
			defaultOrder = append(defaultOrder, item.Name)
			seenOrder[item.Name] = true
		}
	}
	for _, item := range manifest.ProxyGroups {
		if byName[item.Name].Name != "" && !seenOrder[item.Name] {
			defaultOrder = append(defaultOrder, item.Name)
			seenOrder[item.Name] = true
		}
	}

	finalOrder := defaultOrder
	if len(policy.GroupOrder) > 0 {
		finalOrder = make([]string, 0, len(defaultOrder))
		used := map[string]bool{}
		for _, name := range policy.GroupOrder {
			if used[name] {
				continue
			}
			if name == TokenRegionGroups || byName[name].Name != "" {
				finalOrder = append(finalOrder, name)
				used[name] = true
			}
		}
		for _, name := range defaultOrder {
			if !used[name] {
				finalOrder = append(finalOrder, name)
				used[name] = true
			}
		}
	}

	groups := make([]ProxyGroupSpec, 0, len(byName))
	for _, name := range finalOrder {
		if name == TokenRegionGroups {
			continue
		}
		groups = append(groups, byName[name])
	}
	return groups, finalOrder
}

func mergeProxyGroup(base, ov ProxyGroupSpec) ProxyGroupSpec {
	if ov.Type != "" {
		base.Type = ov.Type
	}
	if ov.Proxies != nil {
		base.Proxies = append([]string(nil), ov.Proxies...)
	}
	if ov.URL != "" {
		base.URL = ov.URL
	}
	if ov.Interval > 0 {
		base.Interval = ov.Interval
	}
	if ov.Tolerance > 0 {
		base.Tolerance = ov.Tolerance
	}
	if ov.Timeout > 0 {
		base.Timeout = ov.Timeout
	}
	if ov.Strategy != "" {
		base.Strategy = ov.Strategy
	}
	if ov.Icon != "" {
		base.Icon = ov.Icon
	}
	if strings.TrimSpace(ov.Comment) != "" {
		base.Comment = strings.TrimSpace(ov.Comment)
	}
	return base
}

func cloneProxyGroup(item ProxyGroupSpec) ProxyGroupSpec {
	out := item
	out.Proxies = append([]string(nil), item.Proxies...)
	return out
}

func resolveRuleProviders(manifest BuiltinManifest, policy FormatPolicy, baseURL string) []RuleProviderSpec {
	if !manifest.SupportsRuleProviders {
		return nil
	}
	disabled := toSet(policy.DisabledRuleProviders)
	overrides := map[string]RuleProviderSpec{}
	for _, item := range policy.RuleProviderOverrides {
		overrides[item.Name] = item
	}
	result := make([]RuleProviderSpec, 0, len(manifest.RuleProviders)+len(policy.CustomRuleProviders))
	for _, item := range manifest.RuleProviders {
		if disabled[item.Name] {
			continue
		}
		spec := item
		if baseURL != "" && baseURL != DefaultRuleSetBaseURL {
			spec.URL = rewriteRuleSetURL(spec.URL, baseURL)
		}
		if ov, ok := overrides[item.Name]; ok {
			if ov.Behavior != "" {
				spec.Behavior = ov.Behavior
			}
			if ov.Type != "" {
				spec.Type = ov.Type
			}
			if ov.URL != "" {
				spec.URL = ov.URL
			}
			if ov.Path != "" {
				spec.Path = ov.Path
			}
			if ov.Interval > 0 {
				spec.Interval = ov.Interval
			}
			if strings.TrimSpace(ov.Comment) != "" {
				spec.Comment = strings.TrimSpace(ov.Comment)
			}
		}
		result = append(result, spec)
	}
	result = append(result, policy.CustomRuleProviders...)
	return result
}

func resolveRules(manifest BuiltinManifest, policy FormatPolicy, baseURL string) []resolvedRuleItem {
	disabled := toSet(policy.DisabledRules)
	enabled := toSet(policy.EnabledRules)
	overrides := map[string]RuleOverride{}
	for _, item := range policy.RuleOverrides {
		overrides[item.ID] = item
	}

	byID := map[string]resolvedRuleItem{}
	builtinOrder := make([]string, 0, len(manifest.Rules))

	for _, item := range manifest.Rules {
		isEnabled := item.DefaultEnabled
		if enabled[item.ID] {
			isEnabled = true
		}
		if disabled[item.ID] {
			isEnabled = false
		}
		if !isEnabled {
			continue
		}
		ov, hasOv := overrides[item.ID]
		var lines []string
		if item.IsPack {
			lines = append([]string(nil), item.packRules...)
			if hasOv && ov.Target != "" {
				for index := range lines {
					lines[index] = replaceRuleTarget(lines[index], ov.Target)
				}
			}
		} else {
			line := item.Rule
			if baseURL != "" && baseURL != DefaultRuleSetBaseURL {
				line = rewriteRuleSetRuleURL(line, baseURL)
			}
			if hasOv && ov.Rule != "" {
				line = ov.Rule
			}
			if hasOv && ov.Target != "" {
				line = replaceRuleTarget(line, ov.Target)
			}
			lines = []string{line}
		}
		comment := item.Comment
		if hasOv && ov.Comment != "" {
			comment = ov.Comment
		}
		byID[item.ID] = resolvedRuleItem{ID: item.ID, Comment: comment, Lines: lines}
		builtinOrder = append(builtinOrder, item.ID)
	}

	prependOrder := make([]string, 0)
	appendOrder := make([]string, 0)
	for _, item := range policy.CustomRules {
		byID[item.ID] = resolvedRuleItem{ID: item.ID, Comment: item.Comment, Lines: []string{strings.TrimSpace(item.Rule)}}
		if item.Placement == rulePlacementAppend {
			appendOrder = append(appendOrder, item.ID)
		} else {
			prependOrder = append(prependOrder, item.ID)
		}
	}

	defaultOrder := make([]string, 0, len(prependOrder)+len(builtinOrder)+len(appendOrder))
	defaultOrder = append(defaultOrder, prependOrder...)
	defaultOrder = append(defaultOrder, builtinOrder...)
	defaultOrder = append(defaultOrder, appendOrder...)

	finalOrder := defaultOrder
	if len(policy.RuleOrder) > 0 {
		finalOrder = make([]string, 0, len(defaultOrder))
		used := map[string]bool{}
		for _, id := range policy.RuleOrder {
			if used[id] {
				continue
			}
			if _, ok := byID[id]; ok {
				finalOrder = append(finalOrder, id)
				used[id] = true
			}
		}
		for _, id := range defaultOrder {
			if !used[id] {
				finalOrder = append(finalOrder, id)
				used[id] = true
			}
		}
	}

	resolved := make([]resolvedRuleItem, 0, len(finalOrder))
	for _, id := range finalOrder {
		resolved = append(resolved, byID[id])
	}
	return resolved
}

func validateResolvedPolicy(resolved *ResolvedPolicy) error {
	extraNames := map[string]bool{}
	extraIDs := map[string]bool{}
	for _, ep := range resolved.ExtraProxies {
		if ep.ID == "" || ep.Name == "" {
			return fmt.Errorf("extra proxy id and name are required")
		}
		if extraIDs[ep.ID] {
			return fmt.Errorf("duplicate extra proxy id %q", ep.ID)
		}
		if extraNames[ep.Name] {
			return fmt.Errorf("duplicate extra proxy name %q", ep.Name)
		}
		extraIDs[ep.ID], extraNames[ep.Name] = true, true
		switch ep.Type {
		case "tailscale", "wireguard", "raw":
		default:
			return fmt.Errorf("extra proxy %q: unsupported type %q", ep.Name, ep.Type)
		}
		if resolved.Format == FormatSurge {
			if ep.Type == "raw" {
				if strings.TrimSpace(ep.RawLine) == "" {
					return fmt.Errorf("extra proxy %q: raw_line is required for type raw", ep.Name)
				}
			} else if strings.TrimSpace(ep.SectionName) == "" {
				return fmt.Errorf("extra proxy %q: section_name is required", ep.Name)
			}
		} else if len(ep.Options) == 0 && ep.Type != "tailscale" {
			return fmt.Errorf("extra proxy %q: options are required", ep.Name)
		}
	}

	groupMap := map[string]ProxyGroupSpec{}
	for _, g := range resolved.ProxyGroups {
		if strings.TrimSpace(g.Name) == "" {
			return fmt.Errorf("proxy group name is required")
		}
		if g.Name == TokenRegionGroups || g.Name == TokenAllProxies || isBuiltinPolicyTarget(g.Name) {
			return fmt.Errorf("proxy group name %q is reserved", g.Name)
		}
		if _, exists := groupMap[g.Name]; exists {
			return fmt.Errorf("duplicate proxy group %q", g.Name)
		}
		if extraNames[g.Name] {
			return fmt.Errorf("proxy group %q conflicts with extra proxy name", g.Name)
		}
		switch g.Type {
		case "select", "url-test", "load-balance", "fallback":
		default:
			return fmt.Errorf("proxy group %q: unsupported type %q", g.Name, g.Type)
		}
		if len(g.Proxies) == 0 {
			return fmt.Errorf("proxy group %q must contain at least one member", g.Name)
		}
		if g.Type != "select" && g.URL != "" && !isHTTPURL(g.URL) {
			return fmt.Errorf("proxy group %q: url must be an http(s) URL", g.Name)
		}
		if g.Interval < 0 || g.Tolerance < 0 || g.Timeout < 0 {
			return fmt.Errorf("proxy group %q: interval/tolerance/timeout must be non-negative", g.Name)
		}
		groupMap[g.Name] = g
	}

	for _, g := range resolved.ProxyGroups {
		for _, member := range g.Proxies {
			if member == "" {
				return fmt.Errorf("proxy group %q contains an empty member", g.Name)
			}
			if member == g.Name {
				return fmt.Errorf("proxy group %q cannot reference itself", g.Name)
			}
			if member == TokenRegionGroups || member == TokenAllProxies || isBuiltinPolicyTarget(member) {
				continue
			}
			if _, ok := groupMap[member]; ok {
				continue
			}
			if extraNames[member] {
				continue
			}
			return fmt.Errorf("proxy group %q references unknown or disabled member %q", g.Name, member)
		}
	}

	if err := detectGroupCycle(resolved.ProxyGroups, groupMap); err != nil {
		return err
	}

	providerNames := map[string]bool{}
	for _, p := range resolved.RuleProviders {
		if strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("rule provider name is required")
		}
		if providerNames[p.Name] {
			return fmt.Errorf("duplicate rule provider %q", p.Name)
		}
		providerNames[p.Name] = true
		if p.Type != "" && p.Type != "http" && p.Type != "file" {
			return fmt.Errorf("rule provider %q: unsupported type %q", p.Name, p.Type)
		}
		if p.Behavior != "" && p.Behavior != "classical" && p.Behavior != "domain" && p.Behavior != "ipcidr" {
			return fmt.Errorf("rule provider %q: unsupported behavior %q", p.Name, p.Behavior)
		}
		if (p.Type == "" || p.Type == "http") && !isHTTPURL(p.URL) {
			return fmt.Errorf("rule provider %q: url must be an http(s) URL", p.Name)
		}
		if p.Interval < 0 {
			return fmt.Errorf("rule provider %q: interval must be non-negative", p.Name)
		}
	}

	validTarget := func(target string) bool {
		if isBuiltinPolicyTarget(target) || extraNames[target] {
			return true
		}
		_, ok := groupMap[target]
		return ok
	}

	if !validTarget(resolved.FinalTarget) {
		return fmt.Errorf("final_target references unknown or disabled group %q", resolved.FinalTarget)
	}

	for _, item := range resolved.Rules {
		for _, line := range item.Lines {
			parts := splitRuleParts(line)
			if len(parts) < 2 {
				return fmt.Errorf("rule %q (%s) must contain comma-separated fields", item.ID, line)
			}
			kind := strings.ToUpper(strings.TrimSpace(parts[0]))
			if kind == "MATCH" || kind == "FINAL" {
				return fmt.Errorf("rule %q should not include %s; configure final_target instead", item.ID, kind)
			}
			if kind == "RULE-SET" && resolved.Format == FormatPremium {
				if len(parts) < 3 {
					return fmt.Errorf("rule %q (%s): RULE-SET requires provider and target", item.ID, line)
				}
				provider := strings.TrimSpace(parts[1])
				if !providerNames[provider] {
					return fmt.Errorf("rule %q references unknown or disabled rule-provider %q", item.ID, provider)
				}
			}
			target, ok := ruleTarget(line)
			if !ok {
				return fmt.Errorf("rule %q (%s) is missing a target policy", item.ID, line)
			}
			if !validTarget(target) {
				return fmt.Errorf("rule %q (%s) references unknown or disabled target %q", item.ID, line, target)
			}
		}
	}
	return nil
}

func detectGroupCycle(groups []ProxyGroupSpec, groupMap map[string]ProxyGroupSpec) error {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := map[string]int{}
	var dfs func(name string) error
	dfs = func(name string) error {
		state[name] = visiting
		for _, member := range groupMap[name].Proxies {
			if _, isGroup := groupMap[member]; !isGroup {
				continue
			}
			switch state[member] {
			case visiting:
				return fmt.Errorf("proxy groups contain a cycle involving %q and %q", name, member)
			case unvisited:
				if err := dfs(member); err != nil {
					return err
				}
			}
		}
		state[name] = visited
		return nil
	}
	for _, g := range groups {
		if state[g.Name] == unvisited {
			if err := dfs(g.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func isBuiltinPolicyTarget(name string) bool {
	switch name {
	case "DIRECT", "REJECT", "REJECT-DROP", "PASS":
		return true
	default:
		return false
	}
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func toSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		if item != "" {
			set[item] = true
		}
	}
	return set
}

func rewriteRuleSetURL(rawURL string, baseURL string) string {
	if strings.HasPrefix(rawURL, DefaultRuleSetBaseURL) {
		return baseURL + strings.TrimPrefix(rawURL, DefaultRuleSetBaseURL)
	}
	return rawURL
}

func rewriteRuleSetRuleURL(line string, baseURL string) string {
	parts := splitRuleParts(line)
	if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") {
		parts[1] = rewriteRuleSetURL(strings.TrimSpace(parts[1]), baseURL)
		return strings.Join(parts, ",")
	}
	return line
}

func splitRuleParts(line string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, line[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, line[start:])
	return parts
}

func isRuleTrailingFlag(token string) bool {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "no-resolve", "extended-matching", "src", "pre-resolve", "dns-failed":
		return true
	default:
		return false
	}
}

func ruleTargetIndex(parts []string) int {
	if len(parts) < 2 {
		return -1
	}
	kind := strings.ToUpper(strings.TrimSpace(parts[0]))
	if kind == "MATCH" || kind == "FINAL" {
		return 1
	}
	idx := len(parts) - 1
	for idx > 1 && isRuleTrailingFlag(parts[idx]) {
		idx--
	}
	if idx < 2 && len(parts) >= 3 {
		return len(parts) - 1
	}
	if idx < 1 {
		return -1
	}
	return idx
}

func ruleTarget(line string) (string, bool) {
	parts := splitRuleParts(line)
	idx := ruleTargetIndex(parts)
	if idx < 0 || idx >= len(parts) {
		return "", false
	}
	target := strings.TrimSpace(parts[idx])
	return target, target != ""
}

func replaceRuleTarget(line string, newTarget string) string {
	parts := splitRuleParts(line)
	idx := ruleTargetIndex(parts)
	if idx < 0 || idx >= len(parts) {
		return line
	}
	// Preserve leading space if the built-in line had one (e.g. ", Apple").
	leadingSpace := ""
	if strings.HasPrefix(parts[idx], " ") {
		leadingSpace = " "
	}
	parts[idx] = leadingSpace + newTarget
	return strings.Join(parts, ",")
}

// Unused import guard for slices in case we need helpers later; keep clean.
var _ = slices.Contains[[]string, string]
