<script setup lang="ts">
import { computed, h, ref } from 'vue'
import {
  NAlert, NButton, NDataTable, NDrawer, NDrawerContent, NEllipsis, NForm, NFormItem, NInput,
  NPopconfirm, NRadioButton, NRadioGroup, NSelect, NSpace, NSwitch, NTag, NText, type DataTableColumns,
} from 'naive-ui'
import { rowNoteTip, sortActionButtons } from '../../util/table'
import {
  insertAfterInOrder, makeCopyName, moveArrayItemTo, resolveExtraProxies, resolveProxyGroups, resolveRules, toggleRule,
  type BuiltinManifest, type FormatPolicy, type RuleRow,
} from './policyHelpers'

const props = defineProps<{ manifest: BuiltinManifest; policy: FormatPolicy }>()

const search = ref('')
const editing = ref<{
  mode: 'builtin' | 'custom'
  wasBuiltinUnmodified: boolean
  initialRule: string
  initialTarget: string
  initialComment: string
  isPack: boolean
  id: string
  rule: string
  target: string
  placement: string
  comment: string
  sampleRules: string[]
} | null>(null)

const rows = computed(() => resolveRules(props.manifest, props.policy))
const filteredRows = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return rows.value
  return rows.value.filter((row) =>
    row.label.toLowerCase().includes(q) ||
    row.rule.toLowerCase().includes(q) ||
    row.target.toLowerCase().includes(q) ||
    row.comment.toLowerCase().includes(q),
  )
})

const targetOptions = computed(() => {
  const groups = resolveProxyGroups(props.manifest, props.policy).filter((g) => !g.isRegionSlot && g.enabled).map((g) => g.key)
  const extras = resolveExtraProxies(props.manifest, props.policy).filter((ep) => ep.enabled).map((ep) => ep.spec.name)
  return Array.from(new Set([...groups, 'DIRECT', 'REJECT', 'PASS', ...extras])).map((name) => ({ label: name, value: name }))
})

const finalTargetValue = computed({
  get: () => props.policy.final_target || props.manifest.default_final_target,
  set: (value: string) => {
    props.policy.final_target = value === props.manifest.default_final_target ? '' : value
  },
})

const columns = computed<DataTableColumns<RuleRow>>(() => [
  {
    title: '启用',
    key: 'enabled',
    width: 64,
    render: (row) =>
      row.origin === 'custom'
        ? h(NTag, { size: 'small', bordered: false, type: 'info' }, () => (row.placement === 'append' ? '后置' : '前置'))
        : h(NSwitch, {
            size: 'small',
            value: row.enabled,
            onUpdateValue: (val: boolean) => toggleRule(props.manifest, props.policy, row.id, val),
          }),
  },
  {
    title: '规则 / 规则包',
    key: 'rule',
    render: (row) =>
      h('div', { style: 'display: flex; align-items: center; gap: 6px; min-width: 0' }, [
        h(NEllipsis, { style: 'min-width: 0; flex: 0 1 auto' }, () =>
          h(NText, { strong: row.enabled, depth: row.enabled ? undefined : 3 }, () =>
            row.isPack ? `${row.label}（${row.ruleCount} 条）` : row.rule,
          ),
        ),
        row.origin === 'modified' ? h(NTag, { size: 'tiny', bordered: false, type: 'warning', style: 'flex-shrink: 0' }, () => '已改') : null,
        rowNoteTip(row.comment),
      ]),
  },
  {
    title: '目标策略',
    key: 'target',
    width: 130,
    render: (row) => h(NTag, { size: 'small', bordered: false }, () => row.target || '-'),
  },
  {
    title: '操作',
    key: 'actions',
    width: 268,
    render: (row) => {
      const idx = rows.value.findIndex((item) => item.id === row.id)
      return h(NSpace, { size: 4, align: 'center', wrap: false }, () => [
        ...sortActionButtons(idx, rows.value.length, (target) => moveRuleTo(idx, target)),
        h(NButton, { size: 'tiny', onClick: () => openEdit(row) }, () => '编辑'),
        !row.isPack
          ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => duplicateRule(row) }, () => '复制')
          : null,
        row.origin === 'modified'
          ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => resetRule(row.id) }, () => '还原')
          : null,
        row.origin === 'custom'
          ? h(NPopconfirm, { onPositiveClick: () => deleteCustomRule(row.id) }, {
              trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'),
              default: () => '删除这条自定义规则？',
            })
          : null,
      ])
    },
  },
])

function moveRuleTo(fromIndex: number, toIndex: number) {
  const ids = rows.value.map((row) => row.id)
  props.policy.rule_order = moveArrayItemTo(ids, fromIndex, toIndex)
}

function duplicateRule(row: RuleRow) {
  if (row.isPack || !row.rule.trim()) return
  const existingIDs = [
    ...props.manifest.rules.map((item) => item.id),
    ...(props.policy.custom_rules ?? []).map((item) => item.id),
  ]
  const id = makeCopyName(row.id, existingIDs)
  props.policy.custom_rules = [
    ...(props.policy.custom_rules ?? []),
    {
      id,
      rule: row.rule,
      placement: row.placement || 'prepend',
      comment: row.comment,
    },
  ]
  const ids = rows.value.map((item) => item.id)
  props.policy.rule_order = insertAfterInOrder(ids, row.id, id)
}

function openCreate(placement: 'prepend' | 'append') {
  editing.value = {
    mode: 'custom',
    wasBuiltinUnmodified: false,
    initialRule: '',
    initialTarget: '',
    initialComment: '',
    isPack: false,
    id: '',
    rule: '',
    target: '',
    placement,
    comment: '',
    sampleRules: [],
  }
}

function openEdit(row: RuleRow) {
  editing.value = {
    mode: row.origin === 'custom' ? 'custom' : 'builtin',
    wasBuiltinUnmodified: row.origin === 'builtin',
    initialRule: row.rule,
    initialTarget: row.target,
    initialComment: row.comment,
    isPack: row.isPack,
    id: row.id,
    rule: row.rule,
    target: row.target,
    placement: row.placement || 'prepend',
    comment: row.comment,
    sampleRules: row.sampleRules,
  }
}

function saveRule() {
  if (!editing.value) return
  const draft = editing.value
  if (draft.mode === 'builtin') {
    const nextRule = draft.isPack ? '' : draft.rule.trim()
    const nextTarget = draft.target.trim()
    const nextComment = draft.comment.trim()
    const changed = !draft.wasBuiltinUnmodified ||
      (!draft.isPack && nextRule !== draft.initialRule) ||
      nextTarget !== draft.initialTarget ||
      nextComment !== draft.initialComment
    if (changed) {
      const overrides = (props.policy.rule_overrides ?? []).filter((item) => item.id !== draft.id)
      overrides.push({
        id: draft.id,
        rule: nextRule,
        target: nextTarget,
        comment: nextComment,
      })
      props.policy.rule_overrides = overrides
    }
  } else {
    const ruleText = draft.rule.trim()
    if (!ruleText) return
    const list = [...(props.policy.custom_rules ?? [])]
    const id = draft.id || `custom_${Date.now().toString(36)}`
    const idx = list.findIndex((item) => item.id === id)
    const spec = { id, rule: ruleText, placement: draft.placement, comment: draft.comment.trim() }
    if (idx >= 0) list[idx] = spec
    else list.push(spec)
    props.policy.custom_rules = list
  }
  editing.value = null
}

function resetRule(id: string) {
  props.policy.rule_overrides = (props.policy.rule_overrides ?? []).filter((item) => item.id !== id)
}

function deleteCustomRule(id: string) {
  props.policy.custom_rules = (props.policy.custom_rules ?? []).filter((item) => item.id !== id)
  props.policy.rule_order = (props.policy.rule_order ?? []).filter((item) => item !== id)
}
</script>

<template>
  <div class="subpanel">
    <div class="subpanel-bar">
      <NSpace :size="8" align="center">
        <NInput v-model:value="search" size="small" clearable placeholder="搜索规则或目标组…" class="search-input" />
        <NSpace :size="6" align="center" :wrap="false">
          <NText depth="3" class="inline-label">兜底策略 (MATCH/FINAL)：</NText>
          <NSelect v-model:value="finalTargetValue" size="small" :options="targetOptions" class="final-select" />
        </NSpace>
      </NSpace>
      <NSpace :size="8">
        <NButton v-if="policy.rule_order?.length" size="small" quaternary @click="policy.rule_order = []">恢复默认顺序</NButton>
        <NButton size="small" type="primary" @click="openCreate('prepend')">新增前置规则</NButton>
        <NButton size="small" secondary @click="openCreate('append')">新增后置规则</NButton>
      </NSpace>
    </div>

    <NDataTable :columns="columns" :data="filteredRows" :row-key="(row: RuleRow) => row.id" size="small" :max-height="460" :scroll-x="680" />

    <NDrawer :show="!!editing" :width="500" @update:show="(v) => !v && (editing = null)">
      <NDrawerContent v-if="editing" :title="editing.mode === 'custom' ? (editing.id ? '编辑自定义规则' : '新增自定义规则') : '定制内置规则'" closable>
        <NForm label-placement="left" label-width="92">
          <template v-if="editing.isPack">
            <NAlert type="info" :bordered="false" style="margin-bottom: 12px">
              这是 Clash 内置的规则包，修改目标策略会批量应用到该组全部规则。
            </NAlert>
            <NFormItem label="目标策略">
              <NSelect v-model:value="editing.target" :options="targetOptions" filterable />
            </NFormItem>
            <NFormItem v-if="editing.sampleRules.length" label="规则示例">
              <div class="sample-box">
                <div v-for="line in editing.sampleRules" :key="line"><code>{{ line }}</code></div>
              </div>
            </NFormItem>
            <NFormItem label="注释" feedback="在列表悬停查看，并作为注释输出到订阅配置中">
              <NInput v-model:value="editing!.comment" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="可选说明" />
            </NFormItem>
          </template>
          <template v-else>
            <NFormItem label="规则内容" required feedback="例如 DOMAIN-SUFFIX,example.com,DIRECT 或 RULE-SET,MyRules,ProxyList">
              <NInput v-model:value="editing.rule" placeholder="DOMAIN-SUFFIX,example.com,DIRECT" />
            </NFormItem>
            <NFormItem v-if="editing.mode === 'builtin'" label="快捷改目标">
              <NSelect v-model:value="editing.target" :options="targetOptions" clearable filterable placeholder="留空则按上方完整规则文本生效" />
            </NFormItem>
            <NFormItem v-if="editing.mode === 'custom'" label="默认位置">
              <NRadioGroup v-model:value="editing.placement">
                <NRadioButton value="prepend">前置（最先匹配）</NRadioButton>
                <NRadioButton value="append">后置（兜底前）</NRadioButton>
              </NRadioGroup>
            </NFormItem>
            <NFormItem label="注释" feedback="在列表悬停查看，并作为注释输出到订阅配置中">
              <NInput v-model:value="editing!.comment" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="可选说明" />
            </NFormItem>
          </template>
        </NForm>
        <template #footer>
          <NSpace justify="end">
            <NButton @click="editing = null">取消</NButton>
            <NButton type="primary" :disabled="!editing.isPack && !editing.rule.trim()" @click="saveRule">确定</NButton>
          </NSpace>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.subpanel { display: grid; gap: 10px; }
.subpanel-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.search-input { width: 200px; }
.inline-label { font-size: 12px; white-space: nowrap; }
.final-select { width: 140px; }
.sample-box { font-size: 12px; line-height: 1.6; padding: 8px 10px; border: 1px solid var(--ps-border); border-radius: 8px; width: 100%; }
</style>
