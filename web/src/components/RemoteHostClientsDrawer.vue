<script setup lang="ts">
import { computed, h, ref } from 'vue'
import {
  NAlert, NButton, NDataTable, NDrawer, NDrawerContent, NEmpty, NForm, NFormItem, NInput, NModal, NPopconfirm, NSpace, NSwitch, NTabPane, NTabs, NTag, NText,
  useMessage, type DataTableColumns,
} from 'naive-ui'
import { api, problemMessage, type Schemas } from '../api/client'
import CopyableCode from './CopyableCode.vue'
import { randomUUID } from '../util/generate'

type RemoteHostView = Schemas['RemoteHostView']
type RemoteHostClient = Schemas['RemoteHostClient']
type ClientConfig = Schemas['RemoteHostClientConfig']

const props = defineProps<{ host: RemoteHostView | null }>()
const emit = defineEmits<{ close: []; updated: [host: RemoteHostView] }>()
const message = useMessage()

const busy = ref(false)
const clientModal = ref<{ editing: boolean; draft: RemoteHostClient } | null>(null)
const configModal = ref<ClientConfig | null>(null)
const loadingConfigId = ref<number | null>(null)

function openAdd() {
  clientModal.value = {
    editing: false,
    draft: { email: '', uuid: randomUUID(), enabled: true, note: '' },
  }
}

function openEdit(client: RemoteHostClient) {
  clientModal.value = {
    editing: true,
    draft: { ...client },
  }
}

async function saveClient() {
  if (!props.host?.id || !clientModal.value) return
  const { editing, draft } = clientModal.value
  busy.value = true
  const res = editing && draft.id
    ? await api.PUT('/api/remote-hosts/{id}/clients/{client_id}', { params: { path: { id: props.host.id, client_id: draft.id } }, body: draft })
    : await api.POST('/api/remote-hosts/{id}/clients', { params: { path: { id: props.host.id } }, body: draft })
  busy.value = false
  if (res.error || !res.data) {
    message.error(problemMessage(res.error, '保存独立客户端失败'))
    return
  }
  clientModal.value = null
  emit('updated', res.data)
  message.success(editing ? '已更新并热同步独立客户端' : '已添加并热同步独立客户端')
}

async function toggleEnabled(client: RemoteHostClient) {
  if (!props.host?.id || !client.id) return
  busy.value = true
  const res = await api.PUT('/api/remote-hosts/{id}/clients/{client_id}', {
    params: { path: { id: props.host.id, client_id: client.id } },
    body: { ...client, enabled: !client.enabled },
  })
  busy.value = false
  if (res.error || !res.data) {
    message.error(problemMessage(res.error, '切换客户端状态失败'))
    return
  }
  emit('updated', res.data)
  message.success(client.enabled ? '已禁用独立客户端' : '已启用独立客户端')
}

async function removeClient(client: RemoteHostClient) {
  if (!props.host?.id || !client.id) return
  busy.value = true
  const res = await api.DELETE('/api/remote-hosts/{id}/clients/{client_id}', {
    params: { path: { id: props.host.id, client_id: client.id } },
  })
  busy.value = false
  if (res.error || !res.data) {
    message.error(problemMessage(res.error, '删除独立客户端失败'))
    return
  }
  emit('updated', res.data)
  message.success('已删除独立客户端')
}

async function showConfig(client: RemoteHostClient) {
  if (!props.host?.id || !client.id) return
  loadingConfigId.value = client.id
  const res = await api.GET('/api/remote-hosts/{id}/clients/{client_id}/config', {
    params: { path: { id: props.host.id, client_id: client.id } },
  })
  loadingConfigId.value = null
  if (res.error || !res.data) {
    message.error(problemMessage(res.error, '导出客户端配置失败'))
    return
  }
  configModal.value = res.data
}

function downloadText(filename: string, content: string) {
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

const rows = computed(() => props.host?.clients ?? [])

const columns: DataTableColumns<RemoteHostClient> = [
  { title: '标识 (email)', key: 'email', minWidth: 160 },
  {
    title: 'UUID',
    key: 'uuid',
    minWidth: 150,
    render: (row) => h(NText, { code: true }, () => row.uuid.length > 14 ? `${row.uuid.slice(0, 8)}...${row.uuid.slice(-4)}` : row.uuid),
  },
  {
    title: '状态',
    key: 'enabled',
    width: 80,
    render: (row) => h(NTag, { size: 'small', type: row.enabled ? 'success' : 'default', bordered: false }, () => (row.enabled ? '启用' : '禁用')),
  },
  { title: '备注', key: 'note', minWidth: 120, render: (row) => row.note || '—' },
  {
    title: '操作',
    key: 'actions',
    width: 280,
    render: (row) => h(NSpace, { size: 4, wrap: false }, () => [
      h(NButton, { size: 'small', loading: loadingConfigId.value === row.id, onClick: () => showConfig(row) }, () => '下载独立配置'),
      h(NButton, { size: 'small', onClick: () => toggleEnabled(row) }, () => (row.enabled ? '禁用' : '启用')),
      h(NButton, { size: 'small', onClick: () => openEdit(row) }, () => '编辑'),
      h(NPopconfirm, { onPositiveClick: () => removeClient(row) }, {
        trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true }, () => '删除'),
        default: () => `删除独立客户端 ${row.email}？`,
      }),
    ]),
  },
]
</script>

<template>
  <NDrawer :show="!!host" :width="760" @update:show="(v) => !v && emit('close')">
    <NDrawerContent v-if="host" :title="`独立客户端（未纳管）：${host.name}`" closable>
      <NSpace vertical :size="16">
        <NAlert type="info" :bordered="false">
          独立客户端直接下发到远端 Xray 并单独统计流量，不进入面板用户订阅或限额体系；适用于既有存量设备或客服等独立账号。
          若主机已应用配置且节点参数未变，增删改会直接通过 Xray HandlerService 热同步，无需重启节点服务。
        </NAlert>

        <NSpace justify="space-between" align="center">
          <NText depth="3">{{ host.protocol.toUpperCase() }} · {{ host.server }}:{{ host.port }} · 共 {{ rows.length }} 个独立客户端</NText>
          <NButton type="primary" size="small" :loading="busy" @click="openAdd">新增独立客户端</NButton>
        </NSpace>

        <NDataTable :columns="columns" :data="rows" :loading="busy" size="small" :scroll-x="720">
          <template #empty>
            <NEmpty description="暂无独立客户端，可点击上方按钮新增或从存量实例接管" />
          </template>
        </NDataTable>
      </NSpace>
    </NDrawerContent>
  </NDrawer>

  <NModal :show="!!clientModal" preset="card" :title="clientModal?.editing ? '编辑独立客户端' : '新增独立客户端'" style="max-width: 480px" @update:show="(v) => !v && (clientModal = null)">
    <NForm v-if="clientModal" label-placement="left" label-width="90">
      <NFormItem label="标识 (email)" required>
        <NInput v-model:value="clientModal.draft.email" placeholder="例如 kefu 或 alice@remote" />
      </NFormItem>
      <NFormItem label="UUID" required>
        <NSpace style="width: 100%">
          <NInput v-model:value="clientModal.draft.uuid" style="min-width: 260px" />
          <NButton @click="clientModal.draft.uuid = randomUUID()">随机</NButton>
        </NSpace>
      </NFormItem>
      <NFormItem label="启用">
        <NSwitch v-model:value="clientModal.draft.enabled" />
      </NFormItem>
      <NFormItem label="备注">
        <NInput v-model:value="clientModal.draft.note" placeholder="用途或设备说明" />
      </NFormItem>
    </NForm>
    <template #footer>
      <NSpace justify="end">
        <NButton @click="clientModal = null">取消</NButton>
        <NButton type="primary" :loading="busy" :disabled="!clientModal?.draft.email || !clientModal?.draft.uuid" @click="saveClient">保存并同步</NButton>
      </NSpace>
    </template>
  </NModal>

  <NModal :show="!!configModal" preset="card" :title="`独立配置：${configModal?.email ?? ''}`" style="width: 680px; max-width: calc(100vw - 32px)" @update:show="(v) => !v && (configModal = null)">
    <NTabs v-if="configModal" type="line" animated>
      <NTabPane name="uri" tab="分享链接">
        <CopyableCode label="Share URI" :value="configModal.share_uri" />
      </NTabPane>
      <NTabPane name="clash" tab="Clash YAML">
        <NSpace vertical :size="10">
          <NSpace justify="end">
            <NButton size="small" @click="downloadText(`${host?.name ?? 'remote'}-${configModal.email}.yaml`, configModal.clash_yaml)">下载 YAML</NButton>
          </NSpace>
          <CopyableCode label="Mihomo / Clash Proxy" :value="configModal.clash_yaml" />
        </NSpace>
      </NTabPane>
      <NTabPane name="shadowrocket" tab="Shadowrocket">
        <NSpace vertical :size="10">
          <NSpace justify="end">
            <NButton size="small" @click="downloadText(`${host?.name ?? 'remote'}-${configModal.email}-shadowrocket.json`, configModal.shadowrocket)">下载 JSON</NButton>
          </NSpace>
          <CopyableCode label="Shadowrocket JSON" :value="configModal.shadowrocket" />
        </NSpace>
      </NTabPane>
    </NTabs>
  </NModal>
</template>
