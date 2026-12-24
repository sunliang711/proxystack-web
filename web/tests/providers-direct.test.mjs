import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { after, before, test } from 'node:test'
import { createSSRApp, effectScope, ssrContextKey } from 'vue'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'

const require = createRequire(import.meta.url)
let server
let GlobalProvidersPanel
let ProvidersPanel
let api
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
  const el = () => ({ style: {}, dataset: {}, setAttribute() {}, appendChild: (child) => child, classList: { add() {}, remove() {} }, textContent: '' })
  stubGlobal('window', { addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) })
  stubGlobal('Image', class {})
  stubGlobal('document', { baseURI: 'http://localhost/', documentElement: el(), head: el(), createElement: el, createTextNode: el })
  server = await createServer({ configFile: false, plugins: [vue()], server: { middlewareMode: true }, logLevel: 'silent' })
  ;({ default: GlobalProvidersPanel } = await server.ssrLoadModule('/src/views/upstream/GlobalProvidersPanel.vue'))
  ;({ default: ProvidersPanel } = await server.ssrLoadModule('/src/views/stack/ProvidersPanel.vue'))
  ;({ api } = await server.ssrLoadModule('/src/api/client.ts'))
  ;({ messageApiInjectionKey: messageKey } = require('naive-ui/lib/message/src/context'))
})

after(async () => {
  await server?.close()
  restoreGlobals()
})

function setupGlobal(t) {
  const scope = effectScope()
  t.after(() => scope.stop())
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, { warning() {}, error() {}, success() {}, info() {} })
  return app.runWithContext(() => scope.run(() => GlobalProvidersPanel.setup({}, { emit() {}, expose() {} })))
}

function setupStackPanel(t, providerRefs, errors = { fields: {}, global: [] }) {
  const scope = effectScope()
  t.after(() => scope.stop())
  const stack = {
    id: 1,
    name: 'edge1',
    mihomo: {
      provider_refs: providerRefs,
      groups: [{ name: 'Proxy', type: 'select', proxies: [], use: [] }],
      rules: { final: 'Proxy' },
    },
  }
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, { warning() {}, error() {}, success() {}, info() {} })
  const state = app.runWithContext(() =>
    scope.run(() => ProvidersPanel.setup({ stack, errors, dirty: false, savedVersion: 1 }, { expose() {} })),
  )
  return { state, stack }
}

test('全局订阅来源在未被启用的 Stack 引用时不允许查看实时节点，启用后支持直连勾选与保存', async (t) => {
  const originalPut = api.PUT
  const originalGet = api.GET
  t.after(() => {
    api.PUT = originalPut
    api.GET = originalGet
  })
  let savedPath = ''
  let savedBody = null
  api.GET = async () => ({ data: [] })
  api.PUT = async (path, init) => {
    savedPath = path
    savedBody = init?.body
    return {
      data: {
        id: 10,
        name: 'airport',
        url: '••••••',
        fetch_mode: 'direct',
        auto_update: false,
        interval: 3600,
        direct_nodes: savedBody.direct_nodes,
        stack_count: 1,
        running_count: 1,
        applied_count: 1,
        can_inspect: true,
        pending: false,
        updating: false,
        node_count: 2,
        last_attempt_at: 0,
        last_success_at: 0,
        last_error: '',
        stacks: [{ stack_id: 1, stack_name: 'edge1', running: true, applied: true, pending: false, updating: false, node_count: 2, last_attempt_at: 0, last_success_at: 0, last_error: '' }],
      },
    }
  }

  const state = setupGlobal(t)
  state.openNodes({
    id: 10,
    name: 'airport',
    url: '••••••',
    fetch_mode: 'direct',
    auto_update: false,
    interval: 3600,
    direct_nodes: [{ name: 'Gone-1' }],
    stack_count: 2,
    running_count: 1,
    applied_count: 1,
    can_inspect: false,
    pending: false,
    updating: false,
    node_count: 0,
    last_attempt_at: 0,
    last_success_at: 0,
    last_error: '',
    stacks: [
      { stack_id: 1, stack_name: 'edge1', running: true, applied: false, pending: true, updating: false, node_count: 0, last_attempt_at: 0, last_success_at: 0, last_error: '' },
      { stack_id: 2, stack_name: 'edge2', running: false, applied: true, pending: false, updating: false, node_count: 0, last_attempt_at: 0, last_success_at: 0, last_error: '' },
    ],
  })
  assert.equal(state.activeCanInspect.value, false)

  state.nodesFor.value = {
    ...state.nodesFor.value,
    stack_count: 1,
    running_count: 1,
    applied_count: 1,
    can_inspect: true,
    stacks: [{ stack_id: 1, stack_name: 'edge1', running: true, applied: true, pending: false, updating: false, node_count: 2, last_attempt_at: 0, last_success_at: 0, last_error: '' }],
  }
  assert.equal(state.activeCanInspect.value, true)

  state.toggleDirectNode('HK-1', true)
  state.toggleDirectNode('HK-1', true)
  state.toggleDirectNode('JP-2', true)
  assert.deepEqual(state.selectedDirect.value, ['Gone-1', 'HK-1', 'JP-2'])

  state.nodesLoading.value = false
  state.nodesError.value = ''
  state.providerNodes.value = [
    { key: 'HK-1', name: 'airport | HK-1', type: 'Vmess', server: '1.1.1.1', port: '443' },
    { key: 'JP-2', name: 'airport | JP-2', type: 'Socks5', server: '2.2.2.2', port: '1080' },
  ]
  assert.deepEqual(state.staleDirectNodes.value, ['Gone-1'])
  state.nodeFilter.value = 'jp-2'
  assert.deepEqual(state.filteredProviderNodes.value.map((item) => item.key), ['JP-2'])

  state.toggleDirectNode('Gone-1', false)
  state.toggleDirectNode('JP-2', false)
  await state.saveDirectNodes()
  assert.equal(savedPath, '/api/providers/{id}/direct-nodes')
  assert.deepEqual(savedBody.direct_nodes, [{ name: 'HK-1' }])
  assert.deepEqual(state.selectedDirect.value, ['HK-1'])
})

test('Stack 订阅面板支持引用和移除全局订阅来源，并同步代理组 use', (t) => {
  const { state, stack } = setupStackPanel(t, [])
  state.globalProviders.value = [
    { id: 10, name: 'airport', url: '••••••', fetch_mode: 'direct', auto_update: true, interval: 3600, direct_nodes: [{ name: 'HK-1' }], stack_count: 0, running_count: 0, applied_count: 0, pending: false, updating: false, node_count: 0, last_attempt_at: 0, last_success_at: 0, last_error: '', stacks: [] },
  ]
  state.openAttach()
  state.attachNames.value = ['airport']
  state.confirmAttach()
  assert.deepEqual(stack.mihomo.provider_refs, ['airport'])
  assert.deepEqual(stack.mihomo.groups[0].use, ['airport'])

  state.removeRef(0)
  assert.deepEqual(stack.mihomo.provider_refs, [])
  assert.deepEqual(stack.mihomo.groups[0].use, [])
})
