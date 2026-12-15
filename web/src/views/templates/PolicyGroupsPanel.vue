<script setup lang="ts">
import { computed, h, ref } from 'vue'
import {
  NButton, NDataTable, NDrawer, NDrawerContent, NForm, NFormItem, NInput, NInputNumber,
  NPopconfirm, NRadioButton, NRadioGroup, NSelect, NSpace, NSwitch, NTag, NText, type DataTableColumns,
} from 'naive-ui'
import OrderedPicker from '../../components/OrderedPicker.vue'
import { rowNoteTip, sortActionButtons } from '../../util/table'
import {
  insertAfterInOrder, makeCopyName, moveArrayItemTo, resolveExtraProxies, resolveProxyGroups, toggleProxyGroup,
  TOKEN_ALL_PROXIES, TOKEN_REGION_GROUPS,
  type BuiltinManifest, type FormatPolicy, type ProxyGroupRow, type ProxyGroupSpec,
} from './policyHelpers'

const props = defineProps<{ manifest: BuiltinManifest; policy: FormatPolicy }>()

const search = ref('')
const editing = ref<{
  mode: 'builtin' | 'custom'
  wasBuiltinUnmodified: boolean
  initialSpecJSON: string
  name: string
  draft: ProxyGroupSpec
} | null>(null)
const editingRegion = ref(false)
const regionDraft = ref({ url: '', interval: 120, tolerance: 200, timeout: 15, comment: '' })

const rows = computed(() => resolveProxyGroups(props.manifest, props.policy))
const filteredRows = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return rows.value
  return rows.value.filter((row) =>
    row.key.toLowerCase().includes(q) ||
    row.spec.type.toLowerCase().includes(q) ||
    row.spec.proxies.some((p) => p.toLowerCase().includes(q)) ||
    (row.spec.comment ?? '').toLowerCase().includes(q),
  )
})

const memberOptions = computed(() => {
  const extras = resolveExtraProxies(props.manifest, props.policy).filter((item) => item.enabled).map((item) => item.spec.name)
  const groups = rows.value.filter((row) => !row.isRegionSlot && row.enabled && row.key !== editing.value?.draft.name).map((row) => row.key)
  return Array.from(new Set([TOKEN_REGION_GROUPS, TOKEN_ALL_PROXIES, 'DIRECT', 'REJECT', 'PASS', ...extras, ...groups]))
})

const columns = computed<DataTableColumns<ProxyGroupRow>>(() => [
  {
    title: '启用',
    key: 'enabled',
    width: 64,
    render: (row) =>
      row.origin === 'custom'
        ? h(NTag, { size: 'small', bordered: false, type: 'info' }, () => '自定义')
        : h(NSwitch, {
            size: 'small',
            value: row.enabled,
            onUpdateValue: (val: boolean) => toggleProxyGroup(props.manifest, props.policy, row.key, val),
          }),
  },
  {
    title: '名称',
    key: 'key',
    width: 160,
    render: (row) =>
      h(NSpace, { size: 6, align: 'center', wrap: false }, () => [
        h(NText, { strong: row.enabled, depth: row.enabled ? undefined : 3 }, () =>
          row.isRegionSlot ? '地区自动分组（@region_groups）' : row.key,
        ),
        row.origin === 'modified' ? h(NTag, { size: 'tiny', bordered: false, type: 'warning' }, () => '已改') : null,
        rowNoteTip(row.spec.comment),
      ]),
  },
  {
    title: '类型',
    key: 'type',
    width: 96,
    render: (row) => (row.isRegionSlot ? 'url-test' : row.spec.type),
  },
  {
    title: '候选成员',
    key: 'proxies',
    ellipsis: { tooltip: true },
    render: (row) => (row.isRegionSlot ? '按节点地区自动生成（🇭🇰 香港 / 🇯🇵 日本…）' : row.spec.proxies.join(' → ')),
  },
  {
    title: '操作',
    key: 'actions',
    width: 268,
    render: (row) => {
      const idx = rows.value.findIndex((item) => item.key === row.key)
      return h(NSpace, { size: 4, align: 'center', wrap: false }, () => [
        ...sortActionButtons(idx, rows.value.length, (target) => moveGroupTo(idx, target)),
        h(NButton, { size: 'tiny', onClick: () => openEdit(row) }, () => '编辑'),
        !row.isRegionSlot
          ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => duplicateGroup(row) }, () => '复制')
          : null,
        row.origin === 'modified'
          ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => resetGroup(row.key) }, () => '还原')
          : null,
        row.origin === 'custom'
          ? h(NPopconfirm, { onPositiveClick: () => deleteCustomGroup(row.key) }, {
              trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'),
              default: () => `删除自定义代理组 ${row.key}？`,
            })
          : null,
      ])
    },
  },
])

function moveGroupTo(fromIndex: number, toIndex: number) {
  const keys = rows.value.map((row) => row.key)
  props.policy.group_order = moveArrayItemTo(keys, fromIndex, toIndex)
}

function duplicateGroup(row: ProxyGroupRow) {
  if (row.isRegionSlot) return
  const existing = [
    ...props.manifest.proxy_groups.map((item) => item.name),
    ...(props.policy.custom_groups ?? []).map((item) => item.name),
    ...resolveExtraProxies(props.manifest, props.policy).map((item) => item.spec.name),
  ]
  const name = makeCopyName(row.key, existing)
  const copy: ProxyGroupSpec = {
    ...JSON.parse(JSON.stringify(row.spec)),
    name,
  }
  props.policy.custom_groups = [...(props.policy.custom_groups ?? []), copy]
  const keys = rows.value.map((item) => item.key)
  props.policy.group_order = insertAfterInOrder(keys, row.key, name)
}

function openCreate() {
  editing.value = {
    mode: 'custom',
    wasBuiltinUnmodified: false,
    initialSpecJSON: '',
    name: '',
    draft: {
      name: '',
      type: 'select',
      proxies: ['DIRECT'],
      url: props.policy.test_url || props.manifest.default_test_url,
      interval: 120,
      tolerance: 200,
      timeout: props.manifest.format === 'surge' ? 15 : 0,
      strategy: '',
      icon: '',
      comment: '',
    },
  }
}

function openEdit(row: ProxyGroupRow) {
  if (row.isRegionSlot) {
    const rg = props.policy.region_groups ?? {}
    const def = props.manifest.default_region_groups
    regionDraft.value = {
      url: rg.url || def.url || props.policy.test_url || props.manifest.default_test_url,
      interval: rg.interval || def.interval || 120,
      tolerance: rg.tolerance || def.tolerance || 200,
      timeout: rg.timeout || def.timeout || 15,
      comment: rg.comment || def.comment || '',
    }
    editingRegion.value = true
    return
  }
  const draft: ProxyGroupSpec = JSON.parse(JSON.stringify(row.spec))
  draft.comment ??= ''
  editing.value = {
    mode: row.origin === 'custom' ? 'custom' : 'builtin',
    wasBuiltinUnmodified: row.origin === 'builtin',
    initialSpecJSON: JSON.stringify(draft),
    name: row.key,
    draft,
  }
}

function onTypeChange(type: string) {
  if (!editing.value) return
  const draft = editing.value.draft
  draft.type = type
  if (type !== 'select') {
    draft.url ||= props.policy.test_url || props.manifest.default_test_url
    draft.interval ||= 120
  }
  draft.strategy = type === 'load-balance' ? draft.strategy || 'round-robin' : ''
}

function saveGroup() {
  if (!editing.value) return
  const { mode, wasBuiltinUnmodified, initialSpecJSON, name, draft } = editing.value
  draft.name = draft.name.trim()
  draft.comment = (draft.comment ?? '').trim()
  if (!draft.name) return
  if (mode === 'builtin') {
    if (!wasBuiltinUnmodified || JSON.stringify(draft) !== initialSpecJSON) {
      const overrides = (props.policy.group_overrides ?? []).filter((item) => item.name !== name)
      overrides.push(draft)
      props.policy.group_overrides = overrides
    }
  } else {
    const list = [...(props.policy.custom_groups ?? [])]
    const idx = list.findIndex((item) => item.name === name)
    if (idx >= 0) {
      list[idx] = draft
      if (name && name !== draft.name && props.policy.group_order?.length) {
        props.policy.group_order = props.policy.group_order.map((k) => (k === name ? draft.name : k))
      }
    } else {
      list.push(draft)
    }
    props.policy.custom_groups = list
  }
  editing.value = null
}

function resetGroup(name: string) {
  props.policy.group_overrides = (props.policy.group_overrides ?? []).filter((item) => item.name !== name)
}

function deleteCustomGroup(name: string) {
  props.policy.custom_groups = (props.policy.custom_groups ?? []).filter((item) => item.name !== name)
  props.policy.group_order = (props.policy.group_order ?? []).filter((k) => k !== name)
}

function saveRegionSettings() {
  props.policy.region_groups = {
    ...(props.policy.region_groups ?? {}),
    url: regionDraft.value.url.trim(),
    interval: regionDraft.value.interval,
    tolerance: regionDraft.value.tolerance,
    timeout: regionDraft.value.timeout,
    comment: regionDraft.value.comment.trim(),
  }
  editingRegion.value = false
}
</script>

<template>
  <div class="subpanel">
    <div class="subpanel-bar">
      <NInput v-model:value="search" size="small" clearable placeholder="搜索代理组名或成员…" class="search-input" />
      <NSpace :size="8">
        <NButton v-if="policy.group_order?.length" size="small" quaternary @click="policy.group_order = []">恢复默认顺序</NButton>
        <NButton size="small" type="primary" @click="openCreate">新增代理组</NButton>
      </NSpace>
    </div>

    <NDataTable :columns="columns" :data="filteredRows" :row-key="(row: ProxyGroupRow) => row.key" size="small" :max-height="460" :scroll-x="680" />

    <NDrawer :show="!!editing" :width="520" @update:show="(v) => !v && (editing = null)">
      <NDrawerContent v-if="editing" :title="editing.mode === 'custom' ? (editing.name ? `编辑代理组 ${editing.name}` : '新增代理组') : `定制内置组 ${editing.name}`" closable>
        <NForm label-placement="left" label-width="92">
          <NFormItem label="名称" required>
            <NInput v-model:value="editing.draft.name" :disabled="editing.mode === 'builtin'" placeholder="如 Gemini" />
          </NFormItem>
          <NFormItem label="类型">
            <NRadioGroup :value="editing.draft.type" @update:value="onTypeChange">
              <NRadioButton value="select">select</NRadioButton>
              <NRadioButton value="url-test">url-test</NRadioButton>
              <NRadioButton value="load-balance">load-balance</NRadioButton>
              <NRadioButton value="fallback">fallback</NRadioButton>
            </NRadioGroup>
          </NFormItem>
          <NFormItem label="候选成员" feedback="支持 @region_groups（地区自动组）和 @all_proxies（全部节点）占位符">
            <OrderedPicker v-model:value="editing.draft.proxies" :options="memberOptions" />
          </NFormItem>
          <template v-if="editing.draft.type !== 'select'">
            <NFormItem label="测速地址">
              <NInput v-model:value="editing.draft.url" placeholder="留空使用默认测速地址" />
            </NFormItem>
            <NFormItem label="间隔（秒）">
              <NInputNumber v-model:value="editing.draft.interval" :min="10" />
            </NFormItem>
            <NFormItem v-if="editing.draft.type === 'url-test'" label="tolerance">
              <NInputNumber v-model:value="editing.draft.tolerance" :min="0" />
            </NFormItem>
            <NFormItem v-if="manifest.format === 'surge'" label="timeout">
              <NInputNumber v-model:value="editing.draft.timeout" :min="1" />
            </NFormItem>
          </template>
          <NFormItem v-if="editing.draft.type === 'load-balance'" label="strategy">
            <NSelect
              v-model:value="editing.draft.strategy"
              :options="[
                { label: 'round-robin', value: 'round-robin' },
                { label: 'consistent-hashing', value: 'consistent-hashing' },
                { label: 'sticky-sessions', value: 'sticky-sessions' },
              ]"
            />
          </NFormItem>
          <NFormItem v-if="manifest.format !== 'clash'" label="图标 URL">
            <NInput v-model:value="editing.draft.icon" clearable placeholder="https://..." />
          </NFormItem>
          <NFormItem label="注释" feedback="在列表悬停查看，并作为注释输出到订阅配置中">
            <NInput v-model:value="editing!.draft.comment" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="可选说明" />
          </NFormItem>
        </NForm>
        <template #footer>
          <NSpace justify="end">
            <NButton @click="editing = null">取消</NButton>
            <NButton type="primary" :disabled="!editing?.draft.name.trim() || !editing?.draft.proxies.length" @click="saveGroup">确定</NButton>
          </NSpace>
        </template>
      </NDrawerContent>
    </NDrawer>

    <NDrawer :show="editingRegion" :width="460" @update:show="(v) => !v && (editingRegion = false)">
      <NDrawerContent title="地区自动分组参数（@region_groups）" closable>
        <NForm label-placement="left" label-width="100">
          <NFormItem label="测速地址">
            <NInput v-model:value="regionDraft.url" />
          </NFormItem>
          <NFormItem label="间隔（秒）">
            <NInputNumber v-model:value="regionDraft.interval" :min="10" />
          </NFormItem>
          <NFormItem label="tolerance">
            <NInputNumber v-model:value="regionDraft.tolerance" :min="0" />
          </NFormItem>
          <NFormItem v-if="manifest.format === 'surge'" label="timeout">
            <NInputNumber v-model:value="regionDraft.timeout" :min="1" />
          </NFormItem>
          <NFormItem label="注释" feedback="在列表悬停查看，并作为注释输出到订阅配置中">
            <NInput v-model:value="regionDraft.comment" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="可选说明" />
          </NFormItem>
        </NForm>
        <template #footer>
          <NSpace justify="end">
            <NButton @click="editingRegion = false">取消</NButton>
            <NButton type="primary" @click="saveRegionSettings">确定</NButton>
          </NSpace>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.subpanel { display: grid; gap: 10px; }
.subpanel-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.search-input { max-width: 240px; }
</style>
