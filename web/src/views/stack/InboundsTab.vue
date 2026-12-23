<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import {
  NAlert, NButton, NCollapse, NCollapseItem, NDataTable, NDrawer, NDrawerContent, NDynamicInput, NForm, NFormItem, NInput,
  NPopconfirm, NRadioButton, NRadioGroup, NSelect, NSpace, NSwitch, NTag, NText, type DataTableColumns,
} from 'naive-ui'
import { api, fieldState, hasErrorsUnder, type FormErrors, type Schemas } from '../../api/client'
import PortInput from '../../components/PortInput.vue'
import SecretInput from '../../components/SecretInput.vue'
import TemplateInput from '../../components/TemplateInput.vue'
import EntityLink from '../../components/EntityLink.vue'
import UserMultiPicker from '../../components/UserMultiPicker.vue'
import { randomString, shadowsocksKey } from '../../util/generate'
import { listenOptions, protocolLabels, regions, ssMethods } from '../../util/options'
import { stackPorts } from './ports'

type Inbound = Schemas['Inbound']
type UserRef = Schemas['UserRef']

const props = defineProps<{
  stack: Schemas['Stack']
  users: Schemas['User'][]
  errors: FormErrors
  reveal: () => Promise<void>
}>()

const editing = ref<{ index: number; draft: Inbound } | null>(null)
const subChosen = ref(true)

const columns = computed<DataTableColumns<Inbound & { _index: number }>>(() => [
  {
    title: '名称',
    key: 'name',
    render: (row) =>
      h(NSpace, { size: 4, align: 'center' }, () => [
        row.name,
        hasErrorsUnder(props.errors, `xray.inbounds[${row._index}]`) ? h(NTag, { size: 'small', type: 'error' }, () => '有错误') : null,
      ]),
  },
  { title: '协议', key: 'protocol', render: (row) => protocolLabels[row.protocol] ?? row.protocol },
  { title: '监听', key: 'listen', render: (row) => `${row.listen}:${row.port}` },
  { title: '订阅', key: 'sub', width: 60, render: (row) => (row.sub ? '是' : '否') },
  { title: '用户', key: 'users', render: (row) => row.users.length ? h(NSpace, { size: [8, 4] }, () => row.users.map((u) => h(EntityLink, { kind: 'user', name: u.user, label: u.profile ? `${u.user}/${u.profile}` : u.user }))) : '—' },
  {
    title: '操作',
    key: 'actions',
    width: 140,
    render: (row) =>
      h(NSpace, { size: 4 }, () => [
        h(NButton, { size: 'small', onClick: () => open(row._index) }, () => '编辑'),
        h(NPopconfirm, { onPositiveClick: () => props.stack.xray.inbounds.splice(row._index, 1) }, {
          trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true }, () => '删除'),
          default: () => '删除这个入站？',
        }),
      ]),
  },
])

const rows = computed(() => props.stack.xray.inbounds.map((inbound, index) => ({ ...inbound, _index: index })))

function blank(): Inbound {
  return {
    name: '', protocol: 'vmess', listen: '0.0.0.0', port: 0, sub: false, udp: true, network: 'raw', ws_path: '',
    ws_headers: {}, grpc_service_name: '', flow: '', security: '', reality_dest: '', reality_server_names: [],
    reality_private_key: '', reality_public_key: '', reality_short_ids: [], reality_fingerprint: 'chrome',
    method: '', password: '', auth_type: '', auth_username: '', auth_password: '',
    users: props.users.map((u) => ({ user: u.name, profile: '', remark: '', display_template: '', tag: '' })),
    server: '', remark: '', display_template: '', region: '', tag: '',
  }
}

function open(index: number) {
  const source = index < props.stack.xray.inbounds.length ? props.stack.xray.inbounds[index] : blank()
  editing.value = { index, draft: JSON.parse(JSON.stringify(source)) }
  userFilter.value = ''
  overridesOpen.value = userRefsHaveErrors.value ? ['overrides'] : []
  // 新建入站必须显式选择是否进入订阅。
  subChosen.value = index < props.stack.xray.inbounds.length
}

function confirm() {
  if (!editing.value) return
  const { index, draft } = editing.value
  if (index < props.stack.xray.inbounds.length) {
    props.stack.xray.inbounds[index] = draft
  } else {
    props.stack.xray.inbounds.push(draft)
  }
  editing.value = null
}

function onProtocol(protocol: Inbound['protocol']) {
  const draft = editing.value!.draft
  draft.protocol = protocol
  if (protocol === 'http') draft.udp = false
  if (protocol === 'vmess' && !draft.network) draft.network = 'raw'
  if (protocol === 'shadowsocks') {
    draft.method ||= 'aes-256-gcm'
    draft.password ||= shadowsocksKey(draft.method)
  }
  if ((protocol === 'socks5' || protocol === 'http') && !draft.auth_type) {
    draft.auth_type = 'password'
    draft.auth_username ||= props.stack.name
    draft.auth_password ||= randomString(24)
  }
}

const prefix = computed(() => `xray.inbounds[${editing.value?.index ?? 0}]`)
const f = (path: string, hint?: string) => fieldState(props.errors, `${prefix.value}.${path}`, hint)
const otherPorts = computed(() => stackPorts(props.stack))

const selectedUsers = computed({
  get: () => editing.value?.draft.users.map((u) => u.user) ?? [],
  set: (names: string[]) => {
    const draft = editing.value!.draft
    const keep = new Set(names)
    const preserved = draft.users.filter((u) => keep.has(u.user))
    const existing = new Set(preserved.map((u) => u.user))
    const added = names
      .filter((name, i) => !existing.has(name) && names.indexOf(name) === i)
      .map((name) => ({ user: name, profile: '', remark: '', display_template: '', tag: '' }))
    draft.users = [...preserved, ...added]
  },
})
const missingUsers = computed(() => props.users.filter((user) => !selectedUsers.value.includes(user.name)))
const selectedUserCount = computed(() => new Set(selectedUsers.value).size)
const selectedUserProfiles = computed<Record<string, string>>(() => {
  const profiles: Record<string, string> = {}
  for (const ref of editing.value?.draft.users ?? []) {
    if (!(ref.user in profiles)) profiles[ref.user] = ref.profile ?? ''
  }
  return profiles
})
function setUserProfile(user: string, profile: string) {
  const ref = editing.value?.draft.users.find((u) => u.user === user)
  if (ref) ref.profile = profile
}
function addAllUsers() {
  // 仅追加缺少的用户，保留已有凭据档案及覆盖设置。
  editing.value!.draft.users.push(...missingUsers.value.map((user) => ({ user: user.name, profile: '', remark: '', display_template: '', tag: '' })))
}
function removeAllUsers() {
  editing.value!.draft.users = []
}
// 单用户设置默认收起，有错误时展开；用户多时可筛选，列表限高滚动。
const overridesOpen = ref<string[]>([])
const userFilter = ref('')
const userRefsHaveErrors = computed(() => hasErrorsUnder(props.errors, `${prefix.value}.users`))
const isCustomized = (ref: UserRef) => !!(ref.profile || ref.remark || ref.display_template || ref.tag)
const customizedCount = computed(() => editing.value?.draft.users.filter(isCustomized).length ?? 0)
const userRefError = (index: number) => props.errors.fields[`${prefix.value}.users[${index}].user`] || props.errors.fields[`${prefix.value}.users[${index}].profile`]
const visibleUserRefs = computed(() => {
  const keyword = userFilter.value.trim().toLowerCase()
  return (editing.value?.draft.users ?? [])
    .map((ref, index) => ({ ref, index }))
    .filter(({ ref }) => {
      if (!keyword) return true
      const remark = props.users.find((u) => u.name === ref.user)?.remark ?? ''
      return ref.user.toLowerCase().includes(keyword) || remark.toLowerCase().includes(keyword)
    })
})
function profileOptions(ref: UserRef) {
  const user = props.users.find((u) => u.name === ref.user)
  return [{ label: 'default', value: '' }, ...(user?.profiles ?? []).map((p) => ({ label: p.name, value: p.name }))]
}

const headers = computed({
  get: () => Object.entries(editing.value?.draft.ws_headers ?? {}).map(([key, value]) => ({ key, value })),
  set: (pairs: { key: string; value: string }[]) => {
    editing.value!.draft.ws_headers = Object.fromEntries(pairs.filter((p) => p.key).map((p) => [p.key, p.value]))
  },
})

const isUserProtocol = computed(() => ['vmess', 'vless', 'shadowsocks'].includes(editing.value?.draft.protocol ?? ''))
const isAuthProtocol = computed(() => ['socks5', 'http'].includes(editing.value?.draft.protocol ?? ''))
const showUsers = computed(() => isUserProtocol.value || (isAuthProtocol.value && editing.value?.draft.sub))

async function revealDraft() {
  await props.reveal()
  const current = editing.value
  if (!current) return
  const source = current.draft.id
    ? props.stack.xray.inbounds.find((item) => item.id === current.draft.id)
    : props.stack.xray.inbounds[current.index]
  if (!source) return
  current.draft.password = source.password
  current.draft.auth_password = source.auth_password
  current.draft.reality_private_key = source.reality_private_key
}

const generatingReality = ref(false)
watch(
  () => editing.value?.draft.protocol,
  (protocol) => {
    const draft = editing.value?.draft
    if (!draft || protocol !== 'vless') return
    if (!draft.security) draft.security = 'reality'
    if (!draft.flow) draft.flow = 'xtls-rprx-vision'
    if (!draft.reality_fingerprint) draft.reality_fingerprint = 'chrome'
    if (!draft.reality_dest) draft.reality_dest = 'www.microsoft.com:443'
    if (!draft.reality_server_names?.length) draft.reality_server_names = ['www.microsoft.com']
  },
)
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
async function generateRealityKeys() {
  if (!editing.value || generatingReality.value) return
  generatingReality.value = true
  try {
    const { data } = await api.POST('/api/crypto/reality-keypair')
    if (data && editing.value) {
      editing.value.draft.security = 'reality'
      editing.value.draft.reality_private_key = data.private_key
      editing.value.draft.reality_public_key = data.public_key
      if (!editing.value.draft.reality_short_ids?.length) {
        editing.value.draft.reality_short_ids = [data.short_id]
      }
    }
  } finally {
    generatingReality.value = false
  }
}
</script>

<template>
  <NAlert type="info" :bordered="false" title="地区与订阅用户" style="margin-bottom: 12px">
    点击入站的「编辑」可设置用户列表；将「进入订阅」设为「是」后，还可设置地区（region）。
    region 用于 Surge / Premium Clash 的地区分组（如 US 美国、DE 德国），用户列表决定哪些用户能在订阅中看到该节点。修改后请保存并应用 Stack。
  </NAlert>
  <NSpace justify="end" style="margin: 20px 0 16px">
    <NButton type="primary" @click="open(stack.xray.inbounds.length)">添加入站</NButton>
  </NSpace>
  <NDataTable :columns="columns" :data="rows" :scroll-x="940" size="small" />

  <NDrawer :show="!!editing" :width="620" @update:show="(v) => !v && (editing = null)">
    <NDrawerContent v-if="editing" :title="editing.draft.name ? `入站 ${editing.draft.name}` : '新入站'" closable>
      <NForm label-placement="left" label-width="120">
        <NFormItem label="name" required v-bind="f('name', '在本 stack 内唯一；改名会同步其他 stack 中的引用')">
          <NInput v-model:value="editing.draft.name" />
        </NFormItem>
        <NFormItem label="protocol" v-bind="f('protocol')">
          <NRadioGroup :value="editing.draft.protocol" @update:value="onProtocol">
            <NRadioButton v-for="(label, value) in protocolLabels" :key="value" :value="value">{{ label }}</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NFormItem label="listen" v-bind="f('listen')">
          <NSelect v-model:value="editing.draft.listen" :options="listenOptions" filterable tag />
        </NFormItem>
        <NFormItem label="port" required v-bind="f('port')">
          <PortInput v-model:value="editing.draft.port" pool="xray_inbound" :stack-id="stack.id" :exclude="otherPorts" />
        </NFormItem>
        <NFormItem label="进入订阅" required v-bind="f('sub', '必须显式选择')">
          <NRadioGroup :value="subChosen ? editing.draft.sub : null" @update:value="(v) => ((editing!.draft.sub = v), (subChosen = true))">
            <NRadioButton :value="true">是</NRadioButton>
            <NRadioButton :value="false">否</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NFormItem v-if="editing.draft.protocol !== 'http'" label="UDP" v-bind="f('udp')">
          <NSwitch v-model:value="editing.draft.udp" />
        </NFormItem>

        <template v-if="editing.draft.protocol === 'vmess'">
          <NFormItem label="network" v-bind="f('network')">
            <NRadioGroup v-model:value="editing.draft.network">
              <NRadioButton value="raw">raw (tcp)</NRadioButton>
              <NRadioButton value="ws">ws</NRadioButton>
              <NRadioButton value="grpc">grpc</NRadioButton>
            </NRadioGroup>
          </NFormItem>
          <template v-if="editing.draft.network === 'ws'">
            <NFormItem label="ws path" v-bind="f('ws_path', '以 / 开头')">
              <NInput v-model:value="editing.draft.ws_path" placeholder="/vmess" />
            </NFormItem>
            <NFormItem label="ws headers" v-bind="f('ws_headers')">
              <NDynamicInput v-model:value="headers" preset="pair" key-placeholder="Header" value-placeholder="值" />
            </NFormItem>
          </template>
          <NFormItem v-if="editing.draft.network === 'grpc'" label="service_name" v-bind="f('grpc_service_name')">
            <NInput v-model:value="editing.draft.grpc_service_name" />
          </NFormItem>
        </template>

        <template v-if="editing.draft.protocol === 'shadowsocks'">
          <NFormItem label="method" v-bind="f('method')">
            <NSelect v-model:value="editing.draft.method" :options="ssMethods" />
          </NFormItem>
          <NFormItem label="password" required v-bind="f('password', '2022 系列需要对应长度的 base64 密钥')">
            <SecretInput v-model:value="editing.draft.password" :generate="() => shadowsocksKey(editing!.draft.method)" :reveal="reveal" />
          </NFormItem>
        </template>

        <template v-if="isAuthProtocol">
          <NFormItem label="auth type" v-bind="f('auth_type')">
            <NRadioGroup v-model:value="editing.draft.auth_type">
              <NRadioButton value="noauth">无认证</NRadioButton>
              <NRadioButton value="password">用户名密码</NRadioButton>
            </NRadioGroup>
          </NFormItem>
          <template v-if="editing.draft.auth_type === 'password'">
            <NFormItem label="username" v-bind="f('auth_username')">
              <NInput v-model:value="editing.draft.auth_username" />
            </NFormItem>
            <NFormItem label="password" v-bind="f('auth_password')">
              <SecretInput v-model:value="editing.draft.auth_password" :generate="() => randomString(24)" :reveal="reveal" />
            </NFormItem>
          </template>
        </template>

        <template v-if="editing.draft.protocol === 'vless'">
          <NFormItem label="流控 (flow)" v-bind="f('flow', 'Reality TCP 直连推荐使用 xtls-rprx-vision')">
            <NSelect v-model:value="editing.draft.flow" clearable filterable tag :options="[{ label: 'xtls-rprx-vision', value: 'xtls-rprx-vision' }]" />
          </NFormItem>
          <NFormItem label="安全协议" v-bind="f('security')">
            <NSelect v-model:value="editing.draft.security" :options="[{ label: 'REALITY', value: 'reality' }]" />
          </NFormItem>
          <NFormItem label="Reality Dest" v-bind="f('reality_dest', '回落目标，例如 www.microsoft.com:443')">
            <NInput v-model:value="editing.draft.reality_dest" placeholder="www.microsoft.com:443" />
          </NFormItem>
          <NFormItem label="Server Names" v-bind="f('reality_server_names', '允许的 SNI 列表，逗号分隔；订阅客户端默认取第一个')">
            <NInput v-model:value="realityServerNamesText" placeholder="www.microsoft.com" />
          </NFormItem>
          <NFormItem label="Private Key" v-bind="f('reality_private_key')">
            <NSpace vertical style="width: 100%" :size="6">
              <SecretInput v-model:value="editing.draft.reality_private_key" :reveal="revealDraft" />
              <NButton size="small" :loading="generatingReality" @click="generateRealityKeys">生成 Reality 密钥对</NButton>
            </NSpace>
          </NFormItem>
          <NFormItem label="Public Key" v-bind="f('reality_public_key', '下发给客户端订阅的公钥，应与 Private Key 配对')">
            <NInput v-model:value="editing.draft.reality_public_key" placeholder="由生成按钮自动填充" />
          </NFormItem>
          <NFormItem label="Short IDs" v-bind="f('reality_short_ids', '十六进制 ShortID 列表，逗号分隔（如 0123abcd）')">
            <NInput v-model:value="realityShortIdsText" placeholder="留空仅接受空 shortId" />
          </NFormItem>
          <NFormItem label="Fingerprint" v-bind="f('reality_fingerprint', 'uTLS 指纹，默认 chrome')">
            <NSelect v-model:value="editing.draft.reality_fingerprint" clearable filterable tag :options="['chrome', 'firefox', 'safari', 'ios', 'android', 'edge', 'random'].map((v) => ({ label: v, value: v }))" />
          </NFormItem>
        </template>

        <template v-if="showUsers">
          <NFormItem :label="isAuthProtocol ? '订阅用户' : '用户'" v-bind="f('users')">
            <UserMultiPicker
              v-model:value="selectedUsers"
              :users="users"
              :selected-profiles="selectedUserProfiles"
              :on-select-all="addAllUsers"
              :on-clear-all="removeAllUsers"
              @update:profile="setUserProfile"
            />
          </NFormItem>
          <NCollapse v-if="selectedUserCount" v-model:expanded-names="overridesOpen" class="inbound-user-overrides">
            <NCollapseItem name="overrides">
              <template #header>
                <NSpace align="center" :size="6">
                  <span>单用户设置</span>
                  <NText depth="3">{{ customizedCount ? `${customizedCount} 个已自定义` : '均为默认' }}</NText>
                  <NTag v-if="userRefsHaveErrors" size="small" type="error">有错误</NTag>
                </NSpace>
              </template>
              <NInput v-if="editing.draft.users.length > 8" v-model:value="userFilter" size="small" clearable placeholder="筛选用户" style="margin-bottom: 4px" />
              <div class="user-override-list">
                <NCollapse accordion :theme-overrides="{ itemMargin: '0', titlePadding: '6px 0' }">
                  <NCollapseItem v-for="{ ref, index } in visibleUserRefs" :key="ref.user" :name="ref.user">
                    <template #header>
                      <NSpace align="center" :size="4">
                        <EntityLink kind="user" :name="ref.user" target="_blank" rel="noopener" />
                        <NTag v-if="ref.profile" size="small">{{ ref.profile }}</NTag>
                        <NTag v-if="ref.remark || ref.display_template || ref.tag" size="small" type="info" :bordered="false">已自定义</NTag>
                        <NText v-if="userRefError(index)" type="error">{{ userRefError(index) }}</NText>
                      </NSpace>
                    </template>
                    <NFormItem label="档案" label-width="90">
                      <NSelect v-model:value="ref.profile" :options="profileOptions(ref)" />
                    </NFormItem>
                    <NFormItem label="remark" label-width="90">
                      <NInput v-model:value="ref.remark" placeholder="覆盖此用户在当前入站的节点名" />
                    </NFormItem>
                    <NFormItem label="展示名模板" label-width="90" v-bind="f(`users[${index}].display_template`)">
                      <TemplateInput v-model:value="ref.display_template" />
                    </NFormItem>
                    <NFormItem label="tag" label-width="90">
                      <NInput v-model:value="ref.tag" />
                    </NFormItem>
                  </NCollapseItem>
                </NCollapse>
                <NText v-if="!visibleUserRefs.length" depth="3">没有匹配的用户</NText>
              </div>
            </NCollapseItem>
          </NCollapse>
        </template>

        <template v-if="editing.draft.sub">
          <NFormItem label="server" v-bind="f('server', '留空使用系统设置中的对外地址')">
            <NInput v-model:value="editing.draft.server" placeholder="external_host" />
          </NFormItem>
          <NFormItem label="remark" v-bind="f('remark')">
            <NInput v-model:value="editing.draft.remark" />
          </NFormItem>
          <NFormItem label="展示名模板" v-bind="f('display_template', '入站默认模板；仅当用户单独配置和所选用户档案模板均为空时生效，留空则使用全局模板')">
            <TemplateInput v-model:value="editing.draft.display_template" />
          </NFormItem>
          <NFormItem label="region" v-bind="f('region')">
            <NSelect v-model:value="editing.draft.region" :options="regions" filterable clearable />
          </NFormItem>
        </template>
        <NCollapse>
          <NCollapseItem title="高级" name="advanced">
            <NFormItem label="tag" v-bind="f('tag')">
              <NInput v-model:value="editing.draft.tag" :placeholder="`${editing.draft.protocol}:${editing.draft.port}:${editing.draft.name}`" />
            </NFormItem>
          </NCollapseItem>
        </NCollapse>
      </NForm>
      <template #footer>
        <NSpace align="center">
          <NText depth="3" class="drawer-hint">暂存后回到页面点「保存」才会写入</NText>
          <NButton @click="editing = null">取消</NButton>
          <NButton type="primary" :disabled="!subChosen || !editing.draft.name" @click="confirm">暂存修改</NButton>
        </NSpace>
      </template>
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.drawer-hint { font-size: 12px; }
.inbound-user-overrides { width: auto; margin: -8px 0 12px 120px; }
.user-override-list { max-height: 360px; overflow-y: auto; padding-right: 4px; }
@media (max-width: 767px) {
  .inbound-user-overrides { margin-left: 0; }
}
</style>
