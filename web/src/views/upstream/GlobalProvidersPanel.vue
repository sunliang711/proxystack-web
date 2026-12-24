<script setup lang="ts">
import { computed, h, onScopeDispose, ref, watch } from 'vue'
import {
  NAlert, NButton, NCard, NCheckbox, NDataTable, NDescriptions, NDescriptionsItem, NDrawer, NDrawerContent, NEmpty,
  NForm, NFormItem, NInput, NInputNumber, NPopconfirm, NRadioButton, NRadioGroup, NSpace, NSwitch, NTag, NText,
  useMessage, type DataTableColumns,
} from 'naive-ui'
import { api, emptyErrors, fieldState, MASKED, problemMessage, splitProblem, type FormErrors, type Schemas } from '../../api/client'
import CodeEditor from '../../components/CodeEditor.vue'
import EntityLink from '../../components/EntityLink.vue'
import ErrorList from '../../components/ErrorList.vue'
import SecretInput from '../../components/SecretInput.vue'
import { usePolling } from '../../composables/usePolling'
import { formatTime } from '../../util/format'

type ProviderView = Schemas['GlobalProviderView']
type Provider = Schemas['Provider']
type Node = Schemas['ProviderNodeSummary']
type Details = Schemas['ProviderNodeDetails']

const emit = defineEmits<{ count: [value: number] }>()
const message = useMessage()
const providers = ref<ProviderView[]>([])
const errors = ref<FormErrors>(emptyErrors())
const saving = ref(false)
const updating = ref<number | null>(null)
const editing = ref<{ id?: number; draft: Provider } | null>(null)
const draft = computed(() => editing.value?.draft as Provider)

const nodesFor = ref<ProviderView | null>(null)
const nodeFilter = ref('')
const directSaving = ref(false)
const selectedDirect = ref<string[]>([])
const selectedNode = ref<Node | null>(null)
const nodeDetails = ref<Details | null>(null)
const detailLoading = ref(false)
const detailError = ref('')
let detailRequest: AbortController | null = null
let detailVersion = 0

watch(() => providers.value.length, (value) => emit('count', value))

const status = usePolling(() => true, async (signal) => {
  const { data, error } = await api.GET('/api/providers', { signal })
  if (error) throw new Error(problemMessage(error, '加载订阅来源失败'))
  providers.value = data ?? []
  if (nodesFor.value?.id) {
    const fresh = providers.value.find((item) => item.id === nodesFor.value?.id)
    if (fresh) nodesFor.value = fresh
  }
  return providers.value
}, 15_000)

const activeCanInspect = computed(() => {
  const row = nodesFor.value
  if (!row) return false
  return row.can_inspect ?? (row.running_count > 0 && row.applied_count > 0 && row.stacks.some((s) => s.running && s.applied))
})

const { data: providerNodes, loading: nodesLoading, error: nodesError, refresh: refreshNodes } = usePolling(
  () => [nodesFor.value?.id ?? 0, activeCanInspect.value],
  async (signal) => {
    if (!nodesFor.value?.id || !activeCanInspect.value) return []
    const { data, error } = await api.GET('/api/providers/{id}/nodes', {
      params: { path: { id: nodesFor.value.id } },
      signal,
    })
    if (error) throw new Error(problemMessage(error, '读取节点失败'))
    return data ?? []
  },
  15_000,
)

const filteredProviderNodes = computed(() => {
  const keyword = nodeFilter.value.trim().toLowerCase()
  const list = providerNodes.value ?? []
  if (!keyword) return list
  return list.filter((node) =>
    node.name.toLowerCase().includes(keyword) ||
    node.key.toLowerCase().includes(keyword) ||
    node.type.toLowerCase().includes(keyword) ||
    node.server.toLowerCase().includes(keyword) ||
    node.port.toLowerCase().includes(keyword),
  )
})

const staleDirectNodes = computed(() => {
  const list = providerNodes.value ?? []
  if (!activeCanInspect.value || nodesLoading.value || nodesError.value || list.length === 0) return []
  const active = new Set(list.map((node) => node.key))
  return selectedDirect.value.filter((name) => !active.has(name))
})

function open(row?: ProviderView) {
  errors.value = emptyErrors()
  if (row) {
    editing.value = {
      id: row.id,
      draft: {
        id: row.id,
        name: row.name,
        url: row.url,
        fetch_mode: row.fetch_mode,
        auto_update: row.auto_update,
        interval: row.interval,
        filter: row.filter,
        exclude_filter: row.exclude_filter,
        direct_nodes: row.direct_nodes ?? [],
      },
    }
  } else {
    editing.value = {
      draft: {
        name: '',
        url: '',
        fetch_mode: 'direct',
        auto_update: true,
        interval: 3600,
        filter: '',
        exclude_filter: '',
        direct_nodes: [],
      },
    }
  }
}

async function revealURL() {
  const { data, error } = await api.GET('/api/providers/secrets')
  if (error || !data) {
    message.error(problemMessage(error, '读取明文订阅地址失败'))
    return
  }
  const draft = editing.value?.draft
  if (draft?.url === MASKED) {
    const plain = data.find((item) => item.id === draft.id)
    if (plain) draft.url = plain.url
  }
}

async function save() {
  if (!editing.value) return
  saving.value = true
  const { id, draft } = editing.value
  const res = id
    ? await api.PUT('/api/providers/{id}', { params: { path: { id } }, body: draft })
    : await api.POST('/api/providers', { body: draft })
  saving.value = false
  if (res.error) {
    errors.value = splitProblem(res.error)
    message.error(problemMessage(res.error, '保存订阅来源失败'))
    return
  }
  errors.value = emptyErrors()
  editing.value = null
  message.success('订阅来源已保存')
  await status.refresh()
}

async function remove(row: ProviderView) {
  if (!row.id) return
  const { error } = await api.DELETE('/api/providers/{id}', { params: { path: { id: row.id } } })
  if (error) {
    message.error(problemMessage(error, '删除订阅来源失败'))
    return
  }
  message.success(`已删除订阅来源 ${row.name}`)
  await status.refresh()
}

async function updateRuntime(row: ProviderView) {
  if (!row.id) return
  updating.value = row.id
  try {
    const { error } = await api.POST('/api/providers/{id}/update', { params: { path: { id: row.id } } })
    if (error) message.error(problemMessage(error, '更新失败，请查看状态'))
    else message.success('订阅已更新')
  } finally {
    updating.value = null
    await status.refresh()
  }
}

function openNodes(row: ProviderView) {
  nodesFor.value = row
  selectedDirect.value = (row.direct_nodes ?? []).map((item) => item.name)
  nodeFilter.value = ''
}

function toggleDirectNode(key: string, checked: boolean) {
  if (checked) {
    if (!selectedDirect.value.includes(key)) selectedDirect.value = [...selectedDirect.value, key]
  } else {
    selectedDirect.value = selectedDirect.value.filter((item) => item !== key)
  }
}

async function saveDirectNodes() {
  const row = nodesFor.value
  if (!row?.id) return
  directSaving.value = true
  const existing = new Map((row.direct_nodes ?? []).map((item) => [item.name, item]))
  const nextDirectNodes = selectedDirect.value.map((name) => existing.get(name) ?? { name })
  const { data, error } = await api.PUT('/api/providers/{id}/direct-nodes', {
    params: { path: { id: row.id } },
    body: {
      direct_nodes: nextDirectNodes,
    },
  })
  directSaving.value = false
  if (error || !data) {
    message.error(problemMessage(error, '保存直连节点失败'))
    return
  }
  nodesFor.value = data
  selectedDirect.value = (data.direct_nodes ?? []).map((item) => item.name)
  message.success('直连节点选择已保存')
  await status.refresh()
}

function closeNodeDetails() {
  detailVersion++
  detailRequest?.abort()
  detailRequest = null
  selectedNode.value = null
  nodeDetails.value = null
  detailError.value = ''
  detailLoading.value = false
}
watch(() => nodesFor.value?.id, () => {
  nodeFilter.value = ''
  closeNodeDetails()
})
onScopeDispose(closeNodeDetails)

async function showNode(node: Node, reveal = false) {
  if (!nodesFor.value?.id) return
  const version = ++detailVersion
  detailRequest?.abort()
  const controller = new AbortController()
  detailRequest = controller
  selectedNode.value = node
  nodeDetails.value = null
  detailLoading.value = true
  detailError.value = ''
  try {
    const { data, error } = await api.POST('/api/providers/{id}/nodes/detail', {
      params: { path: { id: nodesFor.value.id } },
      body: { name: node.key, reveal },
      signal: controller.signal,
    })
    if (version !== detailVersion) return
    if (error) detailError.value = problemMessage(error, '读取节点详情失败，请刷新列表后重试')
    else {
      nodeDetails.value = data ?? null
      if (data) selectedNode.value = data.node
    }
  } catch {
    if (version === detailVersion && !controller.signal.aborted) detailError.value = '读取节点详情失败'
  } finally {
    if (version === detailVersion) { detailLoading.value = false; detailRequest = null }
  }
}

const timeLabel = (value?: number) => (value ? formatTime(new Date(value * 1000).toISOString()) : '—')
const conflict = computed(() => {
  const current = editing.value
  if (!current?.draft.name) return false
  return providers.value.some((item) => item.id !== current.id && item.name === current.draft.name)
})
const f = (field: string, hint?: string) => fieldState(errors.value, field, hint)

const columns: DataTableColumns<ProviderView> = [
  {
    title: '名称',
    key: 'name',
    minWidth: 140,
    render: (row) => h(NSpace, { size: 4, align: 'center' }, () => [
      h(NText, { strong: true }, () => row.name),
      (row.direct_nodes?.length ?? 0) > 0 ? h(NTag, { type: 'info', size: 'small', bordered: false }, () => `直连 ${row.direct_nodes!.length} 个`) : null,
    ]),
  },
  { title: '获取方式', key: 'fetch_mode', width: 120, render: (row) => (row.fetch_mode === 'system' ? '系统下载代理' : '直连') },
  { title: '自动更新', key: 'auto_update', width: 110, render: (row) => (row.auto_update ? `每 ${row.interval} 秒` : '关闭') },
  {
    title: '引用 Stack',
    key: 'stacks',
    minWidth: 160,
    render: (row) => {
      if (!row.stacks.length) return h(NText, { depth: 3 }, () => '暂未被引用')
      return h(NSpace, { size: 4, wrap: true }, () =>
        row.stacks.map((item) => h(EntityLink, { kind: 'stack', name: item.stack_name, tab: 'upstreams' })),
      )
    },
  },
  {
    title: '运行状态',
    key: 'status',
    minWidth: 210,
    render: (row) => {
      if (row.stack_count === 0) return h(NText, { depth: 3 }, () => '未被 Stack 引用')
      if (row.applied_count === 0) return h(NText, { depth: 3 }, () => '待被引用的 Stack 应用')
      return h(NSpace, { size: 2, vertical: true }, () => [
        `${row.running_count > 0 ? `${row.node_count} 个节点` : '引用 Stack 未运行'}${row.pending ? ' · 有待应用修改' : ''}`,
        `最近成功：${timeLabel(row.last_success_at)}`,
        `最近尝试：${timeLabel(row.last_attempt_at)}`,
        row.last_error ? h(NText, { type: 'error' }, () => row.last_error) : null,
      ])
    },
  },
  {
    title: '操作',
    key: 'actions',
    width: 260,
    render: (row) =>
      h(NSpace, { size: 4, wrap: false }, () => [
        h(NButton, { size: 'small', disabled: !(row.can_inspect ?? (row.running_count > 0 && row.applied_count > 0 && row.stacks.some((s) => s.running && s.applied))) || updating.value !== null, loading: updating.value === row.id || row.updating, onClick: () => updateRuntime(row) }, () => '更新'),
        h(NButton, { size: 'small', onClick: () => openNodes(row) }, () => '节点'),
        h(NButton, { size: 'small', onClick: () => open(row) }, () => '编辑'),
        h(NPopconfirm, { onPositiveClick: () => remove(row) }, {
          trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true, disabled: row.stack_count > 0 }, () => '删除'),
          default: () => `删除订阅来源 ${row.name}？`,
        }),
      ]),
  },
]

const nodeColumns: DataTableColumns<Node> = [
  {
    title: '直连',
    key: 'direct',
    width: 64,
    render: (row) => h(NCheckbox, {
      checked: selectedDirect.value.includes(row.key),
      'aria-label': `设为直连节点 ${row.key}`,
      onUpdateChecked: (checked: boolean) => toggleDirectNode(row.key, checked),
    }),
  },
  { title: '节点名称', key: 'name' },
  { title: '协议', key: 'type', width: 110 },
  { title: '服务器', key: 'server', render: (row) => row.server || '—' },
  { title: '端口', key: 'port', width: 80, render: (row) => row.port || '—' },
  { title: '操作', key: 'actions', width: 80, render: (row) => h(NButton, { size: 'small', onClick: () => showNode(row) }, () => '详情') },
]
</script>

<template>
  <NCard title="订阅来源" class="table-panel">
    <template #header-extra>
      <NButton type="primary" @click="open()">添加订阅来源</NButton>
    </template>
    <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
      集中维护 Clash/Mihomo 订阅来源，供各 Stack 在 Mihomo 上游中引用。修改订阅地址或过滤正则后，需在引用它的 Stack 中点「应用」生效；更新订阅节点无需重启 Stack。
    </NAlert>
    <NAlert v-if="status.error.value" type="error" :bordered="false" style="margin-bottom: 12px">{{ status.error.value }}</NAlert>
    <NDataTable :columns="columns" :data="providers" :loading="status.loading.value && !providers.length" :scroll-x="1040" size="small">
      <template #empty>
        <NEmpty v-if="!status.loading.value" description="尚未添加订阅来源" />
      </template>
    </NDataTable>
  </NCard>

  <NDrawer :show="!!editing" :width="620" @update:show="(value) => !value && (editing = null)">
    <NDrawerContent v-if="editing" :title="editing.id ? `订阅来源 ${draft.name}` : '新订阅来源'" closable>
      <ErrorList :errors="errors.global" title="保存失败" />
      <NForm label-placement="top">
        <NFormItem label="名称" required v-bind="f('name', '在订阅来源列表中唯一；改名会同步更新所有引用它的 Stack')">
          <NInput v-model:value="draft.name" />
        </NFormItem>
        <NFormItem label="订阅地址" required v-bind="f('url')">
          <SecretInput v-model:value="draft.url" :reveal="editing?.id ? revealURL : undefined" placeholder="https://example.com/subscription" />
        </NFormItem>
        <NFormItem label="获取方式" v-bind="f('fetch_mode', '系统下载代理为直连模式时，这里也通过直连获取；代理失败不会自动切换直连')">
          <NRadioGroup v-model:value="draft.fetch_mode">
            <NRadioButton value="direct">直连</NRadioButton>
            <NRadioButton value="system">使用系统下载代理</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NFormItem label="自动更新" v-bind="f('auto_update')"><NSwitch v-model:value="draft.auto_update" /></NFormItem>
        <NFormItem v-if="draft.auto_update" label="更新周期（秒）" v-bind="f('interval')">
          <NInputNumber v-model:value="draft.interval" :min="60" :max="2592000" :show-button="false" />
        </NFormItem>
        <NFormItem label="包含正则表达式" v-bind="f('filter', '留空不过滤；填写前需安装 Mihomo；例如 (?i)香港|hk|hong kong')">
          <NInput v-model:value="draft.filter" placeholder="(?i)香港|hk|hong kong" />
        </NFormItem>
        <NFormItem label="排除正则表达式" v-bind="f('exclude_filter', '匹配节点名称；同时设置时，需要匹配包含表达式且不匹配排除表达式')">
          <NInput v-model:value="draft.exclude_filter" placeholder="到期|剩余流量|套餐|官网" />
        </NFormItem>
      </NForm>
      <template #footer>
        <NSpace align="center">
          <NText v-if="conflict" type="error">名称与已有订阅来源重复</NText>
          <NButton @click="editing = null">取消</NButton>
          <NButton type="primary" :loading="saving" :disabled="!draft.name || !draft.url || !!conflict" @click="save">保存</NButton>
        </NSpace>
      </template>
    </NDrawerContent>
  </NDrawer>

  <NDrawer :show="nodesFor !== null" width="min(900px, 100vw)" @update:show="(value) => !value && (nodesFor = null)">
    <NDrawerContent :title="`${nodesFor?.name ?? ''} · 当前节点`" closable>
      <NAlert v-if="!activeCanInspect" type="info" :bordered="false" style="margin-bottom: 12px">
        被启用的 Stack 引用后可查看实时节点
      </NAlert>
      <template v-else>
        <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
          勾选为「直连」的节点将下发给引用此订阅且开启「直连上游订阅」的 Stack 授权用户（含连接凭据）；点击下方「保存直连选择」生效，无需重启 Stack。
        </NAlert>
        <NAlert v-if="nodesFor?.pending" type="warning" :bordered="false" style="margin-bottom: 12px">
          当前订阅配置有尚未在引用 Stack 上应用的修改，以下节点列表来自已应用版本。
        </NAlert>
        <NAlert v-if="staleDirectNodes.length" type="warning" :bordered="false" style="margin-bottom: 12px">
          <NSpace justify="space-between" align="center">
            <span>有 {{ staleDirectNodes.length }} 个已勾选直连节点不在当前订阅节点中：{{ staleDirectNodes.join('、') }}</span>
            <NButton size="tiny" @click="selectedDirect = selectedDirect.filter((n) => !staleDirectNodes.includes(n))">移除失效勾选</NButton>
          </NSpace>
        </NAlert>
        <NSpace justify="space-between" align="center" style="margin-bottom: 12px">
          <NSpace align="center" :size="8">
            <NText depth="3">共 {{ providerNodes?.length ?? 0 }} 个节点；已勾选直连 {{ selectedDirect.length }} 个。</NText>
            <NButton v-if="selectedDirect.length" size="tiny" @click="selectedDirect = []">清空直连</NButton>
            <NButton size="small" type="primary" :loading="directSaving" @click="saveDirectNodes">保存直连选择</NButton>
            <NButton size="small" @click="() => void refreshNodes()">刷新</NButton>
          </NSpace>
          <NInput v-model:value="nodeFilter" size="small" clearable placeholder="筛选节点" style="width: 220px" />
        </NSpace>
        <NAlert v-if="nodesError" type="error" :bordered="false" style="margin-top: 12px">{{ nodesError }}</NAlert>
        <NDataTable :columns="nodeColumns" :data="filteredProviderNodes" :loading="nodesLoading" :pagination="{ pageSize: 20 }" :scroll-x="840" size="small" style="margin-top: 12px" />
      </template>
    </NDrawerContent>
  </NDrawer>

  <NDrawer :show="selectedNode !== null" width="min(740px, 100vw)" @update:show="(value) => !value && closeNodeDetails()">
    <NDrawerContent :title="selectedNode?.name ?? '节点详情'" closable>
      <NDescriptions v-if="selectedNode" label-placement="left" :column="1" bordered size="small">
        <NDescriptionsItem label="协议">{{ selectedNode.type }}</NDescriptionsItem>
        <NDescriptionsItem label="服务器">{{ selectedNode.server || '—' }}</NDescriptionsItem>
        <NDescriptionsItem label="端口">{{ selectedNode.port || '—' }}</NDescriptionsItem>
      </NDescriptions>
      <NAlert v-if="detailError" type="error" :bordered="false" style="margin-top: 16px">{{ detailError }}</NAlert>
      <NSpace justify="space-between" align="center" style="margin: 16px 0 12px">
        <NText depth="3">{{ detailLoading ? '正在读取节点配置…' : nodeDetails?.masked ? '凭据已遮蔽' : nodeDetails ? '当前显示完整配置' : '' }}</NText>
        <NButton v-if="nodeDetails && selectedNode" size="small" :disabled="detailLoading" @click="showNode(selectedNode, nodeDetails.masked)">{{ nodeDetails.masked ? '显示完整配置' : '隐藏凭据' }}</NButton>
      </NSpace>
      <CodeEditor v-if="nodeDetails" :value="nodeDetails.config" language="yaml" readonly min-height="300px" />
    </NDrawerContent>
  </NDrawer>
</template>
