<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  NAlert, NButton, NCard, NDataTable, NDynamicTags, NEmpty, NForm, NFormItem, NGrid, NGridItem, NIcon, NInput, NModal, NRadio, NRadioButton,
  NRadioGroup, NSelect, NSpace, NStep, NSteps, NTag, NText, NTooltip, useMessage, type DataTableColumns,
} from 'naive-ui'
import { RefreshOutline } from '@vicons/ionicons5'
import { api, emptyErrors, fieldState, splitProblem, type FormErrors, type Schemas } from '../api/client'
import EgressCell from '../components/EgressCell.vue'
import { usePolling } from '../composables/usePolling'
import InboundSummary from '../components/InboundSummary.vue'
import MihomoSummary from '../components/MihomoSummary.vue'
import FlowDiagram from '../components/FlowDiagram.vue'
import ErrorList from '../components/ErrorList.vue'
import ExportDialog from '../components/ExportDialog.vue'
import ImportDialog from '../components/ImportDialog.vue'
import UnitStatus from '../components/UnitStatus.vue'
import { useEgress } from '../composables/useEgress'
import { useMobile } from '../composables/useMobile'
import { runtime } from '../runtime'
import { edgeExitMeta, stackTopology, type FlowNode } from '../util/flow'
import { tipTitle } from '../util/table'

type Summary = Schemas['StackSummary']

const router = useRouter()
const route = useRoute()
const mobile = useMobile()
const message = useMessage()
const stacks = ref<Summary[]>([])
const loading = ref(true)
const checked = ref<string[]>([])
const showImport = ref(false)
const showExport = ref(false)

async function load() {
  loading.value = true
  const { data } = await api.GET('/api/stacks')
  stacks.value = data?.stacks ?? []
  loading.value = false
}

onMounted(() => {
  load()
  // 初始化清单等入口用 ?create=1 直接打开新建向导。
  if (route.query.create) {
    void openWizard()
    router.replace({ query: { ...route.query, create: undefined } })
  }
})

// 流量拓扑：展开状态记在浏览器里。
const topology = computed(() => stackTopology(stacks.value))
const showTopology = ref(readTopologyPreference())
function readTopologyPreference(): boolean {
  try {
    return localStorage.getItem('psw-stack-topology') !== 'hidden'
  } catch {
    return true
  }
}
watch(showTopology, (show) => {
  try {
    localStorage.setItem('psw-stack-topology', show ? 'shown' : 'hidden')
  } catch {
    // 存不下时只在本次会话生效。
  }
})
// 点击拓扑中的类别节点筛选下方列表，再次点击同一节点取消。
type QuickFilter = 'all' | 'remote-host' | 'raw' | 'provider' | 'auto' | 'other'
const quickFilter = ref<QuickFilter>('all')
const topologyFilter = ref<{ node: string; label: string; stackIds: number[] } | null>(null)
const tablePanel = ref<{ $el: HTMLElement } | null>(null)
function selectTopology(node: FlowNode) {
  if (node.stackId) {
    void router.push({ name: 'stack', params: { id: node.stackId } })
    return
  }
  if (!node.filter) return
  quickFilter.value = 'all'
  if (topologyFilter.value?.node === node.id) {
    topologyFilter.value = null
    return
  }
  topologyFilter.value = { node: node.id, ...node.filter }
  tablePanel.value?.$el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
function matchesQuickFilter(row: Summary, filter: QuickFilter): boolean {
  if (filter === 'all') return true
  if (filter === 'auto') return row.role === 'auto'
  if (row.role !== 'edge') return false
  const meta = edgeExitMeta(row)
  if (filter === 'remote-host') return meta.hasRemoteHost
  if (filter === 'raw') return meta.hasRaw
  if (filter === 'provider') return meta.hasProvider
  return !meta.hasRemoteHost && !meta.hasRaw && !meta.hasProvider
}
const quickFilterOptions = computed(() => {
  const candidates: { value: QuickFilter; label: string; always?: boolean }[] = [
    { value: 'all', label: '全部', always: true },
    { value: 'remote-host', label: '远端主机', always: true },
    { value: 'raw', label: '独立节点', always: true },
    { value: 'provider', label: '订阅节点' },
    { value: 'auto', label: '聚合测速', always: true },
    { value: 'other', label: '直连 / 外代' },
  ]
  return candidates
    .map((item) => ({
      ...item,
      count: stacks.value.filter((row) => matchesQuickFilter(row, item.value)).length,
    }))
    .filter((item) => item.always || item.count > 0)
})
watch(quickFilter, (value) => {
  if (value !== 'all') topologyFilter.value = null
})
// 列表重新加载后按新的拓扑更新筛选；对应类别消失时取消筛选。
watch(topology, (graph) => {
  const current = topologyFilter.value
  if (!current) return
  const node = graph.nodes.find((item) => item.id === current.node)
  topologyFilter.value = node?.filter ? { node: node.id, ...node.filter } : null
})
const shownStacks = computed(() => {
  const filter = topologyFilter.value
  if (filter) return stacks.value.filter((stack) => filter.stackIds.includes(stack.id))
  return stacks.value.filter((stack) => matchesQuickFilter(stack, quickFilter.value))
})

// 出口 IP：优先读取浏览器本地缓存，没有缓存时查询，手动刷新后更新缓存。
const egress = useEgress()
const health = usePolling(() => true, async (signal) => {
  const { data, error } = await api.GET('/api/runtime/egress-health', { signal })
  if (error || !data) throw new Error('后台出口状态刷新失败')
  return data
})
const healthByID = computed(() => new Map(health.data.value?.stacks.map((item) => [item.stack_id, item]) ?? []))
const egressTargets = computed(() => stacks.value.filter((stack) => stack.mihomo_enabled))
watch(egressTargets, (targets) => egress.ensure(targets))
// mihomo 从停止变为运行后自动重新检测。
watch(
  () => egressTargets.value.filter((stack) => egress.states[stack.id]?.status === 'stopped' && mihomoActive(stack.name)),
  (started) => started.forEach((stack) => egress.refreshOne(stack)),
)

/** 角色保留英文名，并按出口类型细分显示中文含义。 */
function roleLabel(row: Summary) {
  if (row.role === 'auto') return 'auto · 聚合测速'
  return edgeExitMeta(row).label
}

function mihomoActive(name: string): boolean {
  return runtime.stacks[name]?.units.some((unit) => unit.unit.includes('mihomo') && unit.active === 'active') ?? false
}

/** 窄屏按此顺序优先显示名称、运行状态和出口 IP，入站和监听在编辑页查看。 */
const mobileKeys = ['name', 'runtime', 'egress']

/** 名称列的第二行：角色、标签和成员或远端主机，合并显示以省出列宽。 */
function nameCell(row: Summary) {
  const remoteHosts = row.role === 'edge' ? edgeExitMeta(row).remoteHosts : []
  const meta = [
    h(NText, { depth: 3, style: 'font-size: 12px' }, () => roleLabel(row)),
    row.relays_only && row.role === 'edge'
      ? h(NTooltip, null, {
          trigger: () => h(NTag, { size: 'tiny', type: 'warning', bordered: false }, () => '应为 auto'),
          default: () => '所有上游都引用其他 stack 的入站，按结构是聚合 stack。到编辑页「基本」中把角色改为 auto。',
        })
      : null,
    ...row.labels.map((label) => h(NTag, { size: 'tiny', bordered: false }, () => label)),
    row.loopback ? h(NTag, { size: 'tiny', type: 'info', bordered: false }, () => '仅本机') : null,
  ]
  return h('div', { class: 'name-cell' }, [
    h(RouterLink, { to: { name: 'stack', params: { id: row.id } } }, { default: () => row.name }),
    h('div', { class: 'name-meta' }, meta),
    row.role === 'auto'
      ? h(NText, { depth: 3, style: 'font-size: 12px' }, () => `成员：${row.members.join('、') || '无'}`)
      : remoteHosts.length
        ? h(NText, { depth: 3, style: 'font-size: 12px' }, () => `远端：${remoteHosts.join('、')}`)
        : null,
  ])
}

/** 运行列：启用状态只在非默认时显示（停用、保持停止），后面跟进程状态。 */
function runtimeCell(row: Summary) {
  if (!row.enabled) return h(NTag, { size: 'small' }, () => '停用')
  return h(NSpace, { size: 4, align: 'center', vertical: false, wrap: true }, () => [
    row.desired_running ? null : h(NTag, { size: 'small', type: 'warning' }, () => '保持停止'),
    h(UnitStatus, { stack: row.name, actions: true, wrap: true, compact: true }),
  ])
}

// 左侧固定的列用像素宽度；其余列按比例分配（以最小表宽 1080px 为基准换算），
// 表格比最小宽度宽时多出的空间分给各列，不会全部落在最后一列。
const allColumns: DataTableColumns<Summary> = [
  { type: 'selection', fixed: 'left' },
  {
    title: tipTitle('名称', '名称下方是角色、出口去向和标签。edge 会按实际出口细分显示为远端主机、独立节点、订阅节点、混合出口、本机直连或外部代理；auto 为聚合测速，汇总多个 edge stack 的入站按测速或负载均衡挑选出口。'),
    key: 'name',
    width: 190,
    fixed: 'left',
    render: nameCell,
  },
  // 紧凑显示：运行中只显示进程名；状态标签较多时在列内换行，不溢出到相邻列。
  {
    title: tipTitle('运行', '停用：不生成配置。保持停止：生成配置但让进程保持停止，在 stack 的「基本」页切换。进程标签：绿色运行中，灰色未生成或按设置停止，红色失败或本应运行却已停止，蓝色、黄色为启动中、停止中。'),
    key: 'runtime',
    width: '21%',
    render: runtimeCell,
  },
  {
    title: tipTitle(
      '出口 IP',
      '地址由浏览器经该 stack 的 mihomo 查询（IPv4 优先用 ipinfo.io），结果缓存在当前浏览器，点顶部按钮或行内刷新按钮重新检测；IPv6 有地址时才显示第二行。行首圆点是服务端定时检测的结果：绿色正常，黄色待确认，红色异常，灰色未检测或暂停，异常时圆点旁附文字。后台查到的 IPv4 与浏览器结果不同时会额外提示。悬停查看完整地区、运营商和检测详情。',
    ),
    key: 'egress',
    // 放得下完整的 IPv4 和常见长度的 IPv6。
    width: '27%',
    render: (row) =>
      h(EgressCell, {
        state: egress.states[row.id],
        mihomoEnabled: row.mihomo_enabled,
        health: healthByID.value.get(row.id),
        healthError: health.error.value,
        onRefresh: () => egress.refreshOne(row),
      }),
  },
  {
    title: 'Xray 入站',
    key: 'inbounds',
    width: '18%',
    render: (row) => h(InboundSummary, { stack: row }),
  },
  {
    title: 'Mihomo 监听',
    key: 'mihomo',
    minWidth: 140,
    render: (row) => h(MihomoSummary, { stack: row }),
  },
]
const columnKey = (column: (typeof allColumns)[number]) => ('key' in column ? String(column.key) : '')
const columns = computed(() => {
  if (!mobile.value) return allColumns
  const picked = mobileKeys.flatMap((key) => allColumns.filter((column) => columnKey(column) === key))
  return [allColumns[0], ...picked]
})

const rowKey = (row: Summary) => row.name

// 新建向导
const wizard = ref(false)
const step = ref(1)
type Template = 'pair' | 'auto-url-test' | 'load-balance'
const draft = ref({ template: 'pair' as Template, name: '', labels: [] as string[], members: [] as string[] })
const errors = ref<FormErrors>(emptyErrors())
const creating = ref(false)
/** 用户数；入站要引用用户，没有用户时不能创建 stack。null 表示还没查询到。 */
const userCount = ref<number | null>(null)
const noUsers = computed(() => userCount.value === 0)

const templates: { value: Template; title: string; diagram: string }[] = [
  { value: 'pair', title: 'pair · 单节点链路', diagram: '客户端 → Xray 入站 → Mihomo → 上游节点' },
  { value: 'auto-url-test', title: 'auto-url-test · 自动测速', diagram: '客户端 → Xray → Mihomo url-test → 多个 edge 的 relay' },
  { value: 'load-balance', title: 'load-balance · 负载均衡', diagram: '客户端 → Xray → Mihomo load-balance → 多个 edge 的 relay' },
]
const isAuto = computed(() => draft.value.template !== 'pair')
const memberOptions = computed(() =>
  stacks.value
    .filter((s) => s.role === 'edge' && s.inbounds.some((i) => i.name === 'relay' && i.protocol === 'socks5'))
    .map((s) => ({ label: s.name, value: s.name })),
)

async function openWizard() {
  draft.value = { template: 'pair', name: '', labels: [], members: [] }
  errors.value = emptyErrors()
  step.value = 1
  wizard.value = true
  userCount.value = null
  const { data } = await api.GET('/api/users')
  userCount.value = data?.users.length ?? null
}

/** 向导只有名称和成员两个可以定位错误的控件，其他字段的错误要显示在顶部，否则点了创建没有任何反应。 */
function wizardErrors(problem: Parameters<typeof splitProblem>[0]): FormErrors {
  const out = splitProblem(problem, '创建失败')
  for (const [field, text] of Object.entries(out.fields)) {
    if (field !== 'name' && field !== 'members') {
      out.global.push(text)
      delete out.fields[field]
    }
  }
  return out
}

async function create() {
  creating.value = true
  const { data, error } = await api.POST('/api/stacks', { body: { ...draft.value, members: isAuto.value ? draft.value.members : [] } })
  creating.value = false
  if (error) {
    errors.value = wizardErrors(error)
    step.value = errors.value.fields.name ? 2 : step.value
    return
  }
  wizard.value = false
  message.success('已创建，端口已自动分配，凭据已随机生成')
  router.push({ name: 'stack', params: { id: data!.id } })
}
</script>

<template>
  <NCard title="流量拓扑" size="small" style="margin-bottom: 20px">
    <template #header-extra>
      <NButton text size="small" @click="showTopology = !showTopology">{{ showTopology ? '收起' : '展开' }}</NButton>
    </template>
    <template v-if="showTopology">
      <NText v-if="topology.summary" strong tag="div" class="topology-summary">{{ topology.summary }}</NText>
      <NText depth="3" tag="div" class="topology-help">
        箭头上的数字是走这条路的 Stack 数量；悬停节点查看包含的 Stack，点击节点筛选下方列表。
      </NText>
      <FlowDiagram v-if="topology.nodes.length" :nodes="topology.nodes" :edges="topology.edges" :columns="topology.columns" :selected="topologyFilter?.node" @select="selectTopology" />
      <NText v-else-if="!loading" depth="3">还没有 stack。</NText>
    </template>
  </NCard>

  <NCard ref="tablePanel" title="Stack 列表" class="table-panel">
    <template #header-extra>
      <NSpace justify="end">
        <NButton :loading="egress.refreshing.value" :disabled="!egressTargets.length" @click="egress.refresh(egressTargets)">
          <template #icon><NIcon><RefreshOutline /></NIcon></template>
          出口 IP
        </NButton>
        <NButton @click="showImport = true">导入</NButton>
        <NButton :disabled="!checked.length" @click="showExport = true">导出所选</NButton>
        <NButton type="primary" @click="openWizard">新建 Stack</NButton>
      </NSpace>
    </template>
    <NSpace v-if="stacks.length || topologyFilter" justify="space-between" align="center" :size="8" wrap class="topology-filter">
      <NRadioGroup v-if="stacks.length" v-model:value="quickFilter" size="small" @update:value="() => { topologyFilter = null }">
        <NRadioButton v-for="item in quickFilterOptions" :key="item.value" :value="item.value">
          {{ item.label }} ({{ item.count }})
        </NRadioButton>
      </NRadioGroup>
      <NSpace v-if="topologyFilter" align="center" :size="8">
        <NText depth="3">按流量拓扑筛选：</NText>
        <NTag closable type="info" :bordered="false" @close="topologyFilter = null">{{ topologyFilter.label }} · {{ shownStacks.length }} / {{ stacks.length }}</NTag>
      </NSpace>
    </NSpace>
    <NDataTable
      v-model:checked-row-keys="checked"
      :columns="columns"
      :data="shownStacks"
      :loading="loading"
      :row-key="rowKey"
      :scroll-x="mobile ? 720 : 1080"
      class="pre-line"
    >
      <template #empty>
        <div v-if="loading" />
        <NEmpty v-else description="还没有 Stack。Stack 是一组独立运行的 xray / mihomo 进程，即一个代理实例。">
          <template #extra><NButton size="small" type="primary" @click="openWizard">创建第一个 Stack</NButton></template>
        </NEmpty>
      </template>
    </NDataTable>
    <NText v-if="mobile && stacks.length" depth="3" class="mobile-table-note">窄屏只显示运行状态和出口 IP，左右滑动查看更多；入站和监听在编辑页查看。</NText>
  </NCard>

  <NModal v-model:show="wizard" preset="card" title="新建 stack" style="max-width: 760px">
    <NSteps :current="step" size="small" style="margin-bottom: 16px">
      <NStep title="模板" />
      <NStep title="基本信息" />
      <NStep v-if="isAuto" title="成员" />
    </NSteps>
    <NAlert v-if="noUsers" type="warning" :bordered="false" style="margin-bottom: 12px">
      当前没有用户。stack 的入站要引用用户，请先<RouterLink :to="{ name: 'users' }">创建用户</RouterLink>。
    </NAlert>
    <ErrorList :errors="errors.global" title="创建失败" />

    <NRadioGroup v-if="step === 1" v-model:value="draft.template" style="width: 100%">
      <NGrid :cols="3" :x-gap="12" responsive="screen" item-responsive>
        <NGridItem v-for="t in templates" :key="t.value" span="3 m:1">
          <NCard size="small" hoverable :class="{ selected: draft.template === t.value }" @click="draft.template = t.value">
            <NRadio :value="t.value">{{ t.title }}</NRadio>
            <NText depth="3" tag="div" style="margin-top: 8px; font-size: 12px">{{ t.diagram }}</NText>
          </NCard>
        </NGridItem>
      </NGrid>
    </NRadioGroup>

    <NForm v-if="step === 2" label-placement="left" label-width="80">
      <NFormItem label="名称" required v-bind="fieldState(errors, 'name', '字母或数字开头，可含 _ . -')">
        <NInput v-model:value="draft.name" placeholder="例如 usa1" />
      </NFormItem>
      <NFormItem label="标签">
        <NDynamicTags v-model:value="draft.labels" />
      </NFormItem>
      <NAlert type="info" :bordered="false">端口从端口池自动分配，UUID、secret 和密码随机生成；创建后可在编辑页调整。</NAlert>
    </NForm>

    <NForm v-if="step === 3 && isAuto" label-placement="top">
      <NFormItem label="成员" v-bind="fieldState(errors, 'members', '只列出带 relay SOCKS5 入站的 edge stack')">
        <NSelect v-model:value="draft.members" :options="memberOptions" multiple filterable />
      </NFormItem>
    </NForm>

    <template #footer>
      <NSpace justify="end">
        <NButton v-if="step > 1" @click="step--">上一步</NButton>
        <NButton v-if="step === 1 || (step === 2 && isAuto)" type="primary" :disabled="noUsers || (step === 2 && !draft.name)" @click="step++">下一步</NButton>
        <NButton
          v-else
          type="primary"
          :loading="creating"
          :disabled="noUsers || !draft.name || (isAuto && !draft.members.length)"
          @click="create"
        >
          创建
        </NButton>
      </NSpace>
    </template>
  </NModal>

  <ImportDialog v-model:show="showImport" scope="stacks" @done="load" />
  <ExportDialog v-model:show="showExport" scope="stacks" :stacks="checked" />
</template>

<style scoped>
.selected {
  border-color: var(--n-color-target, #18a058);
}
.topology-summary { margin-bottom: 4px; font-size: 14px; }
.topology-help { margin-bottom: 8px; font-size: 13px; }
.topology-filter { margin-bottom: 12px; }
.pre-line :deep(td) {
  white-space: pre-line;
}
.pre-line :deep(.name-cell) { display: flex; flex-direction: column; gap: 2px; min-width: 0; white-space: normal; }
.pre-line :deep(.name-meta) { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
</style>
