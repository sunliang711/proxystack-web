<script setup lang="ts">
import { computed, h, onMounted, onScopeDispose, ref, watch, type VNodeChild } from 'vue'
import { RouterLink } from 'vue-router'
import {
  NAlert, NButton, NCard, NCollapse, NCollapseItem, NDataTable, NDescriptions, NDescriptionsItem, NDrawer, NDrawerContent,
  NEmpty, NForm, NFormItem, NInput, NInputNumber, NModal, NPopconfirm, NRadioButton, NRadioGroup, NSelect, NSpace, NSwitch,
  NTag, NText, useMessage, type DataTableColumns,
} from 'naive-ui'
import { api, emptyErrors, fieldState, MASKED, problemMessage, splitProblem, type FormErrors, type Schemas } from '../api/client'
import CopyableCode from '../components/CopyableCode.vue'
import EntityLink from '../components/EntityLink.vue'
import ErrorList from '../components/ErrorList.vue'
import RemoteHostClientsDrawer from '../components/RemoteHostClientsDrawer.vue'
import TemplateInput from '../components/TemplateInput.vue'
import UserMultiPicker from '../components/UserMultiPicker.vue'
import { useBackgroundTask } from '../composables/useBackgroundTask'
import { taskCenter } from '../tasks'
import { formatTime } from '../util/format'
import { regions, xrayLogLevels } from '../util/options'

type RemoteHost = Schemas['RemoteHost']
type RemoteHostView = Schemas['RemoteHostView']
type InspectResult = Schemas['InspectResult']
type User = Schemas['User']
type UserRef = Schemas['UserRef']

const message = useMessage()
const loading = ref(false)
const hosts = ref<RemoteHostView[]>([])
const users = ref<User[]>([])
const identity = ref<Schemas['SSHPublishIdentityView'] | null>(null)
const generatingKey = ref(false)

const inspectingId = ref<number | null>(null)
const applyingId = ref<number | null>(null)
const saving = ref(false)
const probingHostKey = ref(false)
const generatingReality = ref(false)
const adoptingName = ref('')

const inspectModal = ref<{ host: RemoteHostView; result: InspectResult } | null>(null)
const clientsHost = ref<RemoteHostView | null>(null)
const editing = ref<{ id?: number; allowModeSwitch: boolean; setupMode: 'adopt' | 'deploy'; draft: RemoteHost; authorizedKeysEntry?: string } | null>(null)
const errors = ref<FormErrors>(emptyErrors())
const overridesOpen = ref<string[]>([])
const userFilter = ref('')

const trackedApplyIds = new Set<number>()
const trackTask = useBackgroundTask(() => {
  trackedApplyIds.clear()
  void load(true)
})
onScopeDispose(taskCenter.onFinished((task) => {
  if (task.source === 'task' && task.kind === 'remote-host-apply' && !trackedApplyIds.delete(task.id) && hosts.value.some((h) => h.applying)) {
    void load(true)
  }
}))

async function load(silent = false) {
  if (silent !== true) loading.value = true
  const [idRes, hostRes, userRes] = await Promise.all([
    api.GET('/api/ssh/identity'),
    api.GET('/api/remote-hosts'),
    api.GET('/api/users'),
  ])
  if (silent !== true) loading.value = false
  if (idRes.data) identity.value = idRes.data
  if (hostRes.data) {
    hosts.value = hostRes.data
    if (clientsHost.value?.id) {
      clientsHost.value = hosts.value.find((item) => item.id === clientsHost.value?.id) ?? null
    }
  }
  if (userRes.data) users.value = userRes.data.users
}

onMounted(load)

async function generatePanelKey() {
  generatingKey.value = true
  const { data, error } = await api.POST('/api/ssh/identity')
  generatingKey.value = false
  if (error || !data) {
    message.error(problemMessage(error, '生成面板 SSH 密钥失败'))
    return
  }
  identity.value = data
  message.success('全系统面板 SSH 密钥已生成')
}

function blankHost(): RemoteHost {
  return {
    name: '',
    enabled: true,
    ssh_host: '',
    ssh_port: 22,
    ssh_user: 'root',
    host_key_algorithm: 'ssh-ed25519',
    host_key_fingerprint: '',
    protocol: 'vless',
    inbound_tag: '',
    server: '',
    port: 443,
    api_port: 18080,
    log_level: 'warning',
    tls_mode: 'nginx',
    domain: '',
    acme_email: '',
    ws_path: '/vmess-websocket',
    local_port: 10086,
    listen_mode: 'dual',
    flow: 'xtls-rprx-vision',
    reality_dest: 'www.microsoft.com:443',
    reality_server_names: ['www.microsoft.com'],
    reality_private_key: '',
    reality_public_key: '',
    reality_short_ids: [],
    reality_fingerprint: 'chrome',
    users: [],
    clients: [],
    preserved_inbounds: [],
    direct_sub: false,
    direct_suffix: '',
    region: '',
    remark: '',
    display_template: '',
  }
}

function openCreate() {
  errors.value = emptyErrors()
  userFilter.value = ''
  overridesOpen.value = []
  editing.value = { allowModeSwitch: true, setupMode: 'adopt', draft: blankHost() }
}

function openEdit(view: RemoteHostView) {
  errors.value = emptyErrors()
  userFilter.value = ''
  overridesOpen.value = []
  const neverInspected = Date.parse(view.last_apply_at) <= 0 && !view.last_inspect?.os
  const hasCustomNode =
    view.protocol === 'vmess' ||
    view.users.length > 0 ||
    view.clients.length > 0 ||
    view.direct_sub ||
    (!!view.reality_dest && view.reality_dest !== 'www.microsoft.com:443')
  const draft: RemoteHost = JSON.parse(JSON.stringify({
    id: view.id,
    name: view.name,
    enabled: view.enabled,
    ssh_host: view.ssh_host,
    ssh_port: view.ssh_port,
    ssh_user: view.ssh_user,
    host_key_algorithm: view.host_key_algorithm,
    host_key_fingerprint: view.host_key_fingerprint,
    protocol: view.protocol,
    inbound_tag: view.inbound_tag ?? '',
    server: view.server,
    port: view.port,
    api_port: view.api_port,
    log_level: view.log_level ?? 'warning',
    tls_mode: view.tls_mode ?? 'nginx',
    domain: view.domain ?? '',
    acme_email: view.acme_email ?? '',
    ws_path: view.ws_path ?? '/vmess-websocket',
    local_port: view.local_port ?? 10086,
    listen_mode: view.listen_mode ?? 'dual',
    flow: view.flow ?? 'xtls-rprx-vision',
    reality_dest: view.reality_dest ?? 'www.microsoft.com:443',
    reality_server_names: view.reality_server_names ?? [],
    reality_private_key: view.reality_private_key ?? '',
    reality_public_key: view.reality_public_key ?? '',
    reality_short_ids: view.reality_short_ids ?? [],
    reality_fingerprint: view.reality_fingerprint ?? 'chrome',
    users: view.users ?? [],
    clients: view.clients ?? [],
    preserved_inbounds: view.preserved_inbounds ?? [],
    direct_sub: view.direct_sub,
    direct_suffix: view.direct_suffix ?? '',
    region: view.region ?? '',
    remark: view.remark ?? '',
    display_template: view.display_template ?? '',
  }))
  editing.value = {
    id: view.id,
    allowModeSwitch: neverInspected,
    setupMode: neverInspected && !hasCustomNode ? 'adopt' : 'deploy',
    draft,
    authorizedKeysEntry: view.authorized_keys_entry,
  }
}

watch(
  () => editing.value?.draft.ssh_host,
  (sshHost, prev) => {
    const draft = editing.value?.draft
    if (!draft) return
    if ((!draft.server || draft.server === prev) && sshHost) {
      draft.server = sshHost
    }
  },
)

watch(
  () => editing.value?.draft.protocol,
  (protocol) => {
    const draft = editing.value?.draft
    if (!draft) return
    if (protocol === 'vmess') {
      if (!draft.tls_mode) draft.tls_mode = 'nginx'
      if (!draft.ws_path) draft.ws_path = '/vmess-websocket'
      if (!draft.local_port) draft.local_port = 10086
    } else if (protocol === 'vless') {
      if (!draft.listen_mode) draft.listen_mode = 'dual'
      if (!draft.flow) draft.flow = 'xtls-rprx-vision'
      if (!draft.reality_dest) draft.reality_dest = 'www.microsoft.com:443'
      if (!draft.reality_fingerprint) draft.reality_fingerprint = 'chrome'
      if (!draft.reality_server_names?.length) draft.reality_server_names = ['www.microsoft.com']
    }
  },
)

async function probeHostKey() {
  if (!editing.value) return
  probingHostKey.value = true
  const { data, error } = await api.POST('/api/ssh/host-key', {
    body: { ssh_host: editing.value.draft.ssh_host, ssh_port: editing.value.draft.ssh_port || 22 },
  })
  probingHostKey.value = false
  if (error || !data) {
    message.error(problemMessage(error, '探测 SSH Host Key 失败'))
    return
  }
  editing.value.draft.host_key_algorithm = data.host_key_algorithm
  editing.value.draft.host_key_fingerprint = data.host_key_fingerprint
  message.success(`已获取 Host Key (${data.host_key_algorithm})`)
}

async function generateRealityKeys() {
  if (!editing.value) return
  generatingReality.value = true
  const { data, error } = await api.POST('/api/crypto/reality-keypair')
  generatingReality.value = false
  if (error || !data) {
    message.error(problemMessage(error, '生成 Reality 密钥对失败'))
    return
  }
  editing.value.draft.reality_private_key = data.private_key
  editing.value.draft.reality_public_key = data.public_key
  if (!editing.value.draft.reality_short_ids?.length) {
    editing.value.draft.reality_short_ids = [data.short_id]
  }
}

const realityServerNamesText = computed({
  get: () => (editing.value?.draft.reality_server_names ?? []).join(', '),
  set: (value: string) => {
    if (!editing.value) return
    editing.value.draft.reality_server_names = value.split(',').map((item) => item.trim()).filter(Boolean)
  },
})

const realityShortIdsText = computed({
  get: () => (editing.value?.draft.reality_short_ids ?? []).join(', '),
  set: (value: string) => {
    if (!editing.value) return
    editing.value.draft.reality_short_ids = value.split(',').map((item) => item.trim()).filter(Boolean)
  },
})

const selectedUsers = computed({
  get: () => [...new Set((editing.value?.draft.users ?? []).map((ref) => ref.user))],
  set: (nextNames: string[]) => {
    const draft = editing.value?.draft
    if (!draft) return
    const keep = new Set(nextNames)
    const existing = draft.users.filter((ref) => keep.has(ref.user))
    const seen = new Set(existing.map((ref) => ref.user))
    for (const name of nextNames) {
      if (!seen.has(name)) {
        existing.push({ user: name, profile: '', remark: '', display_template: '', tag: '' })
      }
    }
    draft.users = existing
  },
})

const selectedUserProfiles = computed(() => {
  const map: Record<string, string> = {}
  for (const ref of editing.value?.draft.users ?? []) {
    if (!(ref.user in map)) map[ref.user] = ref.profile ?? ''
  }
  return map
})

function setUserProfile(user: string, profile: string) {
  const draft = editing.value?.draft
  if (!draft) return
  const item = draft.users.find((ref) => ref.user === user)
  if (item) item.profile = profile
}

function addAllUsers() {
  selectedUsers.value = users.value.map((u) => u.name)
}

function removeAllUsers() {
  selectedUsers.value = []
}

function profileOptions(ref: UserRef) {
  const profiles = users.value.find((user) => user.name === ref.user)?.profiles ?? []
  return [{ label: 'default', value: '' }, ...profiles.filter((p) => p.name !== 'default').map((p) => ({ label: p.name, value: p.name }))]
}

const visibleUserRefs = computed(() => {
  const filter = userFilter.value.trim().toLowerCase()
  return (editing.value?.draft.users ?? [])
    .map((ref, index) => ({ ref, index }))
    .filter(({ ref }) => !filter || ref.user.toLowerCase().includes(filter))
})

async function saveHost(inspectAfter = false) {
  if (!editing.value) return
  saving.value = true
  const { id, setupMode, draft } = editing.value
  if (setupMode === 'adopt' && !draft.server) {
    draft.server = draft.ssh_host
  }
  const res = id
    ? await api.PUT('/api/remote-hosts/{id}', { params: { path: { id } }, body: draft })
    : await api.POST('/api/remote-hosts', { body: draft })
  saving.value = false
  if (res.error || !res.data) {
    errors.value = splitProblem(res.error)
    message.error(problemMessage(res.error, '保存远端主机失败'))
    return
  }
  const saved = res.data
  errors.value = emptyErrors()
  editing.value = null
  message.success('远端主机配置已保存')
  await load()
  if (inspectAfter) {
    await inspectHost(saved)
  }
}

async function removeHost(host: RemoteHostView) {
  if (!host.id) return
  const { error } = await api.DELETE('/api/remote-hosts/{id}', { params: { path: { id: host.id } } })
  if (error) {
    message.error(problemMessage(error, '删除远端主机失败'))
    return
  }
  message.success(`已删除远端主机 ${host.name}`)
  await load()
}

async function inspectHost(host: RemoteHostView) {
  if (!host.id) return
  inspectingId.value = host.id
  const { data, error } = await api.POST('/api/remote-hosts/{id}/inspect', { params: { path: { id: host.id } } })
  inspectingId.value = null
  if (error || !data) {
    message.error(problemMessage(error, '探测远端主机失败'))
    await load()
    return
  }
  inspectModal.value = { host, result: data }
  await load()
}

async function adoptInstance(host: RemoteHostView, instanceName: string) {
  if (!host.id) return
  adoptingName.value = instanceName
  const { data, error } = await api.POST('/api/remote-hosts/{id}/adopt', {
    params: { path: { id: host.id } },
    body: { instance: instanceName },
  })
  adoptingName.value = ''
  if (error || !data) {
    message.error(problemMessage(error, '接管实例失败'))
    return
  }
  inspectModal.value = null
  message.success(`已接管实例 ${instanceName} 的配置与存量客户端`)
  await load()
}

async function applyHost(host: RemoteHostView) {
  if (!host.id) return
  applyingId.value = host.id
  const { data, error } = await api.POST('/api/remote-hosts/{id}/apply', { params: { path: { id: host.id } } })
  applyingId.value = null
  if (error || !data) {
    message.error(problemMessage(error, '发起应用任务失败'))
    return
  }
  trackedApplyIds.add(data.task_id)
  trackTask(data.task_id)
  message.success(() => h(NSpace, { size: 8, align: 'center' }, () => [
    h('span', `已启动 ${host.name} 部署任务`),
    h(RouterLink, { to: { name: 'task-detail', params: { id: data.task_id } }, style: 'color: inherit; text-decoration: underline' }, () => '查看任务进度 ↗'),
  ]))
  await load(true)
}

function authorizedKeysSetupCommand(host: { ssh_user: string }, entry?: string) {
  if (!entry) return ''
  if (!/^[A-Za-z_][A-Za-z0-9_-]{0,31}$/.test(host.ssh_user)) return '# 请先填写合法的 SSH 用户名'
  const dir = host.ssh_user === 'root' ? '/root/.ssh' : `/home/${host.ssh_user}/.ssh`
  const qEntry = `'${entry.replace(/'/g, `'\\''`)}'`
  return `mkdir -p ${dir} && chmod 700 ${dir} && { grep -qxF ${qEntry} ${dir}/authorized_keys 2>/dev/null || echo ${qEntry} >> ${dir}/authorized_keys; } && chmod 600 ${dir}/authorized_keys`
}

const f = (path: string, hint?: string) => fieldState(errors.value, path, hint)

const columns: DataTableColumns<RemoteHostView> = [
  {
    title: '名称',
    key: 'name',
    minWidth: 140,
    render: (row): VNodeChild => h(NSpace, { vertical: true, size: 2 }, () => [
      h(NSpace, { size: 6, align: 'center' }, () => [
        h(NText, { strong: true }, () => row.name),
        !row.enabled ? h(NTag, { size: 'small', bordered: false }, () => '已禁用') : null,
        row.applying ? h(NTag, { size: 'small', type: 'info', bordered: false }, () => '应用中') : null,
        row.pending && !row.applying ? h(NTag, { size: 'small', type: 'warning', bordered: false }, () => '待应用') : null,
      ]),
      h(NText, { depth: 3, style: 'font-size: 12px' }, () => `${row.server}:${row.port}`),
    ]),
  },
  {
    title: 'SSH',
    key: 'ssh',
    minWidth: 170,
    render: (row) => `${row.ssh_user}@${row.ssh_host}:${row.ssh_port}`,
  },
  {
    title: '协议',
    key: 'protocol',
    minWidth: 150,
    render: (row) => {
      if (Date.parse(row.last_apply_at) <= 0 && !row.last_inspect?.os) {
        return h(NTag, { size: 'small', bordered: false }, () => '未探测')
      }
      return h(NSpace, { vertical: true, size: 2 }, () => [
        h(NTag, { size: 'small', type: row.protocol === 'vless' ? 'success' : 'info', bordered: false }, () =>
          row.protocol === 'vless' ? 'VLESS-Reality' : `VMess WS (${row.tls_mode || 'nginx'})`),
        row.domain ? h(NText, { depth: 3, style: 'font-size: 12px' }, () => row.domain) : null,
      ])
    },
  },
  {
    title: '用户与客户端',
    key: 'clients',
    minWidth: 160,
    render: (row) => h(NSpace, { size: 4, wrap: true }, () => [
      h(NTag, { size: 'small', bordered: false }, () => `${row.users.length} 托管`),
      h(NTag, { size: 'small', bordered: false, type: row.clients.length ? 'warning' : 'default' }, () => `${row.clients.length} 独立`),
      row.direct_sub ? h(NTag, { size: 'small', type: 'success', bordered: false }, () => '直连订阅') : null,
    ]),
  },
  {
    title: '最近探测 / 应用',
    key: 'status',
    minWidth: 200,
    render: (row) => h(NSpace, { vertical: true, size: 2 }, () => [
      row.last_apply_error
        ? h(NText, { type: 'error', style: 'font-size: 12px' }, () => `应用失败：${row.last_apply_error}`)
        : Date.parse(row.last_apply_at) > 0
          ? h(NText, { depth: 3, style: 'font-size: 12px' }, () => `应用：${formatTime(row.last_apply_at)}`)
          : h(NText, { depth: 3, style: 'font-size: 12px' }, () => '尚未下发应用（不会改动远端）'),
      row.last_inspect_error
        ? h(NText, { type: 'error', style: 'font-size: 12px' }, () => `探测失败：${row.last_inspect_error}`)
        : Date.parse(row.last_inspect_at) > 0
          ? h(NText, { depth: 3, style: 'font-size: 12px' }, () =>
            `探测：${formatTime(row.last_inspect_at)}${row.last_inspect?.instances?.length ? `（发现 ${row.last_inspect.instances.length} 个实例）` : ''}`)
          : h(NText, { depth: 3, style: 'font-size: 12px' }, () => '建议先点「探测」检查存量服务'),
    ]),
  },
  {
    title: '操作',
    key: 'actions',
    width: 310,
    fixed: 'right',
    render: (row) => {
      const neverInspected = Date.parse(row.last_inspect_at) <= 0 && Date.parse(row.last_apply_at) <= 0
      return h(NSpace, { size: 4, wrap: false }, () => [
        h(NButton, { size: 'small', type: neverInspected ? 'primary' : 'default', loading: inspectingId.value === row.id, onClick: () => inspectHost(row) }, () => '探测'),
        h(NButton, { size: 'small', onClick: () => { clientsHost.value = row } }, () => '独立客户端'),
        h(NPopconfirm, { onPositiveClick: () => applyHost(row) }, {
          trigger: () => h(NButton, { size: 'small', type: !neverInspected && row.pending ? 'primary' : 'default', loading: applyingId.value === row.id || row.applying }, () => '应用'),
          default: () => `通过 SSH 检查并同步配置到 ${row.ssh_host}（仅在配置变化或服务未运行时写入并重启 ${row.service_name}，并禁用旧 xray-traffic 定时器），继续？`,
        }),
        h(NButton, { size: 'small', onClick: () => openEdit(row) }, () => '编辑'),
        h(NPopconfirm, { onPositiveClick: () => removeHost(row) }, {
          trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true }, () => '删除'),
          default: () => `删除远端主机 ${row.name}？`,
        }),
      ])
    },
  },
]
</script>

<template>
  <NSpace vertical :size="20">
    <NCard title="面板 SSH 密钥">
      <template #header-extra>
        <NTag size="small" type="info" :bordered="false">全系统共用</NTag>
      </template>
      <NSpace v-if="identity?.configured" vertical :size="12">
        <NDescriptions :column="1" label-placement="left" bordered size="small" :label-style="{ width: '110px', whiteSpace: 'nowrap' }">
          <NDescriptionsItem label="公钥指纹"><NTag size="small">{{ identity.fingerprint }}</NTag></NDescriptionsItem>
          <NDescriptionsItem label="生成时间">{{ formatTime(identity.created_at) }}</NDescriptionsItem>
        </NDescriptions>
        <CopyableCode label="面板 SSH 公钥（配置到远端 root 或免密 sudo 用户的 authorized_keys）" :value="identity.public_key" />
        <NText depth="3">此公钥与「在线订阅发布」共用同一套 Ed25519 密钥；若之前已在订阅发布生成过密钥，可直接沿用。</NText>
      </NSpace>
      <NSpace v-else vertical :size="12">
        <NAlert type="info" :bordered="false">尚未生成面板 SSH 密钥。生成后将由远端主机与在线订阅发布共用。</NAlert>
        <NButton type="primary" :loading="generatingKey" @click="generatePanelKey">生成面板 SSH 密钥</NButton>
      </NSpace>
    </NCard>

    <NCard title="远端主机列表" class="table-panel">
      <template #header-extra>
        <NButton type="primary" :disabled="!identity?.configured" @click="openCreate">添加远端主机</NButton>
      </template>
      <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
        每台远端主机支持托管一个 Xray 独立节点（VMess WebSocket 或 VLESS-Reality 二选一）：可通过「探测」识别已有 Xray 配置与独立客户端并一键接管；
        点「应用」时会下发带 HandlerService、StatsService 与 inbound tag 的配置，同时关闭主机旧的 xray-traffic 定时器，改由面板统一按分钟采集流量。
      </NAlert>
      <NDataTable :columns="columns" :data="hosts" :loading="loading" :scroll-x="1100" size="small">
        <template #empty>
          <NEmpty description="尚未添加远端主机" />
        </template>
      </NDataTable>
    </NCard>
  </NSpace>

  <NDrawer :show="!!editing" :width="680" @update:show="(v) => !v && (editing = null)">
    <NDrawerContent v-if="editing" :title="editing.id ? `编辑远端主机：${editing.draft.name}` : '添加远端主机'" closable>
      <ErrorList :errors="errors.global" />
      <NForm label-placement="left" label-width="140">
        <NFormItem v-if="editing.allowModeSwitch" label="接入方式">
          <NRadioGroup v-model:value="editing.setupMode">
            <NRadioButton value="adopt">接管已有服务（先探测导入）</NRadioButton>
            <NRadioButton value="deploy">全新部署节点</NRadioButton>
          </NRadioGroup>
        </NFormItem>

        <NAlert v-if="editing.setupMode === 'adopt'" type="info" :bordered="false" style="margin-bottom: 16px">
          只填名称与 SSH 信息即可保存，<b>不会覆盖或修改远端现有服务</b>。保存后点击「探测 → 接管此实例」，即可把原节点协议参数、现有客户端以及附加的 SOCKS 等入站自动导入面板；最后点列表上的「应用」才会补全 API/Stats 并接管流量统计。
        </NAlert>
        <NAlert v-else type="info" :bordered="false" style="margin-bottom: 16px">
          此处保存仅写入面板配置，<b>不会直接改动远端机器</b>；若远端已有存量服务，请先用列表上的「探测 → 接管此实例」自动回填原配置。只有点击列表上的「应用」后才会真正通过 SSH 写入并重启远端服务。
        </NAlert>

        <NFormItem label="主机名称" required v-bind="f('name', '系统内唯一名称，用于统计与上游引用')">
          <NInput v-model:value="editing.draft.name" placeholder="例如 yang-us1" />
        </NFormItem>
        <NFormItem label="启用" v-bind="f('enabled')">
          <NSwitch v-model:value="editing.draft.enabled" />
        </NFormItem>

        <NCard size="small" title="SSH 连接与安全" style="margin-bottom: 16px">
          <NFormItem label="SSH 主机" required v-bind="f('ssh_host')">
            <NInput v-model:value="editing.draft.ssh_host" placeholder="IP 或域名" />
          </NFormItem>
          <NFormItem label="SSH 端口" required v-bind="f('ssh_port')">
            <NInputNumber v-model:value="editing.draft.ssh_port" :min="1" :max="65535" :show-button="false" />
          </NFormItem>
          <NFormItem label="SSH 用户" required v-bind="f('ssh_user', '安全边界要求：仅支持 root 或已配置免密 sudo 的用户')">
            <NInput v-model:value="editing.draft.ssh_user" placeholder="root" />
          </NFormItem>
          <NFormItem label="Host Key" required v-bind="f('host_key_fingerprint')">
            <NSpace vertical style="width: 100%" :size="8">
              <NSpace align="center">
                <NSelect
                  v-model:value="editing.draft.host_key_algorithm"
                  style="width: 190px"
                  :options="[
                    { label: 'ssh-ed25519', value: 'ssh-ed25519' },
                    { label: 'ecdsa-sha2-nistp256', value: 'ecdsa-sha2-nistp256' },
                    { label: 'ssh-rsa', value: 'ssh-rsa' },
                  ]"
                />
                <NButton size="small" :loading="probingHostKey" :disabled="!editing.draft.ssh_host" @click="probeHostKey">自动探测 Host Key</NButton>
              </NSpace>
              <NInput v-model:value="editing.draft.host_key_fingerprint" placeholder="SHA256:..." />
            </NSpace>
          </NFormItem>
          <CopyableCode
            v-if="editing.authorizedKeysEntry || identity?.public_key"
            label="在远端主机一键追加公钥命令"
            language="bash"
            :value="authorizedKeysSetupCommand(editing.draft, editing.authorizedKeysEntry || (identity?.public_key ? `${identity.public_key} proxystack-web` : ''))"
          />
        </NCard>

        <template v-if="editing.setupMode === 'deploy'">
        <NCard size="small" title="节点协议与参数（VMess / VLESS 二选一，仅点「应用」后写入远端）" style="margin-bottom: 16px">
          <NFormItem label="节点协议" required v-bind="f('protocol')">
            <NRadioGroup v-model:value="editing.draft.protocol">
              <NRadioButton value="vless">VLESS (Reality)</NRadioButton>
              <NRadioButton value="vmess">VMess (WebSocket)</NRadioButton>
            </NRadioGroup>
          </NFormItem>
          <NFormItem label="对外地址" required v-bind="f('server', '客户端与订阅连接的公网 IP 或域名')">
            <NInput v-model:value="editing.draft.server" />
          </NFormItem>
          <NFormItem label="对外端口" required v-bind="f('port')">
            <NInputNumber v-model:value="editing.draft.port" :min="1" :max="65535" :show-button="false" />
          </NFormItem>

          <template v-if="editing.draft.protocol === 'vmess'">
            <NFormItem label="TLS 终止方式" v-bind="f('tls_mode')">
              <NRadioGroup v-model:value="editing.draft.tls_mode">
                <NRadioButton value="nginx">Nginx 反代 (推荐)</NRadioButton>
                <NRadioButton value="xray">Xray 直出 TLS</NRadioButton>
              </NRadioGroup>
            </NFormItem>
            <NFormItem label="TLS 域名" required v-bind="f('domain')">
              <NInput v-model:value="editing.draft.domain" placeholder="node.example.com" />
            </NFormItem>
            <NFormItem label="ACME 邮箱" v-bind="f('acme_email', '自动申请/续签证书时使用')">
              <NInput v-model:value="editing.draft.acme_email" placeholder="admin@example.com" />
            </NFormItem>
            <NFormItem label="WS 路径" required v-bind="f('ws_path')">
              <NInput v-model:value="editing.draft.ws_path" placeholder="/ws" />
            </NFormItem>
            <NFormItem v-if="editing.draft.tls_mode !== 'xray'" label="本地回环端口" v-bind="f('local_port', 'Nginx 反代到 Xray 本机 127.0.0.1 的端口')">
              <NInputNumber v-model:value="editing.draft.local_port" :min="1" :max="65535" :show-button="false" />
            </NFormItem>
          </template>

          <template v-else>
            <NFormItem label="监听模式" v-bind="f('listen_mode')">
              <NRadioGroup v-model:value="editing.draft.listen_mode">
                <NRadioButton value="dual">双栈 (::)</NRadioButton>
                <NRadioButton value="ipv4">仅 IPv4 (0.0.0.0)</NRadioButton>
                <NRadioButton value="ipv6">仅 IPv6 (::)</NRadioButton>
              </NRadioGroup>
            </NFormItem>
            <NFormItem label="流控 (flow)" v-bind="f('flow')">
              <NSelect v-model:value="editing.draft.flow" clearable filterable tag :options="[{ label: 'xtls-rprx-vision', value: 'xtls-rprx-vision' }]" />
            </NFormItem>
            <NFormItem label="Reality Dest" required v-bind="f('reality_dest')">
              <NInput v-model:value="editing.draft.reality_dest" placeholder="www.microsoft.com:443" />
            </NFormItem>
            <NFormItem label="Server Names" required v-bind="f('reality_server_names', '逗号分隔')">
              <NInput v-model:value="realityServerNamesText" placeholder="www.microsoft.com" />
            </NFormItem>
            <NFormItem label="Private Key" v-bind="f('reality_private_key', '新建留空可自动生成；已保存的主机保持占位表示保留原私钥')">
              <NSpace vertical style="width: 100%" :size="6">
                <NInput
                  v-model:value="editing.draft.reality_private_key"
                  type="password"
                  show-password-on="click"
                  :placeholder="editing.draft.reality_private_key === MASKED ? '已保留原私钥' : '留空将自动生成'"
                />
                <NButton size="small" :loading="generatingReality" @click="generateRealityKeys">生成新 Reality 密钥对</NButton>
              </NSpace>
            </NFormItem>
            <NFormItem label="Public Key" v-bind="f('reality_public_key')">
              <NInput v-model:value="editing.draft.reality_public_key" placeholder="自动派生或由生成按钮填充" />
            </NFormItem>
            <NFormItem label="Short IDs" v-bind="f('reality_short_ids', '逗号分隔的十六进制 ShortID')">
              <NInput v-model:value="realityShortIdsText" placeholder="留空将自动生成" />
            </NFormItem>
            <NFormItem label="Fingerprint" v-bind="f('reality_fingerprint')">
              <NSelect v-model:value="editing.draft.reality_fingerprint" clearable filterable tag :options="['chrome', 'firefox', 'safari', 'ios', 'android', 'edge', 'random'].map((v) => ({ label: v, value: v }))" />
            </NFormItem>
          </template>

          <NCollapse>
            <NCollapseItem title="高级 Xray 参数" name="advanced">
              <NFormItem label="Xray API 端口" v-bind="f('api_port', '通过 SSH 隧道查询 HandlerService / StatsService 的本机端口')">
                <NInputNumber v-model:value="editing.draft.api_port" :min="1" :max="65535" :show-button="false" />
              </NFormItem>
              <NFormItem label="Inbound Tag" v-bind="f('inbound_tag', '留空自动使用 vmess-websocket 或 vless-reality')">
                <NInput v-model:value="editing.draft.inbound_tag" />
              </NFormItem>
              <NFormItem label="日志级别" v-bind="f('log_level')">
                <NSelect v-model:value="editing.draft.log_level" :options="xrayLogLevels.map((v) => ({ label: v, value: v }))" />
              </NFormItem>
            </NCollapseItem>
          </NCollapse>
        </NCard>

        <NCard size="small" title="托管用户与直连订阅">
          <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
            开启下方「加入直连订阅」后，会向所选「托管用户」下发直连该远端主机的订阅节点；虽然流量不经过本机 Stack，但面板会从远端 Xray 采集流量并<b>计入对应用户的个人用量，受限额、到期和停用联动管控</b>（与 Stack「上游 → 直连上游订阅」不同：Stack 那边只下发独立节点且<b>不统计流量</b>）。
            若该远端主机仅用于给本机 Stack 做中转上游且已有「独立客户端」可用，可保持关闭直连订阅，无需添加托管用户。
          </NAlert>
          <NFormItem label="托管用户" v-bind="f('users', '与 Stack 共用同一套面板用户及流量停用策略')">
            <UserMultiPicker
              v-model:value="selectedUsers"
              :users="users"
              :selected-profiles="selectedUserProfiles"
              :on-select-all="addAllUsers"
              :on-clear-all="removeAllUsers"
              @update:profile="setUserProfile"
            />
          </NFormItem>
          <NCollapse v-if="editing.draft.users.length" v-model:expanded-names="overridesOpen" style="margin-bottom: 12px">
            <NCollapseItem name="overrides" title="单用户档案与命名覆盖">
              <NInput v-if="editing.draft.users.length > 8" v-model:value="userFilter" size="small" clearable placeholder="筛选用户" style="margin-bottom: 8px" />
              <NCollapse accordion>
                <NCollapseItem v-for="{ ref, index } in visibleUserRefs" :key="ref.user" :name="ref.user">
                  <template #header>
                    <NSpace align="center" :size="6">
                      <EntityLink kind="user" :name="ref.user" target="_blank" rel="noopener" />
                      <NTag v-if="ref.profile" size="small">{{ ref.profile }}</NTag>
                    </NSpace>
                  </template>
                  <NFormItem label="档案" label-width="90">
                    <NSelect v-model:value="ref.profile" :options="profileOptions(ref)" />
                  </NFormItem>
                  <NFormItem label="remark" label-width="90" v-bind="f(`users[${index}].remark`)">
                    <NInput v-model:value="ref.remark" />
                  </NFormItem>
                  <NFormItem label="展示名模板" label-width="90" v-bind="f(`users[${index}].display_template`)">
                    <TemplateInput v-model:value="ref.display_template" />
                  </NFormItem>
                </NCollapseItem>
              </NCollapse>
            </NCollapseItem>
          </NCollapse>

          <NFormItem label="加入直连订阅" v-bind="f('direct_sub', '开启后向托管用户下发直连该远端主机的订阅节点')">
            <NSwitch v-model:value="editing.draft.direct_sub" />
          </NFormItem>
          <template v-if="editing.draft.direct_sub">
            <NFormItem label="节点后缀" v-bind="f('direct_suffix')">
              <NInput v-model:value="editing.draft.direct_suffix" placeholder="例如  [直连]" />
            </NFormItem>
            <NFormItem label="节点备注" v-bind="f('remark')">
              <NInput v-model:value="editing.draft.remark" />
            </NFormItem>
            <NFormItem label="展示名模板" v-bind="f('display_template')">
              <TemplateInput :value="editing.draft.display_template ?? ''" @update:value="(v: string) => { if (editing) editing.draft.display_template = v }" />
            </NFormItem>
            <NFormItem label="地区" v-bind="f('region')">
              <NSelect v-model:value="editing.draft.region" :options="regions" filterable clearable />
            </NFormItem>
          </template>
        </NCard>
        </template>
      </NForm>
      <template #footer>
        <NSpace justify="end">
          <NButton @click="editing = null">取消</NButton>
          <NButton v-if="editing.setupMode === 'adopt'" :loading="saving" :disabled="!editing.draft.name || !editing.draft.ssh_host" @click="saveHost(false)">仅保存 SSH</NButton>
          <NButton v-if="editing.setupMode === 'adopt'" type="primary" :loading="saving" :disabled="!editing.draft.name || !editing.draft.ssh_host" @click="saveHost(true)">保存并立即探测</NButton>
          <NButton v-else type="primary" :loading="saving" :disabled="!editing.draft.name || !editing.draft.ssh_host" @click="saveHost(false)">保存配置</NButton>
        </NSpace>
      </template>
    </NDrawerContent>
  </NDrawer>

  <NModal
    :show="!!inspectModal"
    preset="card"
    :title="`远端主机探测结果：${inspectModal?.host.name ?? ''}`"
    style="width: 780px; max-width: calc(100vw - 32px)"
    @update:show="(v) => !v && (inspectModal = null)"
  >
    <NSpace v-if="inspectModal" vertical :size="16">
      <NDescriptions :column="1" label-placement="left" bordered size="small" :label-style="{ width: '120px', whiteSpace: 'nowrap' }">
        <NDescriptionsItem label="系统架构">{{ inspectModal.result.os }} / {{ inspectModal.result.arch }}</NDescriptionsItem>
        <NDescriptionsItem label="特权检查">
          <NTag size="small" :type="inspectModal.result.sudo ? 'success' : 'error'">{{ inspectModal.result.sudo ? 'root / 免密 sudo 可用' : '权限不足' }}</NTag>
        </NDescriptionsItem>
        <NDescriptionsItem label="Xray">
          {{ inspectModal.result.xray_installed ? `已安装 (${inspectModal.result.xray_version || '未知版本'})` : '未安装（应用时自动安装）' }}
        </NDescriptionsItem>
        <NDescriptionsItem label="Nginx">
          {{ inspectModal.result.nginx_installed ? (inspectModal.result.nginx_active ? '已安装且运行中' : '已安装未启动') : '未安装' }}
        </NDescriptionsItem>
        <NDescriptionsItem label="公网 IPv4">{{ inspectModal.result.public_ipv4 || '—' }}</NDescriptionsItem>
        <NDescriptionsItem label="旧流量定时器">
          <NTag v-if="inspectModal.result.legacy_traffic_timers.length" size="small" type="warning">
            发现 {{ inspectModal.result.legacy_traffic_timers.join(', ') }}（应用时自动关闭）
          </NTag>
          <span v-else>无冲突</span>
        </NDescriptionsItem>
      </NDescriptions>

      <NCard v-if="inspectModal.result.stages?.length" size="small" title="探测阶段">
        <NSpace vertical :size="6">
          <NSpace v-for="stage in inspectModal.result.stages" :key="stage.name" align="center" :size="8">
            <NTag size="small" :type="stage.status === 'succeeded' ? 'success' : stage.status === 'failed' ? 'error' : 'default'">{{ stage.name }}</NTag>
            <NText>{{ stage.message }}</NText>
            <NText depth="3" style="font-size: 12px">{{ stage.duration_ms }}ms</NText>
          </NSpace>
        </NSpace>
      </NCard>

      <NCard size="small" title="发现的 Xray 实例">
        <NSpace v-if="inspectModal.result.instances.length" vertical :size="12">
          <NCard v-for="inst in inspectModal.result.instances" :key="inst.name" size="small" embedded>
            <NSpace justify="space-between" align="center">
              <NSpace vertical :size="4">
                <NSpace align="center" :size="8">
                  <NText strong>{{ inst.name }}</NText>
                  <NTag size="small" :type="inst.active ? 'success' : 'default'">{{ inst.active ? '运行中' : '未运行' }}</NTag>
                  <NTag size="small" type="info">{{ inst.protocol.toUpperCase() }} :{{ inst.port }}</NTag>
                  <NTag v-if="!inst.has_handler_service || !inst.has_stats_service" size="small" type="warning">缺少 API/Stats</NTag>
                </NSpace>
                <NText depth="3" style="font-size: 12px">
                  配置：{{ inst.config_path }} · Tag：{{ inst.inbound_tag || '未设置' }} · 已有客户端：{{ inst.clients.length }} 个
                  <template v-if="inst.preserved_inbounds?.length"> · 额外入站 {{ inst.preserved_inbounds.length }} 个将保留</template>
                </NText>
                <NText v-if="inst.clients.length" depth="3" style="font-size: 12px">
                  客户端预览：{{ inst.clients.map((c) => c.email).join('、') }}
                </NText>
              </NSpace>
              <NPopconfirm @positive-click="adoptInstance(inspectModal!.host, inst.name)">
                <template #trigger>
                  <NButton size="small" type="primary" :loading="adoptingName === inst.name">接管此实例</NButton>
                </template>
                接管后将覆盖当前面板中此主机的协议参数，并将上述现有客户端导入为「独立客户端」（原有配置里的其他入站如 SOCKS 也会保留），继续？
              </NPopconfirm>
            </NSpace>
          </NCard>
        </NSpace>
        <NEmpty v-else description="未在远端发现存量 Xray 实例，可直接点击「应用」全新部署" />
      </NCard>
    </NSpace>
  </NModal>

  <RemoteHostClientsDrawer :host="clientsHost" @close="clientsHost = null" @updated="() => void load()" />
</template>
