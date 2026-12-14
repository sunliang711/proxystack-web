import type { Schemas } from '../../api/client'

export type Format = 'clash' | 'premium' | 'surge'
export type FormatPolicy = Schemas['FormatPolicy']
export type FormatNotes = Schemas['FormatNotes']
export type NoteSection = 'groups' | 'rules' | 'rule_providers' | 'extra_proxies'
export type BuiltinManifest = Schemas['BuiltinManifest']
export type ExtraProxySpec = Schemas['ExtraProxySpec']
export type ProxyGroupSpec = Schemas['ProxyGroupSpec']
export type RuleProviderSpec = Schemas['RuleProviderSpec']
export type RuleSpec = Schemas['RuleSpec']
export type RuleOverride = Schemas['RuleOverride']

export const TOKEN_REGION_GROUPS = '@region_groups'
export const TOKEN_ALL_PROXIES = '@all_proxies'
export const DEFAULT_RULESET_BASE_URL = 'https://pub-dd72fbc6e3904a7faf46f1599a3a4f6c.r2.dev'

export interface ExtraProxyRow {
  id: string
  spec: ExtraProxySpec
  origin: 'builtin' | 'modified' | 'custom'
  enabled: boolean
  defaultEnabled: boolean
}

export interface ProxyGroupRow {
  key: string
  isRegionSlot: boolean
  spec: ProxyGroupSpec
  origin: 'builtin' | 'modified' | 'custom' | 'slot'
  enabled: boolean
  defaultEnabled: boolean
}

export interface RuleProviderRow {
  name: string
  spec: RuleProviderSpec
  origin: 'builtin' | 'modified' | 'custom'
  enabled: boolean
}

export interface RuleRow {
  id: string
  label: string
  rule: string
  target: string
  comment: string
  isPack: boolean
  ruleCount: number
  sampleRules: string[]
  origin: 'builtin' | 'modified' | 'custom'
  enabled: boolean
  defaultEnabled: boolean
  placement?: string
}

export function emptyFormatPolicy(): FormatPolicy {
  return {
    header_override: '',
    test_url: '',
    rule_set_base_url: '',
    final_target: '',
    region_groups: {},
    disabled_extra_proxies: [],
    enabled_extra_proxies: [],
    extra_proxy_overrides: [],
    custom_extra_proxies: [],
    disabled_groups: [],
    enabled_groups: [],
    group_overrides: [],
    custom_groups: [],
    group_order: [],
    disabled_rule_providers: [],
    rule_provider_overrides: [],
    custom_rule_providers: [],
    disabled_rules: [],
    enabled_rules: [],
    rule_overrides: [],
    custom_rules: [],
    rule_order: [],
  }
}

export function clonePolicy(policy?: FormatPolicy | null): FormatPolicy {
  const base = emptyFormatPolicy()
  if (!policy) return base
  return {
    ...base,
    ...JSON.parse(JSON.stringify(policy)),
    region_groups: { ...(policy.region_groups ?? {}) },
  }
}

export function isPolicyEmpty(policy?: FormatPolicy | null): boolean {
  if (!policy) return true
  const rg = policy.region_groups ?? {}
  return !(
    policy.header_override ||
    policy.test_url ||
    policy.rule_set_base_url ||
    policy.final_target ||
    rg.enabled !== undefined ||
    rg.url ||
    rg.interval ||
    rg.tolerance ||
    rg.timeout ||
    policy.disabled_extra_proxies?.length ||
    policy.enabled_extra_proxies?.length ||
    policy.extra_proxy_overrides?.length ||
    policy.custom_extra_proxies?.length ||
    policy.disabled_groups?.length ||
    policy.enabled_groups?.length ||
    policy.group_overrides?.length ||
    policy.custom_groups?.length ||
    policy.group_order?.length ||
    policy.disabled_rule_providers?.length ||
    policy.rule_provider_overrides?.length ||
    policy.custom_rule_providers?.length ||
    policy.disabled_rules?.length ||
    policy.enabled_rules?.length ||
    policy.rule_overrides?.length ||
    policy.custom_rules?.length ||
    policy.rule_order?.length
  )
}

export function policySignature(policy?: FormatPolicy | null): string {
  if (isPolicyEmpty(policy)) return '{}'
  return JSON.stringify(clonePolicy(policy))
}

export function countPolicyEdits(policy?: FormatPolicy | null): number {
  if (!policy) return 0
  const rg = policy.region_groups ?? {}
  return (
    (policy.header_override ? 1 : 0) +
    (policy.test_url ? 1 : 0) +
    (policy.rule_set_base_url ? 1 : 0) +
    (policy.final_target ? 1 : 0) +
    (rg.enabled !== undefined || rg.url || rg.interval || rg.tolerance || rg.timeout ? 1 : 0) +
    (policy.disabled_extra_proxies?.length ?? 0) +
    (policy.enabled_extra_proxies?.length ?? 0) +
    (policy.extra_proxy_overrides?.length ?? 0) +
    (policy.custom_extra_proxies?.length ?? 0) +
    (policy.disabled_groups?.length ?? 0) +
    (policy.enabled_groups?.length ?? 0) +
    (policy.group_overrides?.length ?? 0) +
    (policy.custom_groups?.length ?? 0) +
    (policy.group_order?.length ? 1 : 0) +
    (policy.disabled_rule_providers?.length ?? 0) +
    (policy.rule_provider_overrides?.length ?? 0) +
    (policy.custom_rule_providers?.length ?? 0) +
    (policy.disabled_rules?.length ?? 0) +
    (policy.enabled_rules?.length ?? 0) +
    (policy.rule_overrides?.length ?? 0) +
    (policy.custom_rules?.length ?? 0) +
    (policy.rule_order?.length ? 1 : 0)
  )
}

function toggleListEntry(list: string[], id: string, present: boolean): string[] {
  const next = list.filter((item) => item !== id)
  if (present) next.push(id)
  return next
}

export function resolveExtraProxies(manifest: BuiltinManifest, policy: FormatPolicy): ExtraProxyRow[] {
  const disabled = new Set(policy.disabled_extra_proxies ?? [])
  const enabled = new Set(policy.enabled_extra_proxies ?? [])
  const overrides = new Map((policy.extra_proxy_overrides ?? []).map((item) => [item.id, item]))
  const rows: ExtraProxyRow[] = []

  for (const item of manifest.extra_proxies) {
    let isEnabled = item.default_enabled
    if (enabled.has(item.id)) isEnabled = true
    if (disabled.has(item.id)) isEnabled = false
    const ov = overrides.get(item.id)
    const spec: ExtraProxySpec = ov
      ? {
          id: item.id,
          name: ov.name || item.name,
          type: ov.type || item.type,
          section_name: ov.section_name ?? item.section_name,
          section_lines: ov.section_lines?.length ? [...ov.section_lines] : [...(item.section_lines ?? [])],
          options: { ...(item.options ?? {}), ...(ov.options ?? {}) },
          raw_line: ov.raw_line ?? item.raw_line,
        }
      : {
          id: item.id,
          name: item.name,
          type: item.type,
          section_name: item.section_name,
          section_lines: [...(item.section_lines ?? [])],
          options: { ...(item.options ?? {}) },
          raw_line: item.raw_line,
        }
    rows.push({
      id: item.id,
      spec,
      origin: ov ? 'modified' : 'builtin',
      enabled: isEnabled,
      defaultEnabled: item.default_enabled,
    })
  }
  for (const custom of policy.custom_extra_proxies ?? []) {
    rows.push({
      id: custom.id,
      spec: { ...custom, section_lines: [...(custom.section_lines ?? [])], options: { ...(custom.options ?? {}) } },
      origin: 'custom',
      enabled: true,
      defaultEnabled: true,
    })
  }
  return rows
}

export function toggleExtraProxy(manifest: BuiltinManifest, policy: FormatPolicy, id: string, nextEnabled: boolean) {
  const builtin = manifest.extra_proxies.find((item) => item.id === id)
  if (!builtin) return
  policy.enabled_extra_proxies = toggleListEntry(policy.enabled_extra_proxies ?? [], id, nextEnabled && !builtin.default_enabled)
  policy.disabled_extra_proxies = toggleListEntry(policy.disabled_extra_proxies ?? [], id, !nextEnabled && builtin.default_enabled)
}

export function resolveProxyGroups(manifest: BuiltinManifest, policy: FormatPolicy): ProxyGroupRow[] {
  const disabled = new Set(policy.disabled_groups ?? [])
  const enabled = new Set(policy.enabled_groups ?? [])
  const overrides = new Map((policy.group_overrides ?? []).map((item) => [item.name, item]))

  const byKey = new Map<string, ProxyGroupRow>()
  for (const item of manifest.proxy_groups) {
    let isEnabled = item.default_enabled
    if (enabled.has(item.name)) isEnabled = true
    if (disabled.has(item.name)) isEnabled = false
    const ov = overrides.get(item.name)
    const spec: ProxyGroupSpec = ov
      ? {
          name: item.name,
          type: ov.type || item.type,
          proxies: ov.proxies ? [...ov.proxies] : [...item.proxies],
          url: ov.url ?? item.url,
          interval: ov.interval ?? item.interval,
          tolerance: ov.tolerance ?? item.tolerance,
          timeout: ov.timeout ?? item.timeout,
          strategy: ov.strategy ?? item.strategy,
          icon: ov.icon ?? item.icon,
        }
      : { ...item, proxies: [...item.proxies] }
    byKey.set(item.name, {
      key: item.name,
      isRegionSlot: false,
      spec,
      origin: ov ? 'modified' : 'builtin',
      enabled: isEnabled,
      defaultEnabled: item.default_enabled,
    })
  }

  for (const custom of policy.custom_groups ?? []) {
    byKey.set(custom.name, {
      key: custom.name,
      isRegionSlot: false,
      spec: { ...custom, proxies: [...custom.proxies] },
      origin: 'custom',
      enabled: true,
      defaultEnabled: true,
    })
  }

  if (manifest.group_order.includes(TOKEN_REGION_GROUPS) || policy.group_order?.includes(TOKEN_REGION_GROUPS)) {
    const regionEnabled = policy.region_groups?.enabled ?? manifest.default_region_groups.enabled ?? false
    byKey.set(TOKEN_REGION_GROUPS, {
      key: TOKEN_REGION_GROUPS,
      isRegionSlot: true,
      spec: { name: TOKEN_REGION_GROUPS, type: 'url-test', proxies: [] },
      origin: 'slot',
      enabled: regionEnabled,
      defaultEnabled: manifest.default_region_groups.enabled ?? false,
    })
  }

  const defaultOrder = [...manifest.group_order]
  for (const custom of policy.custom_groups ?? []) {
    if (!defaultOrder.includes(custom.name)) defaultOrder.push(custom.name)
  }
  for (const item of manifest.proxy_groups) {
    if (!defaultOrder.includes(item.name)) defaultOrder.push(item.name)
  }

  const orderedKeys = policy.group_order?.length ? [...policy.group_order] : [...defaultOrder]
  for (const k of defaultOrder) {
    if (!orderedKeys.includes(k)) orderedKeys.push(k)
  }

  const rows: ProxyGroupRow[] = []
  for (const key of orderedKeys) {
    const row = byKey.get(key)
    if (row) rows.push(row)
  }
  return rows
}

export function toggleProxyGroup(manifest: BuiltinManifest, policy: FormatPolicy, name: string, nextEnabled: boolean) {
  if (name === TOKEN_REGION_GROUPS) {
    policy.region_groups = { ...(policy.region_groups ?? {}), enabled: nextEnabled }
    return
  }
  const builtin = manifest.proxy_groups.find((item) => item.name === name)
  if (!builtin) return
  policy.enabled_groups = toggleListEntry(policy.enabled_groups ?? [], name, nextEnabled && !builtin.default_enabled)
  policy.disabled_groups = toggleListEntry(policy.disabled_groups ?? [], name, !nextEnabled && builtin.default_enabled)
}

export function resolveRuleProviders(manifest: BuiltinManifest, policy: FormatPolicy): RuleProviderRow[] {
  if (!manifest.supports_rule_providers) return []
  const disabled = new Set(policy.disabled_rule_providers ?? [])
  const overrides = new Map((policy.rule_provider_overrides ?? []).map((item) => [item.name, item]))
  const baseURL = (policy.rule_set_base_url || '').trim().replace(/\/+$/, '')

  const rows: RuleProviderRow[] = manifest.rule_providers.map((item) => {
    const ov = overrides.get(item.name)
    const defaultURL = baseURL && item.url?.startsWith(DEFAULT_RULESET_BASE_URL)
      ? baseURL + item.url.slice(DEFAULT_RULESET_BASE_URL.length)
      : item.url
    const spec: RuleProviderSpec = ov
      ? {
          name: item.name,
          behavior: ov.behavior || item.behavior,
          type: ov.type || item.type,
          url: ov.url || defaultURL,
          path: ov.path || item.path,
          interval: ov.interval || item.interval,
        }
      : { ...item, url: defaultURL }
    return {
      name: item.name,
      spec,
      origin: ov ? 'modified' : 'builtin',
      enabled: !disabled.has(item.name),
    }
  })

  for (const custom of policy.custom_rule_providers ?? []) {
    rows.push({
      name: custom.name,
      spec: { ...custom },
      origin: 'custom',
      enabled: true,
    })
  }
  return rows
}

export function resolveRules(manifest: BuiltinManifest, policy: FormatPolicy): RuleRow[] {
  const disabled = new Set(policy.disabled_rules ?? [])
  const enabled = new Set(policy.enabled_rules ?? [])
  const overrides = new Map((policy.rule_overrides ?? []).map((item) => [item.id, item]))
  const baseURL = (policy.rule_set_base_url || '').trim().replace(/\/+$/, '')

  const byID = new Map<string, RuleRow>()
  const builtinOrder: string[] = []

  for (const item of manifest.rules) {
    let isEnabled = item.default_enabled
    if (enabled.has(item.id)) isEnabled = true
    if (disabled.has(item.id)) isEnabled = false
    const ov = overrides.get(item.id)

    let rule = item.rule ?? ''
    if (baseURL && rule.toUpperCase().startsWith('RULE-SET,')) {
      const parts = rule.split(',')
      if (parts.length >= 3 && parts[1]?.trim().startsWith(DEFAULT_RULESET_BASE_URL)) {
        parts[1] = baseURL + parts[1].trim().slice(DEFAULT_RULESET_BASE_URL.length)
        rule = parts.join(',')
      }
    }
    if (ov?.rule) rule = ov.rule
    const target = ov?.target || item.target || extractRuleTarget(rule)
    const comment = ov?.comment ?? item.comment ?? ''

    byID.set(item.id, {
      id: item.id,
      label: item.label,
      rule,
      target,
      comment,
      isPack: !!item.is_pack,
      ruleCount: item.rule_count ?? (item.is_pack ? 0 : 1),
      sampleRules: item.sample_rules ?? [],
      origin: ov ? 'modified' : 'builtin',
      enabled: isEnabled,
      defaultEnabled: item.default_enabled,
    })
    builtinOrder.push(item.id)
  }

  const prependOrder: string[] = []
  const appendOrder: string[] = []
  for (const custom of policy.custom_rules ?? []) {
    byID.set(custom.id, {
      id: custom.id,
      label: custom.comment || custom.rule,
      rule: custom.rule,
      target: extractRuleTarget(custom.rule),
      comment: custom.comment ?? '',
      isPack: false,
      ruleCount: 1,
      sampleRules: [],
      origin: 'custom',
      enabled: true,
      defaultEnabled: true,
      placement: custom.placement || 'prepend',
    })
    if (custom.placement === 'append') appendOrder.push(custom.id)
    else prependOrder.push(custom.id)
  }

  const defaultOrder = [...prependOrder, ...builtinOrder, ...appendOrder]
  const orderedIDs = policy.rule_order?.length ? [...policy.rule_order] : [...defaultOrder]
  for (const id of defaultOrder) {
    if (!orderedIDs.includes(id)) orderedIDs.push(id)
  }

  const rows: RuleRow[] = []
  for (const id of orderedIDs) {
    const row = byID.get(id)
    if (row) rows.push(row)
  }
  return rows
}

export function toggleRule(manifest: BuiltinManifest, policy: FormatPolicy, id: string, nextEnabled: boolean) {
  const builtin = manifest.rules.find((item) => item.id === id)
  if (!builtin) return
  policy.enabled_rules = toggleListEntry(policy.enabled_rules ?? [], id, nextEnabled && !builtin.default_enabled)
  policy.disabled_rules = toggleListEntry(policy.disabled_rules ?? [], id, !nextEnabled && builtin.default_enabled)
}

export function extractRuleTarget(rule: string): string {
  const parts: string[] = []
  let depth = 0
  let start = 0
  for (let i = 0; i < rule.length; i++) {
    if (rule[i] === '(') depth++
    else if (rule[i] === ')' && depth > 0) depth--
    else if (rule[i] === ',' && depth === 0) {
      parts.push(rule.slice(start, i))
      start = i + 1
    }
  }
  parts.push(rule.slice(start))
  if (parts.length < 2) return ''
  const flags = new Set(['no-resolve', 'extended-matching', 'src', 'pre-resolve', 'dns-failed'])
  let idx = parts.length - 1
  while (idx > 1 && flags.has(parts[idx]!.trim().toLowerCase())) idx--
  return parts[idx]?.trim() ?? ''
}

export function moveArrayItem(list: string[], index: number, delta: number): string[] {
  const next = [...list]
  const target = index + delta
  if (index < 0 || index >= next.length || target < 0 || target >= next.length) return next
  const [item] = next.splice(index, 1)
  next.splice(target, 0, item!)
  return next
}

export function emptyFormatNotes(): FormatNotes {
  return { groups: {}, rules: {}, rule_providers: {}, extra_proxies: {} }
}

function cleanNoteRecord(input?: Record<string, string>): Record<string, string> {
  const entries = Object.entries(input ?? {})
    .map(([k, v]) => [k.trim(), v.trim()] as const)
    .filter(([k, v]) => k !== '' && v !== '')
    .sort(([a], [b]) => a.localeCompare(b))
  return Object.fromEntries(entries)
}

export function cloneFormatNotes(notes?: FormatNotes | null): FormatNotes {
  return {
    groups: { ...(notes?.groups ?? {}) },
    rules: { ...(notes?.rules ?? {}) },
    rule_providers: { ...(notes?.rule_providers ?? {}) },
    extra_proxies: { ...(notes?.extra_proxies ?? {}) },
  }
}

export function notesSignature(notes?: FormatNotes | null): string {
  return JSON.stringify({
    groups: cleanNoteRecord(notes?.groups),
    rules: cleanNoteRecord(notes?.rules),
    rule_providers: cleanNoteRecord(notes?.rule_providers),
    extra_proxies: cleanNoteRecord(notes?.extra_proxies),
  })
}

export function getNote(notes: FormatNotes | undefined, section: NoteSection, key: string): string {
  return notes?.[section]?.[key] ?? ''
}

export function setNote(notes: FormatNotes, section: NoteSection, key: string, value: string) {
  const map = (notes[section] ??= {})
  const trimmedKey = key.trim()
  const trimmedVal = value.trim()
  if (!trimmedKey || !trimmedVal) {
    delete map[key]
    if (trimmedKey) delete map[trimmedKey]
    return
  }
  map[trimmedKey] = trimmedVal
}

export function deleteNote(notes: FormatNotes, section: NoteSection, key: string) {
  if (notes[section]) delete notes[section]![key]
}

export function renameNote(notes: FormatNotes, section: NoteSection, oldKey: string, newKey: string, value: string) {
  if (oldKey && oldKey !== newKey) deleteNote(notes, section, oldKey)
  setNote(notes, section, newKey, value)
}

export function pruneCustomNotes(notes: FormatNotes, policy: FormatPolicy) {
  for (const item of policy.custom_groups ?? []) deleteNote(notes, 'groups', item.name)
  for (const item of policy.custom_rules ?? []) deleteNote(notes, 'rules', item.id)
  for (const item of policy.custom_rule_providers ?? []) deleteNote(notes, 'rule_providers', item.name)
  for (const item of policy.custom_extra_proxies ?? []) deleteNote(notes, 'extra_proxies', item.id)
}
