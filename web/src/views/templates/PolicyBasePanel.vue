<script setup lang="ts">
import { computed, h, ref } from 'vue'
import {
  NAlert, NButton, NDataTable, NDrawer, NDrawerContent, NForm, NFormItem, NInput,
  NPopconfirm, NRadioButton, NRadioGroup, NSpace, NSwitch, NTag, NText, type DataTableColumns,
} from 'naive-ui'
import YAML from 'yaml'
import CodeEditor from '../../components/CodeEditor.vue'
import { rowNoteTip } from '../../util/table'
import {
  DEFAULT_RULESET_BASE_URL, makeCopyName, resolveExtraProxies, resolveProxyGroups, toggleExtraProxy, toggleProxyGroup, toggleRule,
  type BuiltinManifest, type ExtraProxyRow, type ExtraProxySpec, type FormatPolicy,
} from './policyHelpers'

const props = defineProps<{ manifest: BuiltinManifest; policy: FormatPolicy }>()

const editing = ref<{
  mode: 'builtin' | 'custom'
  wasBuiltinUnmodified: boolean
  initialSpecJSON: string
  id: string
  draft: ExtraProxySpec
  sectionText: string
  optionsYAML: string
  yamlError: string
} | null>(null)

const extraRows = computed(() => resolveExtraProxies(props.manifest, props.policy))

const showPremiumTailscaleHint = computed(() => {
  if (props.manifest.format !== 'premium') return false
  const tsEnabled = extraRows.value.some((item) => item.id === 'ts' && item.enabled)
  if (!tsEnabled) return false
  const lanGroupOff = !(props.policy.enabled_groups ?? []).includes('LAN10_1_1') || !(props.policy.enabled_groups ?? []).includes('LAN10_2')
  const lanRuleOff = !(props.policy.enabled_rules ?? []).includes('lan_10_1_1') || !(props.policy.enabled_rules ?? []).includes('lan_10_2') ||
    !(props.policy.enabled_rules ?? []).includes('lan_10_1_1_dns') || !(props.policy.enabled_rules ?? []).includes('lan_10_2_dns')
  return lanGroupOff || lanRuleOff
})

function enablePremiumLanDefaults() {
  for (const group of ['LAN10_1_1', 'LAN10_2']) toggleProxyGroup(props.manifest, props.policy, group, true)
  for (const rule of ['lan_10_1_1', 'lan_10_2', 'lan_10_1_1_dns', 'lan_10_2_dns', 'lan_192_168_dns']) toggleRule(props.manifest, props.policy, rule, true)
}

const columns = computed<DataTableColumns<ExtraProxyRow>>(() => [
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
            onUpdateValue: (val: boolean) => toggleExtraProxy(props.manifest, props.policy, row.id, val),
          }),
  },
  {
    title: '代理名',
    key: 'name',
    width: 140,
    render: (row) =>
      h(NSpace, { size: 6, align: 'center', wrap: false }, () => [
        h(NText, { strong: row.enabled, depth: row.enabled ? undefined : 3 }, () => row.spec.name),
        row.origin === 'modified' ? h(NTag, { size: 'tiny', bordered: false, type: 'warning' }, () => '已改') : null,
        rowNoteTip(row.spec.comment),
      ]),
  },
  { title: '类型', key: 'type', width: 100, render: (row) => row.spec.type },
  {
    title: '配置摘要',
    key: 'summary',
    ellipsis: { tooltip: true },
    render: (row) =>
      props.manifest.format === 'surge'
        ? row.spec.type === 'raw'
          ? row.spec.raw_line || '-'
          : `section-name=${row.spec.section_name}`
        : JSON.stringify(row.spec.options ?? {}),
  },
  {
    title: '操作',
    key: 'actions',
    width: 190,
    render: (row) =>
      h(NSpace, { size: 4, wrap: false }, () => [
        h(NButton, { size: 'tiny', onClick: () => openEdit(row) }, () => '编辑'),
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => duplicateExtra(row) }, () => '复制'),
        row.origin === 'modified'
          ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => resetExtra(row.id) }, () => '还原')
          : null,
        row.origin === 'custom'
          ? h(NPopconfirm, { onPositiveClick: () => deleteCustomExtra(row.id) }, {
              trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'),
              default: () => `删除静态代理 ${row.spec.name}？`,
            })
          : null,
      ]),
  },
])

function duplicateExtra(row: ExtraProxyRow) {
  const existingIDs = [
    ...props.manifest.extra_proxies.map((item) => item.id),
    ...(props.policy.custom_extra_proxies ?? []).map((item) => item.id),
  ]
  const existingNames = [
    ...props.manifest.extra_proxies.map((item) => item.name),
    ...(props.policy.custom_extra_proxies ?? []).map((item) => item.name),
    ...resolveProxyGroups(props.manifest, props.policy).map((item) => item.key),
  ]
  const existingSections = [
    ...props.manifest.extra_proxies.map((item) => item.section_name ?? ''),
    ...(props.policy.custom_extra_proxies ?? []).map((item) => item.section_name ?? ''),
  ].filter(Boolean)

  const id = makeCopyName(row.id, existingIDs)
  const name = makeCopyName(row.spec.name, existingNames)
  const copy: ExtraProxySpec = {
    ...JSON.parse(JSON.stringify(row.spec)),
    id,
    name,
  }
  if (props.manifest.format === 'surge' && copy.type !== 'raw' && copy.section_name) {
    copy.section_name = makeCopyName(copy.section_name, existingSections)
  }
  const list = [...(props.policy.custom_extra_proxies ?? [])]
  const idx = row.origin === 'custom' ? list.findIndex((item) => item.id === row.id) : -1
  if (idx >= 0) list.splice(idx + 1, 0, copy)
  else list.push(copy)
  props.policy.custom_extra_proxies = list
}

function openCreate() {
  const isSurge = props.manifest.format === 'surge'
  const draft: ExtraProxySpec = isSurge
    ? { id: '', name: '', type: 'tailscale', section_name: 'Tailscale', section_lines: ['auth-key = tskey-auth-xxx'], raw_line: '' }
    : { id: '', name: 'ts', type: 'tailscale', options: { hostname: 'mihomo-client', 'auth-key': 'tskey-auth-xxx', 'accept-routes': true, udp: true } }
  editing.value = {
    mode: 'custom',
    wasBuiltinUnmodified: false,
    initialSpecJSON: '',
    id: '',
    draft: { ...draft, comment: '' },
    sectionText: (draft.section_lines ?? []).join('\n'),
    optionsYAML: YAML.stringify(draft.options ?? {}),
    yamlError: '',
  }
}

function openEdit(row: ExtraProxyRow) {
  const draft: ExtraProxySpec = JSON.parse(JSON.stringify(row.spec))
  draft.comment ??= ''
  editing.value = {
    mode: row.origin === 'custom' ? 'custom' : 'builtin',
    wasBuiltinUnmodified: row.origin === 'builtin',
    initialSpecJSON: JSON.stringify(draft),
    id: row.id,
    draft,
    sectionText: (draft.section_lines ?? []).join('\n'),
    optionsYAML: YAML.stringify(draft.options ?? {}),
    yamlError: '',
  }
}

function saveExtra() {
  if (!editing.value) return
  const { mode, wasBuiltinUnmodified, initialSpecJSON, id, draft, sectionText, optionsYAML } = editing.value
  draft.name = draft.name.trim()
  draft.comment = (draft.comment ?? '').trim()
  if (!draft.name) return
  if (props.manifest.format === 'surge') {
    draft.section_lines = sectionText.split('\n').map((line) => line.trim()).filter(Boolean)
  } else {
    try {
      const parsed = YAML.parse(optionsYAML)
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        editing.value.yamlError = '选项必须是 YAML 对象（键值对）'
        return
      }
      draft.options = parsed
      editing.value.yamlError = ''
    } catch (err) {
      editing.value.yamlError = err instanceof Error ? err.message : 'YAML 解析失败'
      return
    }
  }
  if (mode === 'builtin') {
    draft.id = id
    if (!wasBuiltinUnmodified || JSON.stringify(draft) !== initialSpecJSON) {
      const overrides = (props.policy.extra_proxy_overrides ?? []).filter((item) => item.id !== id)
      overrides.push(draft)
      props.policy.extra_proxy_overrides = overrides
    }
  } else {
    const customID = id || `extra_${Date.now().toString(36)}`
    draft.id = customID
    const list = [...(props.policy.custom_extra_proxies ?? [])]
    const idx = list.findIndex((item) => item.id === customID)
    if (idx >= 0) list[idx] = draft
    else list.push(draft)
    props.policy.custom_extra_proxies = list
  }
  editing.value = null
}

function resetExtra(id: string) {
  props.policy.extra_proxy_overrides = (props.policy.extra_proxy_overrides ?? []).filter((item) => item.id !== id)
}

function deleteCustomExtra(id: string) {
  props.policy.custom_extra_proxies = (props.policy.custom_extra_proxies ?? []).filter((item) => item.id !== id)
}
</script>

<template>
  <div class="subpanel">
    <template v-if="manifest.supports_extra_proxies">
      <div class="section-head">
        <div>
          <NText strong>内置 / 自定义静态代理（WireGuard / Tailscale）</NText>
          <NText depth="3" class="section-desc">
            {{ manifest.format === 'surge' ? '对应 Surge [Proxy] 静态节点及配套 [WireGuard]/[Tailscale] 配置段' : '对应 Mihomo proxies 段的原生节点（如 type: tailscale）' }}
          </NText>
        </div>
        <NButton size="small" type="primary" @click="openCreate">新增静态代理</NButton>
      </div>

      <NAlert v-if="showPremiumTailscaleHint" type="info" :bordered="false">
        <NSpace align="center" justify="space-between" style="width: 100%">
          <span>已开启 Tailscale（ts）节点，建议同时启用预置的 LAN10_1_1 / LAN10_2 分组及内网规则。</span>
          <NButton size="tiny" type="primary" secondary @click="enablePremiumLanDefaults">一键启用</NButton>
        </NSpace>
      </NAlert>

      <NDataTable :columns="columns" :data="extraRows" :row-key="(row: ExtraProxyRow) => row.id" size="small" :scroll-x="620" />
    </template>

    <div class="section-head" style="margin-top: 6px">
      <NText strong>基础配置与全局参数</NText>
    </div>

    <NForm label-placement="left" label-width="130" size="small">
      <NFormItem label="默认测速 URL">
        <NInput v-model:value="policy.test_url" clearable :placeholder="manifest.default_test_url" />
      </NFormItem>
      <NFormItem v-if="manifest.format === 'surge'" label="RuleSet 镜像前缀">
        <NInput v-model:value="policy.rule_set_base_url" clearable :placeholder="DEFAULT_RULESET_BASE_URL" />
      </NFormItem>
      <NFormItem label="基础头部段">
        <div class="header-box">
          <div class="header-actions">
            <NTag size="small" :bordered="false" :type="policy.header_override ? 'warning' : 'default'">
              {{ policy.header_override ? '已自定义基础段' : '使用内置基础段' }}
            </NTag>
            <NButton v-if="!policy.header_override" size="tiny" secondary @click="policy.header_override = manifest.default_header">
              基于内置基础段修改
            </NButton>
            <NButton v-else size="tiny" quaternary @click="policy.header_override = ''">恢复默认基础段</NButton>
          </div>
          <CodeEditor
            v-if="policy.header_override"
            v-model:value="policy.header_override"
            :language="manifest.format === 'surge' ? 'text' : 'yaml'"
            min-height="180px"
          />
          <CodeEditor
            v-else
            :value="manifest.default_header"
            :language="manifest.format === 'surge' ? 'text' : 'yaml'"
            readonly
            min-height="140px"
          />
        </div>
      </NFormItem>
    </NForm>

    <NDrawer :show="!!editing" :width="500" @update:show="(v) => !v && (editing = null)">
      <NDrawerContent v-if="editing" :title="editing.mode === 'custom' ? '静态代理配置' : `编辑静态代理 ${editing.draft.name}`" closable>
        <NForm label-placement="left" label-width="104">
          <NFormItem label="代理名" required>
            <NInput v-model:value="editing.draft.name" :disabled="editing.mode === 'builtin'" placeholder="如 ts" />
          </NFormItem>
          <NFormItem label="类型">
            <NRadioGroup v-model:value="editing.draft.type" :disabled="editing.mode === 'builtin'">
              <NRadioButton value="tailscale">tailscale</NRadioButton>
              <NRadioButton value="wireguard">wireguard</NRadioButton>
              <NRadioButton v-if="manifest.format === 'surge'" value="raw">raw</NRadioButton>
            </NRadioGroup>
          </NFormItem>
          <template v-if="manifest.format === 'surge'">
            <NFormItem v-if="editing.draft.type === 'raw'" label="原始代理行" required>
              <NInput v-model:value="editing.draft.raw_line" placeholder="name = custom, ..." />
            </NFormItem>
            <template v-else>
              <NFormItem label="Section 名" required>
                <NInput v-model:value="editing.draft.section_name" placeholder="Tailscale" />
              </NFormItem>
              <NFormItem label="Section 参数" feedback="每行一个配置项，如 auth-key = tskey-auth-xxx">
                <NInput v-model:value="editing.sectionText" type="textarea" :autosize="{ minRows: 4, maxRows: 10 }" />
              </NFormItem>
            </template>
          </template>
          <template v-else>
            <NFormItem label="YAML 参数" :validation-status="editing.yamlError ? 'error' : undefined" :feedback="editing.yamlError || '例如 hostname、auth-key、state-dir、accept-routes'">
              <CodeEditor v-model:value="editing.optionsYAML" language="yaml" min-height="180px" />
            </NFormItem>
          </template>
          <NFormItem label="注释" feedback="在列表悬停查看，并作为注释输出到订阅配置中">
            <NInput v-model:value="editing!.draft.comment" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="可选说明" />
          </NFormItem>
        </NForm>
        <template #footer>
          <NSpace justify="end">
            <NButton @click="editing = null">取消</NButton>
            <NButton type="primary" :disabled="!editing.draft.name.trim()" @click="saveExtra">确定</NButton>
          </NSpace>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.subpanel { display: grid; gap: 12px; }
.section-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.section-desc { display: block; font-size: 12px; }
.header-box { display: grid; gap: 8px; width: 100%; }
.header-actions { display: flex; align-items: center; gap: 8px; }
</style>
