import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { after, before, test } from 'node:test'
import { setImmediate } from 'node:timers/promises'
import { createSSRApp, effectScope, h, nextTick, reactive, ref, ssrContextKey } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'

const require = createRequire(import.meta.url)
let server
let UpstreamsTab
let UserMultiPicker
let messageKey

const savedGlobals = {}
function stubGlobal(name, value) {
  savedGlobals[name] = Object.getOwnPropertyDescriptor(globalThis, name)
  globalThis[name] = value
}
function restoreGlobals() {
  for (const [name, desc] of Object.entries(savedGlobals)) {
    if (desc) Object.defineProperty(globalThis, name, desc)
    else delete globalThis[name]
  }
}

before(async () => {
  const el = () => ({ style: {}, dataset: {}, setAttribute() {}, appendChild: (child) => child, removeChild() {}, classList: { add() {}, remove() {} }, textContent: '' })
  stubGlobal('window', { addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) })
  stubGlobal('Image', class {})
  stubGlobal('document', { baseURI: 'http://localhost/', documentElement: el(), head: el(), body: el(), createElement: el, createTextNode: el })
  server = await createServer({ configFile: false, plugins: [vue()], server: { middlewareMode: true }, logLevel: 'silent' })
  ;({ default: UpstreamsTab } = await server.ssrLoadModule('/src/views/stack/UpstreamsTab.vue'))
  ;({ default: UserMultiPicker } = await server.ssrLoadModule('/src/components/UserMultiPicker.vue'))
  ;({ messageApiInjectionKey: messageKey } = require('naive-ui/lib/message/src/context'))
})

after(async () => {
  await server?.close()
  restoreGlobals()
})

function makeStack(id = 1, overrides = {}) {
  return {
    id,
    name: `stack-${id}`,
    direct_users: [],
    direct_suffix: ' [DRT]',
    direct_overrides: [],
    mihomo: { upstreams: [], groups: [], rules: { final: 'DIRECT', extra: [] } },
    ...overrides,
  }
}

function setup(t, { stack = makeStack(), users = [], errors = { fields: {}, global: [] } } = {}) {
  const scope = effectScope()
  t.after(() => scope.stop())
  const props = reactive({ stack, summaries: [], users, errors })
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, { success() {}, warning() {}, error() {}, info() {} })
  const state = app.runWithContext(() => scope.run(() => UpstreamsTab.setup(props, { expose() {} })))
  return { state, props }
}

test('直连上游订阅默认折叠并安全显示摘要', (t) => {
  const empty = setup(t, {
    stack: makeStack(1, { direct_users: undefined, direct_overrides: undefined }),
  })
  assert.deepEqual(empty.state.directExpanded.value, [])
  assert.equal(empty.state.directHasErrors.value, false)
  assert.equal(empty.state.directSummary.value, '未启用')

  const { state } = setup(t, {
    stack: makeStack(2, { direct_users: ['alice', 'bob'], direct_overrides: [{ user: 'alice', upstream: 'u1', config: { uuid: 'x' } }] }),
    users: [{ name: 'alice' }, { name: 'bob' }],
  })
  assert.deepEqual(state.directExpanded.value, [])
  assert.equal(state.directHasErrors.value, false)
  assert.equal(state.directSummary.value, '已授权 2 人 · 1 条覆盖')
})

test('挂载时已有直连错误直接展开，且同 Stack 保存不重置手动展开状态', async (t) => {
  const { state, props } = setup(t, {
    errors: { fields: { 'direct_users[0]': 'unknown user' }, global: [] },
  })
  assert.equal(state.directHasErrors.value, true)
  assert.deepEqual(state.directExpanded.value, ['direct'])

  props.errors = { fields: {}, global: [] }
  props.stack = makeStack(1, { direct_users: ['alice'] })
  await nextTick()
  await setImmediate()
  assert.deepEqual(state.directExpanded.value, ['direct'])
})

test('直连校验错误触发展开（含手动收起后再次保存报错），切换 Stack 时恢复折叠', async (t) => {
  const { state, props } = setup(t)
  assert.deepEqual(state.directExpanded.value, [])

  props.errors = { fields: { direct_suffix: 'invalid' }, global: [] }
  await nextTick()
  assert.equal(state.directHasErrors.value, true)
  assert.deepEqual(state.directExpanded.value, ['direct'])

  // 用户手动收起后若再次保存仍报直连错误，应重新展开以暴露错误字段。
  state.directExpanded.value = []
  props.errors = { fields: { 'direct_overrides[0].config': 'bad' }, global: [] }
  await nextTick()
  assert.deepEqual(state.directExpanded.value, ['direct'])

  props.errors = { fields: {}, global: [] }
  props.stack = makeStack(2)
  await nextTick()
  assert.deepEqual(state.directExpanded.value, [])
})

test('直连上游计数只统计独立节点（node/raw），不把远端主机算入其中', (t) => {
  const { state } = setup(t, {
    stack: makeStack(3, {
      mihomo: {
        upstreams: [
          { name: 'ext-node', type: 'node', node: 'hk-1', enabled: true },
          { name: 'ext-1', type: 'raw', enabled: true, config: { type: 'vmess', server: '1.1.1.1', port: 443 } },
          { name: 'ext-off', type: 'node', node: 'hk-off', enabled: false },
          { name: 'rh-1', type: 'remote-host', enabled: true, remote_host: 'hk-1', user: 'alice' },
        ],
        groups: [],
        rules: { final: 'DIRECT', extra: [] },
      },
    }),
  })
  assert.equal(state.externalCount.value, 2)
  assert.equal(state.directSourceCount.value, 2)
  assert.equal(state.directDisabled.value, false)
  assert.equal(state.hasActiveRemoteHost.value, true)
})

test('仅含远端主机且无直连源时禁用直连上游授权，混用独立节点或订阅直连时保持可用', (t) => {
  const remoteOnly = setup(t, {
    stack: makeStack(4, {
      mihomo: {
        upstreams: [{ name: 'rh-only', type: 'remote-host', enabled: true, remote_host: 'hk-1', user: 'alice' }],
        provider_refs: [],
        groups: [],
        rules: { final: 'DIRECT', extra: [] },
      },
    }),
  })
  assert.equal(remoteOnly.state.directSourceCount.value, 0)
  assert.equal(remoteOnly.state.hasActiveRemoteHost.value, true)
  assert.equal(remoteOnly.state.directDisabled.value, true)

  const providerOnly = setup(t, {
    stack: makeStack(5, {
      mihomo: {
        upstreams: [{ name: 'rh-only', type: 'remote-host', enabled: true, remote_host: 'hk-1', user: 'alice' }],
        provider_refs: ['airport'],
        groups: [],
        rules: { final: 'DIRECT', extra: [] },
      },
    }),
  })
  providerOnly.state.globalProviders.value = [
    { id: 1, name: 'airport', url: '••••••', fetch_mode: 'direct', auto_update: false, interval: 3600, direct_nodes: [{ name: 'HK-1' }], stack_count: 1, running_count: 1, applied_count: 1, can_inspect: true, pending: false, updating: false, node_count: 1, last_attempt_at: 0, last_success_at: 0, last_error: '', stacks: [] },
  ]
  assert.equal(providerOnly.state.directSourceCount.value, 1)
  assert.equal(providerOnly.state.directDisabled.value, false)
})

test('UserMultiPicker 禁用时禁用未选用户和全选按钮，仍允许取消已选用户或清空', async () => {
  const renderPicker = async (selected) => renderToString(createSSRApp({
    setup() {
      return () => h(UserMultiPicker, {
        users: [{ name: 'alice' }, { name: 'bob' }],
        value: selected,
        disabled: true,
        selectAllLabel: '选择所有用户',
        clearAllLabel: '清空',
      })
    },
  }))

  const htmlWithAlice = await renderPicker(['alice'])
  assert.match(htmlWithAlice, /class="user-picker disabled"/)
  // alice 已选中：不应被禁用；bob 未选中：应带 disabled 属性。
  assert.match(htmlWithAlice, /<button type="button" role="checkbox" aria-checked="true" class="picker-toggle"[^>]*>.*?alice.*?<\/button>/s)
  assert.match(htmlWithAlice, /<button type="button" role="checkbox" aria-checked="false" disabled class="picker-toggle"[^>]*>.*?bob.*?<\/button>/s)
  // 「选择所有用户」应禁用，「清空」在仍有已选用户时保持可点击。
  assert.match(htmlWithAlice, /class="[^"]*n-button--disabled[^"]*"[^>]*>(?:(?!<\/button>).)*?选择所有用户/s)
  assert.doesNotMatch(htmlWithAlice, /class="[^"]*n-button--disabled[^"]*"[^>]*>(?:(?!<\/button>).)*?清空/s)

  const htmlEmpty = await renderPicker([])
  assert.match(htmlEmpty, /class="[^"]*n-button--disabled[^"]*"[^>]*>(?:(?!<\/button>).)*?清空/s)
})
