<script setup lang="ts">
import { computed, h, ref } from 'vue'
import {
  NButton, NDataTable, NDrawer, NDrawerContent, NForm, NFormItem, NInput, NInputNumber,
  NPopconfirm, NSelect, NSpace, NSwitch, NTag, NText, type DataTableColumns,
} from 'naive-ui'
import { rowNoteTip } from '../../util/table'
import {
  DEFAULT_RULESET_BASE_URL, makeCopyName, resolveRuleProviders,
  type BuiltinManifest, type FormatPolicy, type RuleProviderRow, type RuleProviderSpec,
} from './policyHelpers'

const props = defineProps<{ manifest: BuiltinManifest; policy: FormatPolicy }>()

const search = ref('')
const editing = ref<{
  mode: 'builtin' | 'custom'
  wasBuiltinUnmodified: boolean
  initialSpecJSON: string
  name: string
  draft: RuleProviderSpec
} | null>(null)

const rows = computed(() => resolveRuleProviders(props.manifest, props.policy))
const filteredRows = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return rows.value
  return rows.value.filter((row) =>
    row.name.toLowerCase().includes(q) ||
    (row.spec.url ?? '').toLowerCase().includes(q) ||
    (row.spec.comment ?? '').toLowerCase().includes(q),
  )
})

const columns = computed<DataTableColumns<RuleProviderRow>>(() => [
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
            onUpdateValue: (val: boolean) => toggleProvider(row.name, val),
          }),
  },
  {
    title: '名称',
    key: 'name',
    width: 150,
    render: (row) =>
      h(NSpace, { size: 6, align: 'center', wrap: false }, () => [
        h(NText, { strong: row.enabled, depth: row.enabled ? undefined : 3 }, () => row.name),
        row.origin === 'modified' ? h(NTag, { size: 'tiny', bordered: false, type: 'warning' }, () => '已改') : null,
        rowNoteTip(row.spec.comment),
      ]),
  },
  {
    title: '行为',
    key: 'behavior',
    width: 96,
    render: (row) => row.spec.behavior || 'classical',
  },
  {
    title: 'URL',
    key: 'url',
    ellipsis: { tooltip: true },
    render: (row) => row.spec.url || '-',
  },
  {
    title: '操作',
    key: 'actions',
    width: 185,
    render: (row) =>
      h(NSpace, { size: 4, wrap: false }, () => [
        h(NButton, { size: 'tiny', onClick: () => openEdit(row) }, () => '编辑'),
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => duplicateProvider(row) }, () => '复制'),
        row.origin === 'modified'
          ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => resetProvider(row.name) }, () => '还原')
          : null,
        row.origin === 'custom'
          ? h(NPopconfirm, { onPositiveClick: () => deleteCustomProvider(row.name) }, {
              trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'),
              default: () => `删除自定义规则集 ${row.name}？`,
            })
          : null,
      ]),
  },
])

function duplicateProvider(row: RuleProviderRow) {
  const existing = [
    ...props.manifest.rule_providers.map((item) => item.name),
    ...(props.policy.custom_rule_providers ?? []).map((item) => item.name),
  ]
  const name = makeCopyName(row.name, existing)
  const copy: RuleProviderSpec = {
    ...JSON.parse(JSON.stringify(row.spec)),
    name,
  }
  const list = [...(props.policy.custom_rule_providers ?? [])]
  const idx = row.origin === 'custom' ? list.findIndex((item) => item.name === row.name) : -1
  if (idx >= 0) list.splice(idx + 1, 0, copy)
  else list.push(copy)
  props.policy.custom_rule_providers = list
}

function toggleProvider(name: string, enabled: boolean) {
  const list = (props.policy.disabled_rule_providers ?? []).filter((item) => item !== name)
  if (!enabled) list.push(name)
  props.policy.disabled_rule_providers = list
}

function openCreate() {
  editing.value = {
    mode: 'custom',
    wasBuiltinUnmodified: false,
    initialSpecJSON: '',
    name: '',
    draft: { name: '', behavior: 'classical', type: 'http', url: '', path: '', interval: 86400, comment: '' },
  }
}

function openEdit(row: RuleProviderRow) {
  const draft: RuleProviderSpec = JSON.parse(JSON.stringify(row.spec))
  draft.comment ??= ''
  editing.value = {
    mode: row.origin === 'custom' ? 'custom' : 'builtin',
    wasBuiltinUnmodified: row.origin === 'builtin',
    initialSpecJSON: JSON.stringify(draft),
    name: row.name,
    draft,
  }
}

function saveProvider() {
  if (!editing.value) return
  const { mode, wasBuiltinUnmodified, initialSpecJSON, name, draft } = editing.value
  draft.name = draft.name.trim()
  draft.comment = (draft.comment ?? '').trim()
  if (!draft.name) return
  if (mode === 'builtin') {
    if (!wasBuiltinUnmodified || JSON.stringify(draft) !== initialSpecJSON) {
      const overrides = (props.policy.rule_provider_overrides ?? []).filter((item) => item.name !== name)
      overrides.push(draft)
      props.policy.rule_provider_overrides = overrides
    }
  } else {
    const list = [...(props.policy.custom_rule_providers ?? [])]
    const idx = list.findIndex((item) => item.name === name)
    if (idx >= 0) list[idx] = draft
    else list.push(draft)
    props.policy.custom_rule_providers = list
  }
  editing.value = null
}

function resetProvider(name: string) {
  props.policy.rule_provider_overrides = (props.policy.rule_provider_overrides ?? []).filter((item) => item.name !== name)
}

function deleteCustomProvider(name: string) {
  props.policy.custom_rule_providers = (props.policy.custom_rule_providers ?? []).filter((item) => item.name !== name)
}
</script>

<template>
  <div class="subpanel">
    <div class="subpanel-bar">
      <NSpace :size="8" align="center" style="flex: 1">
        <NInput v-model:value="search" size="small" clearable placeholder="搜索规则集…" class="search-input" />
        <NInput
          v-model:value="policy.rule_set_base_url"
          size="small"
          clearable
          :placeholder="`全局规则集前缀（默认 ${DEFAULT_RULESET_BASE_URL}）`"
          class="baseurl-input"
        />
      </NSpace>
      <NButton size="small" type="primary" @click="openCreate">新增规则集</NButton>
    </div>

    <NDataTable :columns="columns" :data="filteredRows" :row-key="(row: RuleProviderRow) => row.name" size="small" :max-height="460" :scroll-x="680" />

    <NDrawer :show="!!editing" :width="500" @update:show="(v) => !v && (editing = null)">
      <NDrawerContent v-if="editing" :title="editing.mode === 'custom' ? (editing.name ? `编辑规则集 ${editing.name}` : '新增规则集') : `定制内置规则集 ${editing.name}`" closable>
        <NForm label-placement="left" label-width="92">
          <NFormItem label="名称" required>
            <NInput v-model:value="editing.draft.name" :disabled="editing.mode === 'builtin'" placeholder="如 MyRules" />
          </NFormItem>
          <NFormItem label="type">
            <NSelect v-model:value="editing.draft.type" :options="[{ label: 'http', value: 'http' }, { label: 'file', value: 'file' }]" />
          </NFormItem>
          <NFormItem label="behavior">
            <NSelect
              v-model:value="editing.draft.behavior"
              :options="[
                { label: 'classical', value: 'classical' },
                { label: 'domain', value: 'domain' },
                { label: 'ipcidr', value: 'ipcidr' },
              ]"
            />
          </NFormItem>
          <NFormItem label="URL" required>
            <NInput v-model:value="editing!.draft.url" placeholder="https://..." />
          </NFormItem>
          <NFormItem label="path">
            <NInput v-model:value="editing!.draft.path" placeholder="./rules/myrules.yaml" />
          </NFormItem>
          <NFormItem label="interval">
            <NInputNumber v-model:value="editing!.draft.interval" :min="0" />
          </NFormItem>
          <NFormItem label="注释" feedback="在列表悬停查看，并作为注释输出到订阅配置中">
            <NInput v-model:value="editing!.draft.comment" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="可选说明" />
          </NFormItem>
        </NForm>
        <template #footer>
          <NSpace justify="end">
            <NButton @click="editing = null">取消</NButton>
            <NButton type="primary" :disabled="!editing?.draft.name.trim()" @click="saveProvider">确定</NButton>
          </NSpace>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.subpanel { display: grid; gap: 10px; }
.subpanel-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.search-input { width: 170px; }
.baseurl-input { flex: 1 1 260px; max-width: 420px; }
</style>
