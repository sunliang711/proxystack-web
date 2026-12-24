<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue'
import YAML from 'yaml'
import {
  NAlert, NButton, NCard, NDataTable, NDrawer, NDrawerContent, NEmpty, NForm, NFormItem, NInput, NInputNumber,
  NPopconfirm, NSelect, NSpace, NSwitch, NTabPane, NTabs, NTag, NText, useMessage, type DataTableColumns,
} from 'naive-ui'
import { api, emptyErrors, fieldState, MASKED, problemMessage, splitProblem, type FormErrors, type Schemas } from '../../api/client'
import CodeEditor from '../../components/CodeEditor.vue'
import EntityLink from '../../components/EntityLink.vue'
import ErrorList from '../../components/ErrorList.vue'
import SecretInput from '../../components/SecretInput.vue'
import { ssMethods } from '../../util/options'

type NodeView = Schemas['StandaloneNodeView']
type RawConfig = Record<string, unknown>

const emit = defineEmits<{ count: [value: number] }>()
const message = useMessage()
const nodes = ref<NodeView[]>([])
const loading = ref(true)
const saving = ref(false)
const errors = ref<FormErrors>(emptyErrors())

const editing = ref<{ id?: number; name: string; config: RawConfig } | null>(null)
const yamlText = ref('')
const yamlError = ref('')
const editorTab = ref<'form' | 'yaml'>('form')
const revealing = ref(false)

watch(() => nodes.value.length, (value) => emit('count', value))

async function load() {
  loading.value = true
  const { data } = await api.GET('/api/standalone-nodes')
  nodes.value = data ?? []
  loading.value = false
}
onMounted(load)

async function reveal() {
  revealing.value = true
  const { data, error } = await api.GET('/api/standalone-nodes/secrets')
  revealing.value = false
  if (error || !data) {
    message.error(problemMessage(error, '读取明文凭据失败'))
    return
  }
  const plain = data.find((item) => item.id === editing.value?.id)
  if (plain && editing.value) {
    editing.value.config = JSON.parse(JSON.stringify(plain.config ?? {})) as RawConfig
    yamlText.value = YAML.stringify(editing.value.config)
    yamlError.value = ''
  }
}

const hasMaskedValues = computed(() => {
  const walk = (value: unknown): boolean => {
    if (value === MASKED) return true
    if (Array.isArray(value)) return value.some(walk)
    if (value && typeof value === 'object') return Object.values(value).some(walk)
    return false
  }
  return walk(editing.value?.config)
})

function open(row?: NodeView) {
  errors.value = emptyErrors()
  if (row) {
    const config = JSON.parse(JSON.stringify(row.config ?? {})) as RawConfig
    editing.value = { id: row.id, name: row.name, config }
  } else {
    editing.value = {
      name: '',
      config: { type: 'vmess', server: '', port: 443, uuid: '', network: 'ws', tls: true },
    }
  }
  yamlText.value = YAML.stringify(editing.value.config)
  yamlError.value = ''
  editorTab.value = protocol.value === 'other' ? 'yaml' : 'form'
}

async function save() {
  if (!editing.value) return
  saving.value = true
  const body = { name: editing.value.name, config: editing.value.config }
  const res = editing.value.id
    ? await api.PUT('/api/standalone-nodes/{id}', { params: { path: { id: editing.value.id } }, body })
    : await api.POST('/api/standalone-nodes', { body })
  saving.value = false
  if (res.error) {
    errors.value = splitProblem(res.error)
    message.error(problemMessage(res.error, '保存独立节点失败'))
    return
  }
  errors.value = emptyErrors()
  editing.value = null
  message.success('独立节点已保存')
  await load()
}

async function remove(row: NodeView) {
  if (!row.id) return
  const { error } = await api.DELETE('/api/standalone-nodes/{id}', { params: { path: { id: row.id } } })
  if (error) {
    message.error(problemMessage(error, '删除独立节点失败'))
    return
  }
  message.success(`已删除独立节点 ${row.name}`)
  await load()
}

watch(editorTab, (tab) => {
  if (tab === 'form' && editing.value) {
    yamlError.value = ''
    yamlText.value = YAML.stringify(editing.value.config)
  }
})
watch(
  () => editing.value?.config,
  (config) => {
    if (config && editorTab.value === 'form') yamlText.value = YAML.stringify(config)
  },
  { deep: true },
)
watch(yamlText, (text) => {
  if (!editing.value || editorTab.value !== 'yaml') return
  try {
    const parsed = YAML.parse(text)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      yamlError.value = '必须是映射'
      return
    }
    editing.value.config = parsed as RawConfig
    yamlError.value = ''
  } catch (error) {
    yamlError.value = (error as Error).message
  }
})

const protocols = ['vmess', 'shadowsocks', 'socks5', 'http']
const protocolOf = (config: RawConfig | undefined) => {
  const type = String(config?.type ?? '')
  return protocols.includes(type) ? type : 'other'
}
const protocol = computed({
  get: () => protocolOf(editing.value?.config),
  set: (value: string) => {
    const current = editing.value
    if (!current) return
    if (value === 'other') {
      if (protocolOf(current.config) === 'other') return
      const { server, port } = current.config
      editorTab.value = 'yaml'
      current.config = { type: '', ...(server !== undefined ? { server } : {}), ...(port !== undefined ? { port } : {}) }
      yamlText.value = YAML.stringify(current.config)
      yamlError.value = ''
      return
    }
    const wasOther = protocolOf(current.config) === 'other'
    current.config.type = value
    if (wasOther) editorTab.value = 'form'
  },
})

function field<T>(key: string) {
  return computed<T | null>({
    get: () => (editing.value?.config[key] ?? null) as T | null,
    set: (value) => {
      if (!editing.value) return
      if (value === null || value === '') delete editing.value.config[key]
      else editing.value.config[key] = value
    },
  })
}
const server = field<string>('server')
const port = field<number>('port')
const uuid = field<string>('uuid')
const network = field<string>('network')
const cipher = field<string>('cipher')
const password = field<string>('password')
const username = field<string>('username')
const tls = field<boolean>('tls')
const skipCert = field<boolean>('skip-cert-verify')
const servername = field<string>('servername')
const udp = field<boolean>('udp')

function nested(parent: string, key: string) {
  return computed<string>({
    get: () => {
      const value = editing.value?.config[parent] as Record<string, unknown> | undefined
      return String(value?.[key] ?? '')
    },
    set: (next) => {
      if (!editing.value) return
      const current = { ...((editing.value.config[parent] as Record<string, unknown>) ?? {}) }
      if (next) current[key] = next
      else delete current[key]
      if (Object.keys(current).length) editing.value.config[parent] = current
      else delete editing.value.config[parent]
    },
  })
}
const wsPath = nested('ws-opts', 'path')
const grpcService = nested('grpc-opts', 'grpc-service-name')

const typeMissing = computed(() => !String(editing.value?.config.type ?? '').trim())
const nameConflict = computed(() => {
  const current = editing.value
  if (!current?.name) return false
  return nodes.value.some((item) => item.id !== current.id && item.name === current.name)
})
const f = (path: string, hint?: string) => fieldState(errors.value, path, hint)

const columns: DataTableColumns<NodeView> = [
  { title: '名称', key: 'name', minWidth: 140, render: (row) => h(NText, { strong: true }, () => row.name) },
  {
    title: '协议与地址',
    key: 'endpoint',
    minWidth: 220,
    render: (row) => {
      const cfg = (row.config ?? {}) as RawConfig
      return h(NSpace, { size: 6, align: 'center' }, () => [
        h(NTag, { size: 'small', bordered: false }, () => String(cfg.type ?? '?')),
        h(NText, null, () => `${cfg.server ?? ''}:${cfg.port ?? ''}`),
      ])
    },
  },
  {
    title: '引用 Stack',
    key: 'referenced_by',
    minWidth: 200,
    render: (row) => {
      if (!row.referenced_by.length) return h(NText, { depth: 3 }, () => '暂未被引用')
      return h(NSpace, { size: 4, wrap: true }, () =>
        row.referenced_by.map((name) => h(EntityLink, { kind: 'stack', name, tab: 'upstreams' })),
      )
    },
  },
  {
    title: '操作',
    key: 'actions',
    width: 140,
    render: (row) =>
      h(NSpace, { size: 4 }, () => [
        h(NButton, { size: 'small', onClick: () => open(row) }, () => '编辑'),
        h(NPopconfirm, { onPositiveClick: () => remove(row) }, {
          trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true, disabled: row.referenced_by.length > 0 }, () => '删除'),
          default: () => `删除独立节点 ${row.name}？`,
        }),
      ]),
  },
]
</script>

<template>
  <NCard title="独立节点" class="table-panel">
    <template #header-extra>
      <NButton type="primary" @click="open()">添加独立节点</NButton>
    </template>
    <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
      独立节点是集中维护的代理出站节点，可被多个 Stack 的 Mihomo 上游同时引用；改名或调整配置后会自动同步到相关 Stack 的待应用变更中。
      如需直接向用户下发而不经过本机 Mihomo，请前往「额外节点」或为引用该节点的 Stack 开启「直连上游订阅」。
    </NAlert>
    <NDataTable :columns="columns" :data="nodes" :loading="loading" :scroll-x="760" size="small">
      <template #empty>
        <NEmpty v-if="!loading" description="尚未添加独立节点" />
      </template>
    </NDataTable>
  </NCard>

  <NDrawer :show="!!editing" :width="640" @update:show="(v) => !v && (editing = null)">
    <NDrawerContent v-if="editing" :title="editing.id ? `独立节点 ${editing.name}` : '新独立节点'" closable>
      <ErrorList :errors="errors.global" title="保存失败" />
      <NForm label-placement="left" label-width="130">
        <NFormItem label="name" required v-bind="f('name', '在独立节点列表中唯一；改名会同步更新所有引用它的 Stack')">
          <NInput v-model:value="editing.name" />
        </NFormItem>
        <NFormItem label="节点协议">
          <NSelect v-model:value="protocol" :options="[...protocols.map((p) => ({ label: p, value: p })), { label: '其他（只能编辑 YAML）', value: 'other' }]" />
        </NFormItem>
        <NTabs v-model:value="editorTab" type="segment" size="small" class="accent-segment" style="margin-bottom: 12px">
          <NTabPane name="form" tab="表单" :disabled="protocol === 'other'">
            <NFormItem label="server" v-bind="f('config')"><NInput v-model:value="server" /></NFormItem>
            <NFormItem label="port"><NInputNumber v-model:value="port" :min="1" :max="65535" /></NFormItem>
            <template v-if="protocol === 'vmess'">
              <NFormItem label="uuid">
                <SecretInput :value="uuid ?? ''" :reveal="editing.id ? reveal : undefined" @update:value="(v) => (uuid = v)" />
              </NFormItem>
              <NFormItem label="network">
                <NSelect v-model:value="network" :options="['tcp', 'ws', 'grpc', 'h2', 'http'].map((v) => ({ label: v, value: v }))" />
              </NFormItem>
              <NFormItem v-if="network === 'ws'" label="ws path"><NInput v-model:value="wsPath" /></NFormItem>
              <NFormItem v-if="network === 'grpc'" label="grpc service"><NInput v-model:value="grpcService" /></NFormItem>
            </template>
            <template v-if="protocol === 'shadowsocks'">
              <NFormItem label="cipher"><NSelect v-model:value="cipher" :options="ssMethods" filterable tag /></NFormItem>
              <NFormItem label="password">
                <SecretInput :value="password ?? ''" :reveal="editing.id ? reveal : undefined" @update:value="(v) => (password = v)" />
              </NFormItem>
            </template>
            <template v-if="protocol === 'socks5' || protocol === 'http'">
              <NFormItem label="username"><NInput v-model:value="username" /></NFormItem>
              <NFormItem label="password">
                <SecretInput :value="password ?? ''" :reveal="editing.id ? reveal : undefined" @update:value="(v) => (password = v)" />
              </NFormItem>
            </template>
            <template v-if="protocol !== 'shadowsocks'">
              <NFormItem label="tls"><NSwitch :value="!!tls" @update:value="(v) => (tls = v || null)" /></NFormItem>
              <NFormItem v-if="tls" label="servername"><NInput v-model:value="servername" /></NFormItem>
              <NFormItem v-if="tls" label="skip-cert-verify"><NSwitch :value="!!skipCert" @update:value="(v) => (skipCert = v || null)" /></NFormItem>
            </template>
            <NFormItem label="udp"><NSwitch :value="!!udp" @update:value="(v) => (udp = v || null)" /></NFormItem>
          </NTabPane>
          <NTabPane name="yaml" tab="YAML">
            <NSpace v-if="editing.id && hasMaskedValues" justify="space-between" align="center" style="margin-bottom: 8px">
              <NText depth="3">凭据已遮蔽，保持 •••••• 不动则保留原值。</NText>
              <NButton size="small" :loading="revealing" @click="reveal">显示明文</NButton>
            </NSpace>
            <NAlert v-if="protocol === 'other'" :type="typeMissing ? 'warning' : 'info'" :bordered="false" style="margin-bottom: 8px">
              在 type 中填写 mihomo 支持的代理类型，例如 vless、trojan、hysteria2、tuic，其余字段按 mihomo 的代理配置格式填写，不需要写 name。type 改为表单支持的协议后可以切回表单。
            </NAlert>
            <CodeEditor v-model:value="yamlText" language="yaml" min-height="260px" />
            <NAlert v-if="yamlError" type="error" :bordered="false" style="margin-top: 8px">{{ yamlError }}</NAlert>
          </NTabPane>
        </NTabs>
        <NAlert v-if="f('config').feedback" type="error" :bordered="false">{{ f('config').feedback }}</NAlert>
      </NForm>
      <template #footer>
        <NSpace align="center">
          <NText v-if="nameConflict" type="error">名称与已有独立节点重复</NText>
          <NText v-else-if="typeMissing" type="warning">先在 YAML 中填写 type</NText>
          <NButton @click="editing = null">取消</NButton>
          <NButton type="primary" :loading="saving" :disabled="!editing.name || !!yamlError || typeMissing || nameConflict" @click="save">保存</NButton>
        </NSpace>
      </template>
    </NDrawerContent>
  </NDrawer>
</template>
