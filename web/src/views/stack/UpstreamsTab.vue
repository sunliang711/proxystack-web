<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  NAlert, NButton, NCard, NCascader, NCollapse, NCollapseItem, NDataTable, NDrawer, NDrawerContent, NForm, NFormItem, NInput,
  NPopconfirm, NRadioButton, NRadioGroup, NSelect, NSpace, NSwitch, NTag, NText, useMessage,
  type DataTableColumns,
} from 'naive-ui'
import { api, fieldState, hasErrorsUnder, problemMessage, type FormErrors, type Schemas } from '../../api/client'
import DirectOverrides from './DirectOverrides.vue'
import EntityLink from '../../components/EntityLink.vue'
import RemoteHostUpstreamSelect from '../../components/RemoteHostUpstreamSelect.vue'
import UserMultiPicker from '../../components/UserMultiPicker.vue'
import { isInboundReference } from '../../util/flow'

type Upstream = Schemas['Upstream']
type StandaloneNodeView = Schemas['StandaloneNodeView']
type GlobalProviderView = Schemas['GlobalProviderView']
type RawConfig = Record<string, unknown>

const props = defineProps<{ stack: Schemas['Stack']; summaries: Schemas['StackSummary'][]; users: Schemas['User'][]; errors: FormErrors }>()
const message = useMessage()

const standaloneNodes = ref<StandaloneNodeView[]>([])
const standaloneNodesLoaded = ref(false)
const globalProviders = ref<GlobalProviderView[]>([])

async function loadRefs() {
  try {
    const [nodesRes, providersRes] = await Promise.all([
      api.GET('/api/standalone-nodes'),
      api.GET('/api/providers'),
    ])
    if (nodesRes.data) {
      standaloneNodes.value = nodesRes.data
      standaloneNodesLoaded.value = true
    }
    if (providersRes.data) globalProviders.value = providersRes.data
  } catch {
    // 加载失败时保留已有列表，不阻断编辑。
  }
}

onMounted(() => {
  void loadRefs()
})

const standaloneNodesMap = computed(() => new Map(standaloneNodes.value.map((item) => [item.name, item])))
const standaloneNodeOptions = computed(() =>
  standaloneNodes.value.map((item) => {
    const cfg = (item.config ?? {}) as RawConfig
    const endpoint = [cfg.type, cfg.server ? `${cfg.server}:${cfg.port ?? ''}` : ''].filter(Boolean).join(' · ')
    return {
      label: endpoint ? `${item.name}（${endpoint}）` : item.name,
      value: item.name,
    }
  }),
)

const isStandaloneType = (type: Upstream['type'] | undefined) => type === 'node' || type === 'raw'

const directUsers = computed({
  get: () => props.stack.direct_users ?? [],
  set: (value: string[]) => {
    props.stack.direct_users = value
    const dropped = dropOverrides((override) => !value.includes(override.user))
    if (dropped) message.warning(`已同时移除 ${dropped} 条取消授权用户的单独覆盖，保存后生效`)
  },
})

/** 删除满足条件的直连覆盖，返回删除条数。 */
function dropOverrides(match: (override: Schemas['DirectOverride']) => boolean): number {
  const before = props.stack.direct_overrides ?? []
  const kept = before.filter((override) => !match(override))
  if (kept.length !== before.length) props.stack.direct_overrides = kept
  return before.length - kept.length
}

const directSuffix = computed({
  get: () => props.stack.direct_suffix ?? ' [DRT]',
  set: (value: string) => { props.stack.direct_suffix = value },
})
const directNameExample = computed(() => `${props.stack.name} vmess${directSourceCount.value > 1 ? ' · 上游名' : ''}${directSuffix.value || ' [DRT]'}`)
const externalCount = computed(() => props.stack.mihomo.upstreams.filter((upstream) => upstream.enabled !== false && isStandaloneType(upstream.type)).length)
const providerDirectCount = computed(() => {
  const refs = props.stack.mihomo.provider_refs ?? []
  if (refs.length && globalProviders.value.length) {
    const byName = new Map(globalProviders.value.map((item) => [item.name, item]))
    return refs.reduce((sum, name) => sum + (byName.get(name)?.direct_nodes?.length ?? 0), 0)
  }
  return (props.stack.mihomo.providers ?? []).reduce((sum, provider) => sum + (provider.direct_nodes?.length ?? 0), 0)
})
const directSourceCount = computed(() => externalCount.value + providerDirectCount.value)
const hasActiveRemoteHost = computed(() => props.stack.mihomo.upstreams.some((upstream) => upstream.enabled !== false && upstream.type === 'remote-host'))
const directDisabled = computed(() => directSourceCount.value === 0)

// 直连订阅默认折叠，出现校验错误时自动展开，切换 Stack 时恢复折叠。
const directHasErrors = computed(() =>
  hasErrorsUnder(props.errors, 'direct_users') ||
  hasErrorsUnder(props.errors, 'direct_suffix') ||
  hasErrorsUnder(props.errors, 'direct_overrides'),
)
const directExpanded = ref<string[]>(directHasErrors.value ? ['direct'] : [])
watch(() => props.errors, () => {
  if (directHasErrors.value && !directExpanded.value.includes('direct')) directExpanded.value = ['direct']
})
watch(() => props.stack.id, () => {
  editing.value = null
  directExpanded.value = directHasErrors.value ? ['direct'] : []
  void loadRefs()
})
const directSummary = computed(() => {
  const parts = [directUsers.value.length ? `已授权 ${directUsers.value.length} 人` : '未启用']
  const overrides = props.stack.direct_overrides?.length ?? 0
  if (overrides) parts.push(`${overrides} 条覆盖`)
  return parts.join(' · ')
})

const editing = ref<{ index: number; draft: Upstream } | null>(null)
const convertingIndex = ref<number | null>(null)
const convertingDraft = ref(false)

const rows = computed(() => props.stack.mihomo.upstreams.map((upstream, index) => ({ ...upstream, _index: index })))

function nodeEndpoint(row: Upstream): string {
  const config = ((row.type === 'node' ? standaloneNodesMap.value.get(row.node ?? '')?.config : row.config) ?? {}) as RawConfig
  if (!config.type && !config.server) return ''
  return `${config.type ?? '?'} ${config.server ?? ''}:${config.port ?? ''}`
}

const columns = computed<DataTableColumns<Upstream & { _index: number }>>(() => [
  {
    title: '名称',
    key: 'name',
    render: (row) =>
      h(NSpace, { size: 4, align: 'center' }, () => [
        row.enabled === false ? h(NText, { depth: 3 }, () => row.name) : row.name,
        row.enabled === false ? h(NTag, { size: 'small', bordered: false }, () => '已停用') : null,
        hasErrorsUnder(props.errors, `mihomo.upstreams[${row._index}]`) ? h(NTag, { size: 'small', type: 'error' }, () => '有错误') : null,
      ]),
  },
  { title: '类型', key: 'type', render: (row) => (isStandaloneType(row.type) ? '独立节点' : row.type === 'remote-host' ? '远端主机' : '引用 stack 入站') },
  {
    title: '目标',
    key: 'target',
    render: (row) => {
      if (row.type === 'remote-host') return h(NSpace, { vertical: true, size: 2 }, () => [
        h(NText, { strong: true }, () => row.remote_host || '—'),
        row.remote_client
          ? h(NText, { depth: 3 }, () => `[独立] ${row.remote_client}`)
          : row.user
            ? h(NText, { depth: 3 }, () => `${row.user} / ${row.profile || 'default'}`)
            : null,
      ])
      if (isInboundReference(row.type)) return h(NSpace, { vertical: true, size: 2 }, () => [
        h(EntityLink, { kind: 'stack', name: row.stack, label: `${row.stack}.${row.inbound}`, tab: 'inbounds', target: '_blank', rel: 'noopener' }),
        row.user ? h(NText, { depth: 3 }, () => `${row.user} / ${row.profile || 'default'}`) : null,
      ])
      const endpoint = nodeEndpoint(row)
      if (row.type === 'node') {
        return h(NSpace, { vertical: true, size: 2 }, () => [
          h(NText, { strong: true }, () => row.node || '—'),
          endpoint ? h(NText, { depth: 3 }, () => endpoint) : null,
        ])
      }
      return endpoint || '—'
    },
  },
  {
    title: '启用',
    key: 'enabled',
    width: 80,
    render: (row) =>
      h(NSwitch, {
        size: 'small',
        value: row.enabled !== false,
        'aria-label': `启用上游 ${row.name}`,
        onUpdateValue: (value: boolean) => setEnabled(row._index, value),
      }),
  },
  {
    title: '操作',
    key: 'actions',
    width: 240,
    render: (row) =>
      h(NSpace, { size: 4, wrap: false }, () => [
        row.type === 'remote-host'
          ? h(NButton, {
            size: 'small',
            loading: convertingIndex.value === row._index,
            disabled: convertingIndex.value !== null && convertingIndex.value !== row._index,
            onClick: () => convertRowToNode(row._index),
          }, () => '转为独立节点')
          : null,
        h(NButton, { size: 'small', onClick: () => open(row._index) }, () => '编辑'),
        h(NPopconfirm, { onPositiveClick: () => remove(row._index) }, {
          trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true }, () => '删除'),
          default: () => '删除上游，并从代理组中移除？',
        }),
      ]),
  },
])

function setEnabled(index: number, value: boolean) {
  props.stack.mihomo.upstreams[index].enabled = value
}

function remove(index: number) {
  const name = props.stack.mihomo.upstreams[index].name
  props.stack.mihomo.upstreams.splice(index, 1)
  for (const group of props.stack.mihomo.groups) {
    group.proxies = group.proxies.filter((proxy) => proxy !== name)
  }
  const dropped = dropOverrides((override) => override.upstream === name)
  if (dropped) message.warning(`已同时移除该上游的 ${dropped} 条直连覆盖，保存后生效`)
}

/** Open a draft without changing the stored reference type. */
function open(index: number) {
  const source: Upstream =
    index < props.stack.mihomo.upstreams.length
      ? props.stack.mihomo.upstreams[index]
      : { name: '', enabled: true, type: 'node', node: standaloneNodes.value[0]?.name ?? '', stack: '', inbound: '' }
  const draft: Upstream = JSON.parse(JSON.stringify(source))
  draft.enabled = draft.enabled !== false
  if (draft.type === 'raw') {
    draft.type = 'node'
    draft.node = draft.node || draft.name || ''
  }
  editing.value = { index, draft }
  syncReferenceUser()
}

/** 清空非独立节点字段并写入全局独立节点引用。 */
function applyStandaloneRef(target: Upstream, nodeName: string) {
  target.type = 'node'
  target.node = nodeName
  target.config = null
  target.stack = ''
  target.inbound = ''
  target.remote_host = ''
  target.remote_client = ''
  target.user = ''
  target.profile = ''
}

function upsertStandaloneNode(node: StandaloneNodeView) {
  const index = standaloneNodes.value.findIndex((item) => item.id === node.id || item.name === node.name)
  if (index >= 0) standaloneNodes.value[index] = node
  else standaloneNodes.value.push(node)
}

/** 请求后端将远端主机上游固化为全局独立节点并返回节点引用。 */
async function promoteRemoteHostUpstream(upstream: Pick<Upstream, 'name' | 'remote_host' | 'user' | 'profile' | 'remote_client'>): Promise<StandaloneNodeView | null> {
  const { data, error } = await api.POST('/api/remote-hosts/promote-upstream', {
    body: {
      name_hint: upstream.name || undefined,
      remote_host: upstream.remote_host ?? '',
      user: upstream.user || undefined,
      profile: upstream.profile || undefined,
      remote_client: upstream.remote_client || undefined,
    },
  })
  if (error || !data) {
    message.error(problemMessage(error, '转为独立节点失败'))
    return null
  }
  upsertStandaloneNode(data)
  return data
}

async function convertRowToNode(index: number) {
  const upstream = props.stack.mihomo.upstreams[index]
  if (!upstream || upstream.type !== 'remote-host') return
  convertingIndex.value = index
  const promoted = await promoteRemoteHostUpstream(upstream)
  convertingIndex.value = null
  if (!promoted) return
  applyStandaloneRef(upstream, promoted.name)
  message.success(`已转为独立节点「${promoted.name}」，保存后生效`)
}

async function convertDraftToNode() {
  if (!editing.value || editing.value.draft.type !== 'remote-host' || referenceMissing.value) return
  convertingDraft.value = true
  const promoted = await promoteRemoteHostUpstream(editing.value.draft)
  convertingDraft.value = false
  if (!promoted || !editing.value) return
  applyStandaloneRef(editing.value.draft, promoted.name)
  if (!editing.value.draft.name) editing.value.draft.name = promoted.name
  message.success(`已转为独立节点「${promoted.name}」，暂存并保存后生效`)
}

function selectStandaloneNode(value: string | null) {
  if (!editing.value) return
  editing.value.draft.node = value ?? ''
  if (value && !editing.value.draft.name) editing.value.draft.name = value
}

/** Stage the selected connection and discard fields from other upstream types. */
function confirm() {
  if (!editing.value || referenceMissing.value) return
  const { index, draft } = editing.value
  draft.config = null
  if (draft.type === 'node') {
    applyStandaloneRef(draft, (draft.node ?? '').trim())
  } else {
    draft.node = ''
  }
  if (index < props.stack.mihomo.upstreams.length) {
    const oldName = props.stack.mihomo.upstreams[index].name
    props.stack.mihomo.upstreams[index] = draft
    if (oldName && oldName !== draft.name) renameTarget(oldName, draft.name)
    // 改成引用其他 stack 入站或远端主机的上游不再生成直连节点，其覆盖一并删除。
    if (!isStandaloneType(draft.type)) {
      const dropped = dropOverrides((override) => override.upstream === oldName || override.upstream === draft.name)
      if (dropped) message.warning(`该上游不再是独立节点，已移除 ${dropped} 条直连覆盖，保存后生效`)
    }
  } else {
    props.stack.mihomo.upstreams.push(draft)
    const joined = joinGroups(draft.name)
    if (joined.length) message.success(`已加入代理组 ${joined.join('、')}，保存后生效`)
  }
  editing.value = null
}

const BUILTINS = ['DIRECT', 'REJECT']
const AUTO_TYPES = ['url-test', 'load-balance', 'fallback']

/**
 * 新增的上游自动加入代理组，返回加入的组名。有自动测速或负载均衡组时加入这些组，以及引用它们的 select 组；
 * 否则加入兜底规则指向的 select 组（默认是 AllProxy）。select 组里排在 DIRECT、REJECT 之前，
 * 原先只有 DIRECT 时新上游成为默认选择。
 */
function joinGroups(name: string): string[] {
  const groups = props.stack.mihomo.groups
  const autoGroups = new Set(groups.filter((group) => AUTO_TYPES.includes(group.type)).map((group) => group.name))
  let targets = groups.filter(
    (group) => autoGroups.has(group.name) || (group.type === 'select' && group.proxies.some((proxy) => autoGroups.has(proxy))),
  )
  if (!targets.length) {
    const fallback =
      groups.find((group) => group.type === 'select' && group.name === props.stack.mihomo.rules.final) ??
      groups.find((group) => group.type === 'select')
    targets = fallback ? [fallback] : []
  }
  for (const group of targets) {
    if (group.proxies.includes(name)) continue
    const position = group.type === 'select' ? group.proxies.findIndex((proxy) => BUILTINS.includes(proxy)) : -1
    if (position < 0) group.proxies.push(name)
    else group.proxies.splice(position, 0, name)
  }
  return targets.map((group) => group.name)
}

/** 上游改名时同步本 stack 内的组成员、规则目标和直连覆盖。 */
function renameTarget(oldName: string, newName: string) {
  for (const override of props.stack.direct_overrides ?? []) {
    if (override.upstream === oldName) override.upstream = newName
  }
  for (const group of props.stack.mihomo.groups) {
    group.proxies = group.proxies.map((p) => (p === oldName ? newName : p))
  }
  const rules = props.stack.mihomo.rules
  if (rules.final === oldName) rules.final = newName
  for (const rule of rules.extra) if (rule.target === oldName) rule.target = newName
}

/** 上游名与本 stack 其他上游或代理组重名时不能暂存，避免改名同步把引用并到另一个目标上。 */
const nameConflict = computed(() => {
  const current = editing.value
  if (!current?.draft.name) return false
  const name = current.draft.name
  return props.stack.mihomo.upstreams.some((upstream, index) => index !== current.index && upstream.name === name) ||
    props.stack.mihomo.groups.some((group) => group.name === name)
})

const selectedNode = computed(() => {
  const draft = editing.value?.draft
  if (!draft || draft.type !== 'node' || !draft.node) return null
  return standaloneNodesMap.value.get(draft.node) ?? null
})

const selectedNodeSummary = computed(() => {
  const cfg = (selectedNode.value?.config ?? {}) as RawConfig
  if (!cfg.type && !cfg.server) return ''
  return `${cfg.type ?? '?'} ${cfg.server ?? ''}:${cfg.port ?? ''}`
})

const referenceProtocols = ['socks5', 'http', 'vmess', 'vless', 'shadowsocks']
const upstreamType = computed({
  get: () => {
    const type = editing.value?.draft.type
    if (type === 'node' || type === 'raw') return 'node'
    if (type === 'remote-host') return 'remote-host'
    return 'xray-inbound'
  },
  set: (value: Upstream['type']) => {
    if (!editing.value) return
    editing.value.draft.type = value
    if (value !== 'node') {
      editing.value.draft.node = ''
    }
    if (value !== 'remote-host') {
      editing.value.draft.remote_host = ''
      editing.value.draft.remote_client = ''
    }
    if (value === 'remote-host' || value === 'node') {
      editing.value.draft.stack = ''
      editing.value.draft.inbound = ''
      if (value === 'node') {
        editing.value.draft.user = ''
        editing.value.draft.profile = ''
        if (!editing.value.draft.node && standaloneNodes.value.length) {
          editing.value.draft.node = standaloneNodes.value[0].name
        }
      }
    }
  },
})
const cascaderOptions = computed(() =>
  props.summaries
    .filter((s) => s.inbounds.some((i) => referenceProtocols.includes(i.protocol)))
    .map((s) => ({
      label: s.name,
      value: s.name,
      children: s.inbounds.filter((i) => referenceProtocols.includes(i.protocol)).map((i) => ({ label: `${i.name} · ${i.protocol}（${i.listen}:${i.port}）`, value: `${s.name}\u0000${i.name}` })),
    })),
)
const refValue = computed({
  get: () => (editing.value?.draft.stack ? `${editing.value.draft.stack}\u0000${editing.value.draft.inbound}` : null),
  set: (value: string | null) => {
    if (!editing.value) return
    const [stack, inbound] = (value ?? '').split('\u0000')
    editing.value.draft.stack = stack ?? ''
    editing.value.draft.inbound = inbound ?? ''
    // Promote legacy references only when the chosen protocol requires the generic type.
    if (editing.value.draft.type === 'xray-socks5' && referenceInbound.value && referenceInbound.value.protocol !== 'socks5') {
      editing.value.draft.type = 'xray-inbound'
    }
    editing.value.draft.user = ''
    editing.value.draft.profile = ''
    syncReferenceUser()
  },
})
const referenceInbound = computed(() => {
  const draft = editing.value?.draft
  return props.summaries.find((s) => s.name === draft?.stack)?.inbounds.find((inbound) => inbound.name === draft?.inbound)
})
const referenceUnavailable = computed(() => ['vmess', 'vless'].includes(referenceInbound.value?.protocol ?? '') && !referenceInbound.value?.users?.length
  ? `目标 ${referenceInbound.value?.protocol.toUpperCase()} 入站尚未配置用户，请先为目标入站添加用户。`
  : '')
const referenceNeedsUser = computed(() => {
  const inbound = referenceInbound.value
  return !!inbound && ['vmess', 'vless', 'shadowsocks'].includes(inbound.protocol) && !!inbound.users?.length
})
const referenceUserOptions = computed(() => (referenceInbound.value?.users ?? []).map((ref) => ({
  label: `${ref.user} / ${ref.profile || 'default'}`,
  value: `${ref.user}\u0000${ref.profile || 'default'}`,
})))
const referenceUser = computed({
  get: () => editing.value?.draft.user ? `${editing.value.draft.user}\u0000${editing.value.draft.profile || 'default'}` : null,
  set: (value: string | null) => {
    if (!editing.value) return
    const [user, profile] = (value ?? '').split('\u0000')
    editing.value.draft.user = user ?? ''
    editing.value.draft.profile = profile === 'default' ? '' : profile ?? ''
  },
})
const referenceMissing = computed(() => {
  const draft = editing.value?.draft
  if (!draft) return false
  if (draft.type === 'node') {
    return !draft.node?.trim()
  }
  if (draft.type === 'remote-host') {
    return !draft.remote_host || (!draft.user && !draft.remote_client)
  }
  if (!isInboundReference(draft.type)) return false
  if (!referenceInbound.value || referenceUnavailable.value) return true
  return referenceNeedsUser.value && !referenceUserOptions.value.some((option) => option.value === referenceUser.value)
})

/** Select the only available account without guessing among multiple users. */
function syncReferenceUser() {
  const draft = editing.value?.draft
  if (!draft || !isInboundReference(draft.type)) return
  if (!referenceNeedsUser.value) {
    draft.user = ''
    draft.profile = ''
  } else if (!draft.user && referenceUserOptions.value.length === 1) {
    referenceUser.value = referenceUserOptions.value[0].value
  }
}

const prefix = computed(() => `mihomo.upstreams[${editing.value?.index ?? 0}]`)
const f = (path: string, hint?: string) => fieldState(props.errors, `${prefix.value}.${path}`, hint)
</script>

<template>
  <NSpace justify="space-between" align="center" style="margin-bottom: 16px">
    <NText depth="3">新增的上游会自动加入代理组，排在 DIRECT 之前；顺序和成员可以在「代理组」标签页调整。</NText>
    <NButton type="primary" @click="open(stack.mihomo.upstreams.length)">添加上游</NButton>
  </NSpace>
  <NDataTable :columns="columns" :data="rows" :scroll-x="920" size="small" />

  <!-- 直连订阅是附加功能，放在上游列表之后，默认折叠。 -->
  <NCard size="small" style="margin-top: 20px">
    <NCollapse v-model:expanded-names="directExpanded">
      <NCollapseItem name="direct">
        <template #header>
          <NSpace align="center" :size="8">
            <NText strong>直连上游订阅</NText>
            <NText depth="3">{{ directSummary }}</NText>
            <NTag v-if="directDisabled" size="small" :bordered="false">
              {{ hasActiveRemoteHost ? '远端主机直连请前往「远端主机」页' : '当前无可用直连源' }}
            </NTag>
            <NTag v-if="directHasErrors" size="small" type="error">有错误</NTag>
          </NSpace>
        </template>
        <NAlert v-if="directDisabled" :type="directUsers.length ? 'warning' : 'info'" :bordered="false" style="margin-bottom: 12px">
          <template v-if="hasActiveRemoteHost">
            当前 Stack 仅包含「远端主机」或引用类上游，不支持通过此处下发直连节点，已禁用新增直连用户。
            如需给用户下发远端主机直连节点并保留流量统计与限额管控，请前往「<RouterLink :to="{ name: 'remote-hosts' }">远端主机</RouterLink> → 编辑 → 托管用户与直连订阅」开启；或先在上方列表点击「转为独立节点」后再配置。
          </template>
          <template v-else>
            当前 Stack 没有启用中的「独立节点」上游，也没有在「订阅来源」中勾选直连节点，无法通过此处下发直连节点，已禁用新增直连用户。
            请先添加或启用独立节点，或前往「<RouterLink :to="{ name: 'upstream-nodes', query: { tab: 'providers' } }">独立与订阅节点 → 订阅来源</RouterLink>」勾选直连节点。
          </template>
          <template v-if="directUsers.length">
            （当前已选 {{ directUsers.length }} 位用户不会生效，可直接取消勾选或点下方「清空」。）
          </template>
        </NAlert>
        <NForm label-placement="top">
          <NFormItem label="允许直连的用户" v-bind="fieldState(errors, 'direct_users')">
            <UserMultiPicker
              v-model:value="directUsers"
              :users="users"
              :disabled="directDisabled"
              select-all-label="选择所有用户"
              clear-all-label="清空"
            />
          </NFormItem>
          <NFormItem label="直连节点后缀" v-bind="fieldState(errors, 'direct_suffix', '保留输入中的空格；留空使用默认值「 [DRT]」，其中包含一个前导空格')">
            <NInput v-model:value="directSuffix" :disabled="directDisabled && !directUsers.length" placeholder=" [DRT]" style="max-width: 360px" />
          </NFormItem>
        </NForm>
        <NText depth="3">命名示例：<NText code style="white-space: pre-wrap">{{ directNameExample }}</NText></NText>
        <NText depth="3" style="display: block; margin-top: 8px">
          保留原订阅节点，为授权用户额外提供 {{ externalCount }} 个独立节点{{ providerDirectCount ? `和 ${providerDirectCount} 个订阅勾选节点` : '' }}的直连节点，名称追加上述后缀；多个直连节点会同时标注上游名或订阅节点名。
          仅作用于「独立节点」和订阅勾选节点，不包含「引用其他 Stack 入站」和「远端主机节点」。保存后即可预览，发布订阅包后下发，无需应用运行配置。
          各订阅格式沿用现有协议转换能力，Surge 不支持的节点会被跳过。
        </NText>
        <NAlert type="info" :show-icon="false" style="margin-top: 12px">
          此处直连会向授权用户下发独立节点凭据，流量不经过本机，<b>无法计入流量统计或由本机限额阻断</b>（取消授权并发布后停止下发，已下载配置需在上游更换凭据才能失效）。
          如需给用户下发<b>远端主机</b>的直连节点并<b>统计远端流量、参与用户限额与停用联动</b>，请前往「<RouterLink :to="{ name: 'remote-hosts' }">远端主机</RouterLink> → 编辑 → 托管用户与直连订阅」中配置。
        </NAlert>
        <DirectOverrides :stack="stack" :standalone-nodes="standaloneNodes" :errors="errors" />
      </NCollapseItem>
    </NCollapse>
  </NCard>

  <NDrawer :show="!!editing" :width="640" @update:show="(v) => !v && (editing = null)">
    <NDrawerContent v-if="editing" :title="editing.draft.name ? `上游 ${editing.draft.name}` : '新上游'" closable>
      <NForm label-placement="left" label-width="130">
        <NFormItem label="name" required v-bind="f('name', '在本 stack 的上游和代理组中唯一；改名会同步代理组和规则')">
          <NInput v-model:value="editing.draft.name" />
        </NFormItem>
        <NFormItem label="启用" v-bind="f('enabled')">
          <NSwitch :value="editing.draft.enabled !== false" @update:value="(v: boolean) => { if (editing) editing.draft.enabled = v }" />
        </NFormItem>
        <NFormItem label="type" v-bind="f('type')">
          <NRadioGroup v-model:value="upstreamType">
            <NRadioButton value="node">独立节点</NRadioButton>
            <NRadioButton value="xray-inbound">引用其他 stack 入站</NRadioButton>
            <NRadioButton value="remote-host">远端主机节点</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <template v-if="editing.draft.type === 'remote-host'">
          <NFormItem label="远端主机与凭据" required v-bind="f('remote_host', '可选择该远端主机的托管用户或未纳管独立客户端')">
            <RemoteHostUpstreamSelect
              :remote-host="editing.draft.remote_host"
              :user="editing.draft.user"
              :profile="editing.draft.profile"
              :remote-client="editing.draft.remote_client"
              :host-feedback="f('remote_host').feedback"
              :account-feedback="f('user').feedback || f('remote_client').feedback"
              @update:remote-host="(v: string) => { if (editing) editing.draft.remote_host = v }"
              @update:user="(v: string) => { if (editing) editing.draft.user = v }"
              @update:profile="(v: string) => { if (editing) editing.draft.profile = v }"
              @update:remote-client="(v: string) => { if (editing) editing.draft.remote_client = v }"
            />
          </NFormItem>
          <NFormItem label="转为独立节点">
            <NSpace vertical :size="4">
              <NButton size="small" :loading="convertingDraft" :disabled="referenceMissing" @click="convertDraftToNode">
                一键转为独立节点
              </NButton>
              <NText depth="3" style="font-size: 12px">将当前远端主机与凭据沉淀到「独立节点」并改为引用，转换后与远端主机不再关联。</NText>
            </NSpace>
          </NFormItem>
        </template>
        <template v-else-if="isInboundReference(editing.draft.type)">
          <NFormItem label="引用" v-bind="f('inbound', '支持 SOCKS5、HTTP、VMess、VLESS、Shadowsocks 入站')">
            <NSpace vertical style="width: 100%">
              <NCascader v-model:value="refValue" :options="cascaderOptions" check-strategy="child" filterable />
              <EntityLink v-if="editing.draft.stack" kind="stack" :name="editing.draft.stack" label="查看目标入站 ↗" tab="inbounds" target="_blank" rel="noopener" />
              <NAlert v-if="referenceUnavailable" type="warning" :bordered="false">{{ referenceUnavailable }}</NAlert>
            </NSpace>
          </NFormItem>
          <NFormItem v-if="referenceNeedsUser" label="用户／档案" required v-bind="f('user', '使用目标入站已配置的用户档案连接')">
            <NSpace vertical style="width: 100%">
              <NSelect v-model:value="referenceUser" :options="referenceUserOptions" filterable placeholder="选择连接用户及档案" />
              <NText v-if="f('profile').feedback" type="error">{{ f('profile').feedback }}</NText>
            </NSpace>
          </NFormItem>
        </template>
        <template v-else>
          <NFormItem label="独立节点" required v-bind="f('node', '在「独立与订阅节点 → 独立节点」集中管理；同一个独立节点可被多个 Stack 引用')">
            <NSpace vertical style="width: 100%">
              <NSelect
                :value="editing.draft.node || null"
                :options="standaloneNodeOptions"
                filterable
                clearable
                placeholder="选择全局独立节点"
                @update:value="selectStandaloneNode"
              />
              <NSpace align="center" :size="12">
                <RouterLink :to="{ name: 'upstream-nodes', query: { tab: 'standalone' } }" target="_blank" rel="noopener">
                  管理或新建独立节点 ↗
                </RouterLink>
                <NButton size="tiny" quaternary @click="loadRefs">刷新节点列表</NButton>
              </NSpace>
              <NText v-if="selectedNodeSummary" depth="3" style="font-size: 12px">{{ selectedNodeSummary }}</NText>
              <NAlert v-else-if="standaloneNodesLoaded && editing.draft.node" type="warning" :bordered="false">
                全局独立节点中未找到「{{ editing.draft.node }}」，请先在「独立节点」页面创建，或改选其他节点。
              </NAlert>
              <NAlert v-else-if="standaloneNodesLoaded && !standaloneNodes.length" type="info" :bordered="false">
                尚未添加全局独立节点，请先前往「独立与订阅节点 → 独立节点」添加。
              </NAlert>
            </NSpace>
          </NFormItem>
        </template>
      </NForm>
      <template #footer>
        <NSpace align="center">
          <NText v-if="nameConflict" type="error">名称与已有上游或代理组重复</NText>
          <NText v-else-if="editing.draft.type === 'node' && referenceMissing" type="warning">选择要引用的独立节点</NText>
          <NText v-else-if="editing.draft.type === 'remote-host' && referenceMissing" type="warning">选择远端主机及连接凭据</NText>
          <NText v-else-if="referenceMissing" type="warning">选择目标入站及连接用户／档案</NText>
          <NText v-else depth="3" class="drawer-hint">暂存后回到页面点「保存」才会写入</NText>
          <NButton @click="editing = null">取消</NButton>
          <NButton type="primary" :disabled="!editing.draft.name || nameConflict || referenceMissing" @click="confirm">暂存修改</NButton>
        </NSpace>
      </template>
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.drawer-hint { font-size: 12px; }
</style>
