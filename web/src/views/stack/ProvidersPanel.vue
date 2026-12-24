<script setup lang="ts">
import { computed, h, onMounted, onScopeDispose, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  NAlert, NButton, NCard, NDataTable, NDescriptions, NDescriptionsItem, NDrawer, NDrawerContent, NEmpty,
  NForm, NFormItem, NInput, NPopconfirm, NSelect, NSpace, NTag, NText, useMessage, type DataTableColumns,
} from 'naive-ui'
import { api, hasErrorsUnder, problemMessage, splitProblem, type FormErrors, type Schemas } from '../../api/client'
import CodeEditor from '../../components/CodeEditor.vue'
import { usePolling } from '../../composables/usePolling'
import { formatTime } from '../../util/format'

type GlobalProviderView = Schemas['GlobalProviderView']
type ProviderStatus = Schemas['ProviderView']
type Node = Schemas['ProviderNodeSummary']
type Details = Schemas['ProviderNodeDetails']

const props = defineProps<{
  stack: Schemas['Stack']; errors: FormErrors; dirty: boolean; savedVersion: number; reveal?: () => Promise<void>
}>()
const message = useMessage()

const globalProviders = ref<GlobalProviderView[]>([])
const attaching = ref(false)
const attachNames = ref<string[]>([])
const selectedGroups = ref<string[]>([])
const updating = ref<number | null>(null)

const nodesFor = ref<ProviderStatus | null>(null)
const nodeFilter = ref('')
const selectedNode = ref<Node | null>(null)
const nodeDetails = ref<Details | null>(null)
const detailLoading = ref(false)
const detailError = ref('')
let detailRequest: AbortController | null = null
let detailVersion = 0

async function loadGlobalProviders() {
  try {
    const { data } = await api.GET('/api/providers')
    if (data) globalProviders.value = data
  } catch {
    // 加载失败时不阻断引用管理。
  }
}

onMounted(() => {
  void loadGlobalProviders()
})

const providerRefs = computed(() => props.stack.mihomo.provider_refs ?? [])
const globalByName = computed(() => new Map(globalProviders.value.map((item) => [item.name, item])))

const status = usePolling(() => [props.stack.id, props.savedVersion], async (signal) => {
  if (!props.stack.id) return []
  const { data, error } = await api.GET('/api/stacks/{id}/providers', { params: { path: { id: props.stack.id } }, signal })
  if (error) throw new Error(splitProblem(error).global.join('；'))
  return data ?? []
}, 15_000)

const statesByName = computed(() => new Map((status.data.value ?? []).map((view) => [view.name, view])))

const { data: providerNodes, loading: nodesLoading, error: nodesError } = usePolling(() => [props.stack.id, nodesFor.value?.id ?? 0, props.savedVersion], async (signal) => {
  if (!props.stack.id || !nodesFor.value?.id) return []
  const { data, error } = await api.GET('/api/stacks/{id}/providers/{provider_id}/nodes', {
    params: { path: { id: props.stack.id, provider_id: nodesFor.value.id } }, signal,
  })
  if (error) throw new Error(splitProblem(error).global.join('；') || '读取节点失败')
  return data ?? []
}, 15_000)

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

const allRefErrors = computed(() =>
  providerRefs.value.flatMap((name, index) => {
    const prefix = `mihomo.provider_refs[${index}]`
    return Object.entries(props.errors.fields)
      .filter(([path]) => path === prefix || path.startsWith(`${prefix}.`))
      .map(([, msg]) => `${name || `订阅引用 #${index + 1}`}：${msg}`)
  }),
)

const availableOptions = computed(() => {
  const current = new Set(providerRefs.value)
  return globalProviders.value
    .filter((item) => !current.has(item.name))
    .map((item) => ({
      label: `${item.name}（${item.fetch_mode === 'system' ? '系统下载代理' : '直连'}）`,
      value: item.name,
    }))
})

function closeNodeDetails() {
  detailVersion++
  detailRequest?.abort()
  detailRequest = null
  selectedNode.value = null
  nodeDetails.value = null
  detailError.value = ''
  detailLoading.value = false
}

watch(() => props.stack.id, () => {
  nodesFor.value = null
  attaching.value = false
  void loadGlobalProviders()
})
watch(() => [props.stack.id, nodesFor.value?.id ?? 0], () => {
  nodeFilter.value = ''
  closeNodeDetails()
})
onScopeDispose(closeNodeDetails)

async function showNode(node: Node, reveal = false) {
  if (!props.stack.id || !nodesFor.value?.id) return
  const version = ++detailVersion
  detailRequest?.abort()
  const controller = new AbortController()
  detailRequest = controller
  selectedNode.value = node
  nodeDetails.value = null
  detailLoading.value = true
  detailError.value = ''
  try {
    const { data, error } = await api.POST('/api/stacks/{id}/providers/{provider_id}/nodes/detail', {
      params: { path: { id: props.stack.id, provider_id: nodesFor.value.id } },
      body: { name: node.key, reveal }, signal: controller.signal,
    })
    if (version !== detailVersion) return
    if (error) detailError.value = splitProblem(error).global.join('；') || '读取节点详情失败，请刷新列表后重试'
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

function openAttach() {
  void loadGlobalProviders()
  attachNames.value = []
  const automatic = props.stack.mihomo.groups.filter((group) => group.type !== 'select')
  selectedGroups.value = automatic.length
    ? automatic.map((group) => group.name)
    : props.stack.mihomo.groups.filter((group) => group.name === props.stack.mihomo.rules.final).map((group) => group.name)
  attaching.value = true
}

function confirmAttach() {
  if (!attachNames.value.length) return
  props.stack.mihomo.provider_refs ??= []
  for (const name of attachNames.value) {
    if (!props.stack.mihomo.provider_refs.includes(name)) {
      props.stack.mihomo.provider_refs.push(name)
    }
    for (const group of props.stack.mihomo.groups) {
      if (selectedGroups.value.includes(group.name)) {
        group.use ??= []
        if (!group.use.includes(name)) group.use.push(name)
      }
    }
  }
  attaching.value = false
  message.success(`已引用 ${attachNames.value.length} 个订阅来源，保存后生效`)
}

function removeRef(index: number) {
  const name = providerRefs.value[index]
  if (!name) return
  props.stack.mihomo.provider_refs?.splice(index, 1)
  for (const group of props.stack.mihomo.groups) {
    group.use = (group.use ?? []).filter((value) => value !== name)
  }
}

async function updateRuntime(view?: ProviderStatus) {
  if (!view?.id || !props.stack.id) return
  updating.value = view.id
  try {
    const { error } = await api.POST('/api/stacks/{id}/providers/{provider_id}/update', {
      params: { path: { id: props.stack.id, provider_id: view.id } },
    })
    if (error) message.error(problemMessage(error, '更新失败，请查看状态'))
    else message.success('订阅已更新')
  } finally {
    updating.value = null
    void status.refresh()
  }
}

const timeLabel = (value?: number) => (value ? formatTime(new Date(value * 1000).toISOString()) : '—')

interface RefRow {
  name: string
  _index: number
}

const rows = computed<RefRow[]>(() => providerRefs.value.map((name, index) => ({ name, _index: index })))

const columns = computed<DataTableColumns<RefRow>>(() => [
  {
    title: '名称',
    key: 'name',
    render: (row) => {
      const globalMeta = globalByName.value.get(row.name)
      return h(NSpace, { size: 4, align: 'center' }, () => [
        h(NText, { strong: true }, () => row.name),
        (globalMeta?.direct_nodes?.length ?? 0) > 0
          ? h(NTag, { type: 'info', size: 'small', bordered: false }, () => `直连 ${globalMeta!.direct_nodes!.length} 个`)
          : null,
        hasErrorsUnder(props.errors, `mihomo.provider_refs[${row._index}]`)
          ? h(NTag, { type: 'error', size: 'small' }, () => '有错误')
          : null,
      ])
    },
  },
  {
    title: '获取方式',
    key: 'fetch_mode',
    render: (row) => {
      const meta = globalByName.value.get(row.name)
      if (!meta) return '—'
      return meta.fetch_mode === 'system' ? '系统下载代理' : '直连'
    },
  },
  {
    title: '自动更新',
    key: 'auto_update',
    render: (row) => {
      const meta = globalByName.value.get(row.name)
      if (!meta) return '—'
      return meta.auto_update ? `每 ${meta.interval} 秒` : '关闭'
    },
  },
  {
    title: '运行状态',
    key: 'status',
    render: (row) => {
      const view = statesByName.value.get(row.name)
      if (!view?.applied) return '待保存并应用'
      return h(NSpace, { size: 4, vertical: true }, () => [
        `${view.running ? `${view.node_count} 个节点` : 'Stack 未运行'}${view.pending ? ' · 有待应用修改' : ''}`,
        `最近成功：${timeLabel(view.last_success_at)}`,
        `最近尝试：${timeLabel(view.last_attempt_at)}`,
        view.last_error ? h(NText, { type: 'error' }, () => view.last_error) : null,
      ])
    },
  },
  {
    title: '操作',
    key: 'actions',
    width: 260,
    render: (row) => {
      const view = statesByName.value.get(row.name)
      return h(NSpace, { size: 4 }, () => [
        h(NButton, {
          size: 'small',
          disabled: props.dirty || !view?.running || !view.applied || !view.id || updating.value !== null,
          loading: (view?.id && updating.value === view.id) || view?.updating,
          onClick: () => updateRuntime(view),
        }, () => '立即更新'),
        h(NButton, {
          size: 'small',
          disabled: !view?.applied || !view.running || !view.id,
          onClick: () => { if (view) nodesFor.value = view },
        }, () => '节点'),
        h(NPopconfirm, { onPositiveClick: () => removeRef(row._index) }, {
          trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true }, () => '移除引用'),
          default: () => '从当前 Stack 移除该订阅来源，并从代理组中取消引用？',
        }),
      ])
    },
  },
])

const nodeColumns: DataTableColumns<Node> = [
  { title: '节点名称', key: 'name' },
  { title: '协议', key: 'type', width: 110 },
  { title: '服务器', key: 'server', render: (row) => row.server || '—' },
  { title: '端口', key: 'port', width: 80, render: (row) => row.port || '—' },
  { title: '操作', key: 'actions', width: 80, render: (row) => h(NButton, { size: 'small', onClick: () => showNode(row) }, () => '详情') },
]
</script>

<template>
  <NCard title="引用的订阅来源" size="small" style="margin-top: 20px">
    <template #header-extra>
      <NSpace align="center" :size="12">
        <RouterLink :to="{ name: 'upstream-nodes', query: { tab: 'providers' } }" target="_blank" rel="noopener">
          管理全局订阅来源 ↗
        </RouterLink>
        <NButton size="small" type="primary" @click="openAttach">引用订阅来源</NButton>
      </NSpace>
    </template>
    <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
      订阅来源在「独立与订阅节点 → 订阅来源」集中管理；此处选择当前 Stack 引用的订阅来源，并在代理组中通过 <NText code>use</NText> 使用。
      新增或移除引用后需保存并应用；更新订阅节点无需重启 Stack。
    </NAlert>
    <NAlert v-if="dirty" type="warning" :bordered="false" style="margin-bottom: 12px">请先保存修改。更新使用当前已应用的订阅配置。</NAlert>
    <NAlert v-if="allRefErrors.length" type="error" :bordered="false" style="margin-bottom: 12px">
      <div v-for="(item, idx) in allRefErrors" :key="idx">{{ item }}</div>
    </NAlert>
    <NAlert v-if="status.error.value" type="error" :bordered="false" style="margin-bottom: 12px">{{ status.error.value }}</NAlert>
    <NDataTable :columns="columns" :data="rows" :scroll-x="980" size="small">
      <template #empty>
        <NEmpty description="当前 Stack 尚未引用订阅来源" />
      </template>
    </NDataTable>
  </NCard>

  <NDrawer :show="attaching" :width="520" @update:show="(value) => !value && (attaching = false)">
    <NDrawerContent title="引用订阅来源" closable>
      <NForm label-placement="top">
        <NFormItem label="选择全局订阅来源" required>
          <NSpace vertical style="width: 100%">
            <NSelect
              v-model:value="attachNames"
              multiple
              filterable
              :options="availableOptions"
              placeholder="选择一个或多个订阅来源"
            />
            <RouterLink :to="{ name: 'upstream-nodes', query: { tab: 'providers' } }" target="_blank" rel="noopener">
              没有想要的来源？去「订阅来源」新建 ↗
            </RouterLink>
          </NSpace>
        </NFormItem>
        <NFormItem label="加入代理组">
          <NSelect
            v-model:value="selectedGroups"
            multiple
            :options="stack.mihomo.groups.map((group) => ({ label: group.name, value: group.name }))"
          />
        </NFormItem>
      </NForm>
      <template #footer>
        <NSpace align="center">
          <NText depth="3" style="font-size: 12px">暂存后回到页面点「保存」才会写入</NText>
          <NButton @click="attaching = false">取消</NButton>
          <NButton type="primary" :disabled="!attachNames.length" @click="confirmAttach">确认引用</NButton>
        </NSpace>
      </template>
    </NDrawerContent>
  </NDrawer>

  <NDrawer :show="nodesFor !== null" width="min(900px, 100vw)" @update:show="(value) => !value && (nodesFor = null)">
    <NDrawerContent :title="`${nodesFor?.name ?? ''} · 当前节点`" closable>
      <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
        以下显示本 Stack 已应用筛选条件后的实时节点。如需勾选「直连节点」或编辑订阅地址与过滤规则，请前往「<RouterLink :to="{ name: 'upstream-nodes', query: { tab: 'providers' } }">独立与订阅节点 → 订阅来源</RouterLink>」。
      </NAlert>
      <NAlert v-if="dirty || nodesFor?.pending" type="warning" :bordered="false" style="margin-bottom: 12px">
        当前配置有未保存或未应用的修改，以下节点列表来自已应用版本。
      </NAlert>
      <NSpace justify="space-between" align="center" style="margin-bottom: 12px">
        <NText depth="3">共 {{ providerNodes?.length ?? 0 }} 个运行节点。</NText>
        <NInput v-model:value="nodeFilter" size="small" clearable placeholder="筛选节点" style="width: 220px" />
      </NSpace>
      <NAlert v-if="nodesError" type="error" :bordered="false" style="margin-top: 12px">{{ nodesError }}</NAlert>
      <NDataTable :columns="nodeColumns" :data="filteredProviderNodes" :loading="nodesLoading" :pagination="{ pageSize: 20 }" :scroll-x="780" size="small" style="margin-top: 12px" />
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
