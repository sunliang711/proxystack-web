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

test('列表行一键将远端主机上游转为外部节点，保留名称与启用状态并清空引用字段', async (t) => {
  const originalPost = api.POST
  t.after(() => { api.POST = originalPost })
  const requests = []
  api.POST = async (path, init) => {
    requests.push({ path, body: init?.body })
    return {
      data: {
        config: {
          type: 'vmess', server: 'hk.example.com', port: 443,
          uuid: '11111111-1111-4111-8111-111111111111', network: 'ws', tls: true,
        },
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
  await state.convertRowToRaw(0)

  assert.equal(requests.length, 1)
  assert.equal(requests[0].path, '/api/remote-hosts/resolve-upstream')
  assert.deepEqual(requests[0].body, { remote_host: 'hk', user: 'alice', profile: undefined, remote_client: undefined })

  const converted = stack.mihomo.upstreams[0]
  assert.equal(converted.name, 'hk-node')
  assert.equal(converted.enabled, true)
  assert.equal(converted.type, 'raw')
  assert.equal(converted.remote_host, '')
  assert.equal(converted.remote_client, '')
  assert.equal(converted.user, '')
  assert.equal(converted.profile, '')
  assert.equal(converted.config.uuid, '11111111-1111-4111-8111-111111111111')
  assert.equal(state.externalCount.value, 1)
  assert.deepEqual(stack.mihomo.groups[0].proxies, ['hk-node', 'DIRECT'])
  assert.equal(messages[0][0], 'success')
})

test('编辑抽屉内一键转换 VLESS 远端主机上游会自动切到 YAML 页并可暂存', async (t) => {
  const originalPost = api.POST
  t.after(() => { api.POST = originalPost })
  api.POST = async () => ({
    data: {
      config: {
        type: 'vless', server: 'la.example.com', port: 443,
        uuid: '22222222-2222-4222-8222-222222222222', network: 'tcp', tls: true,
        flow: 'xtls-rprx-vision', 'reality-opts': { 'public-key': 'pub', 'short-id': '01ab' },
      },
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
  await state.convertDraftToRaw()

  assert.equal(state.editing.value.draft.type, 'raw')
  assert.equal(state.editorTab.value, 'yaml')
  assert.match(state.yamlText.value, /type: vless/)
  assert.match(state.yamlText.value, /22222222-2222-4222-8222-222222222222/)

  state.confirm()
  assert.equal(state.editing.value, null)
  assert.equal(stack.mihomo.upstreams[0].type, 'raw')
  assert.equal(stack.mihomo.upstreams[0].enabled, false)
  assert.equal(stack.mihomo.upstreams[0].remote_host, '')
  assert.equal(stack.mihomo.upstreams[0].remote_client, '')
  assert.equal(stack.mihomo.upstreams[0].config.type, 'vless')
})
