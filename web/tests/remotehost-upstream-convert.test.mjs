import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { after, before, test } from 'node:test'
import { createSSRApp, effectScope, reactive, ssrContextKey } from 'vue'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'

const require = createRequire(import.meta.url)
let server
let UpstreamsTab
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
  ;({ default: UpstreamsTab } = await server.ssrLoadModule('/src/views/stack/UpstreamsTab.vue'))
  ;({ api } = await server.ssrLoadModule('/src/api/client.ts'))
  ;({ messageApiInjectionKey: messageKey } = require('naive-ui/lib/message/src/context'))
})

after(async () => {
  await server?.close()
  restoreGlobals()
})

function setup(t, stack) {
  const scope = effectScope()
  t.after(() => scope.stop())
  const props = reactive({ stack, summaries: [], users: [{ name: 'alice' }], errors: { fields: {}, global: [] } })
  const messages = []
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, {
    success: (m) => messages.push(['success', m]),
    warning: (m) => messages.push(['warning', m]),
    error: (m) => messages.push(['error', m]),
    info: (m) => messages.push(['info', m]),
  })
  const state = app.runWithContext(() => scope.run(() => UpstreamsTab.setup(props, { expose() {} })))
  return { state, props, messages }
}

test('列表行一键将远端主机上游转为独立节点引用，保留名称与启用状态并清空关联字段', async (t) => {
  const originalPost = api.POST
  t.after(() => { api.POST = originalPost })
  const requests = []
  api.POST = async (path, init) => {
    requests.push({ path, body: init?.body })
    return {
      data: {
        id: 7,
        name: 'hk-node',
        config: {
          type: 'vmess', server: 'hk.example.com', port: 443,
          uuid: '11111111-1111-4111-8111-111111111111', network: 'ws', tls: true,
        },
        referenced_by: [],
      },
    }
  }

  const stack = {
    id: 1,
    name: 'edge1',
    direct_users: ['alice'],
    direct_suffix: ' [DRT]',
    direct_overrides: [],
    mihomo: {
      upstreams: [
        { name: 'hk-node', enabled: true, type: 'remote-host', remote_host: 'hk', user: 'alice', profile: '' },
      ],
      groups: [{ name: 'AllProxy', type: 'select', proxies: ['hk-node', 'DIRECT'] }],
      rules: { profile: 'default', final: 'AllProxy', extra: [] },
    },
  }

  const { state, messages } = setup(t, stack)
  await state.convertRowToNode(0)

  assert.equal(requests.length, 1)
  assert.equal(requests[0].path, '/api/remote-hosts/promote-upstream')
  assert.deepEqual(requests[0].body, { name_hint: 'hk-node', remote_host: 'hk', user: 'alice', profile: undefined, remote_client: undefined })

  const converted = stack.mihomo.upstreams[0]
  assert.equal(converted.name, 'hk-node')
  assert.equal(converted.enabled, true)
  assert.equal(converted.type, 'node')
  assert.equal(converted.node, 'hk-node')
  assert.equal(converted.config, null)
  assert.equal(converted.remote_host, '')
  assert.equal(converted.remote_client, '')
  assert.equal(converted.user, '')
  assert.equal(converted.profile, '')
  assert.equal(state.standaloneNodes.value.length, 1)
  assert.equal(state.externalCount.value, 1)
  assert.deepEqual(stack.mihomo.groups[0].proxies, ['hk-node', 'DIRECT'])
  assert.equal(messages[0][0], 'success')
})

test('编辑抽屉内一键转换 VLESS 远端主机上游会转为全局独立节点引用并可暂存', async (t) => {
  const originalPost = api.POST
  t.after(() => { api.POST = originalPost })
  api.POST = async () => ({
    data: {
      id: 9,
      name: 'la-guest-2',
      config: {
        type: 'vless', server: 'la.example.com', port: 443,
        uuid: '22222222-2222-4222-8222-222222222222', network: 'tcp', tls: true,
        flow: 'xtls-rprx-vision', 'reality-opts': { 'public-key': 'pub', 'short-id': '01ab' },
      },
      referenced_by: [],
    },
  })

  const stack = {
    id: 2,
    name: 'edge2',
    direct_users: [],
    direct_suffix: ' [DRT]',
    direct_overrides: [],
    mihomo: {
      upstreams: [
        { name: 'la-guest', enabled: false, type: 'remote-host', remote_host: 'la', remote_client: 'guest' },
      ],
      groups: [],
      rules: { profile: 'default', final: 'DIRECT', extra: [] },
    },
  }

  const { state } = setup(t, stack)
  state.open(0)
  await state.convertDraftToNode()

  assert.equal(state.editing.value.draft.type, 'node')
  assert.equal(state.editing.value.draft.node, 'la-guest-2')
  assert.equal(state.selectedNodeSummary.value, 'vless la.example.com:443')

  state.confirm()
  assert.equal(state.editing.value, null)
  assert.equal(stack.mihomo.upstreams[0].type, 'node')
  assert.equal(stack.mihomo.upstreams[0].node, 'la-guest-2')
  assert.equal(stack.mihomo.upstreams[0].enabled, false)
  assert.equal(stack.mihomo.upstreams[0].remote_host, '')
  assert.equal(stack.mihomo.upstreams[0].remote_client, '')
  assert.equal(stack.mihomo.upstreams[0].config, null)
})
