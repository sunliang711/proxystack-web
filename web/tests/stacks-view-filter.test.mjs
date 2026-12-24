import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { after, before, test } from 'node:test'
import { createSSRApp, effectScope, ssrContextKey } from 'vue'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'

const require = createRequire(import.meta.url)
let server
let StacksView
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
  stubGlobal('localStorage', { getItem: () => null, setItem() {} })
  server = await createServer({ configFile: false, plugins: [vue()], server: { middlewareMode: true }, logLevel: 'silent' })
  ;({ default: StacksView } = await server.ssrLoadModule('/src/views/StacksView.vue'))
  ;({ api } = await server.ssrLoadModule('/src/api/client.ts'))
  ;({ messageApiInjectionKey: messageKey } = require('naive-ui/lib/message/src/context'))
})

after(async () => {
  await server?.close()
  restoreGlobals()
})

test('Stack 列表细分独立出口标签并支持按远端主机/独立节点/聚合测速筛选', async (t) => {
  const originalGet = api.GET
  t.after(() => { api.GET = originalGet })
  api.GET = async (path) => {
    if (path === '/api/stacks') {
      return {
        data: {
          stacks: [
            {
              id: 1, name: 'hk-edge', role: 'edge', enabled: true, desired_running: true, xray_enabled: true, mihomo_enabled: true,
              labels: [], members: [], inbounds: [], outbound: { type: 'mihomo', target: '' },
              upstreams: [{ name: 'hk', enabled: true, type: 'remote-host', remote_host: 'hk-host', user: 'alice', stack: '', inbound: '', protocol: 'vless', server: '1.1.1.1:443' }],
              providers: [], loopback: true,
            },
            {
              id: 2, name: 'raw-edge', role: 'edge', enabled: true, desired_running: true, xray_enabled: true, mihomo_enabled: true,
              labels: [], members: [], inbounds: [], outbound: { type: 'mihomo', target: '' },
              upstreams: [{ name: 'n1', enabled: true, type: 'raw', stack: '', inbound: '', protocol: 'vmess', server: '2.2.2.2:443' }],
              providers: [], loopback: true,
            },
            {
              id: 3, name: 'auto-1', role: 'auto', enabled: true, desired_running: true, xray_enabled: true, mihomo_enabled: true,
              labels: [], members: ['hk-edge', 'raw-edge'], inbounds: [], outbound: { type: 'mihomo', target: '' },
              upstreams: [{ name: 'hk-edge', enabled: true, type: 'xray-socks5', stack: 'hk-edge', inbound: 'relay' }],
              providers: [], loopback: true,
            },
          ],
        },
      }
    }
    return {}
  }

  const scope = effectScope()
  t.after(() => scope.stop())
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, { success() {}, warning() {}, error() {}, info() {} })
  const state = app.runWithContext(() => scope.run(() => StacksView.setup({}, { expose() {} })))

  await state.load()
  assert.equal(state.roleLabel(state.stacks.value[0]), 'edge · 远端主机')
  assert.equal(state.roleLabel(state.stacks.value[1]), 'edge · 独立节点')
  assert.equal(state.roleLabel(state.stacks.value[2]), 'auto · 聚合测速')

  state.quickFilter.value = 'remote-host'
  assert.deepEqual(state.shownStacks.value.map((s) => s.name), ['hk-edge'])
  state.quickFilter.value = 'raw'
  assert.deepEqual(state.shownStacks.value.map((s) => s.name), ['raw-edge'])
  state.quickFilter.value = 'auto'
  assert.deepEqual(state.shownStacks.value.map((s) => s.name), ['auto-1'])
  state.quickFilter.value = 'all'
  assert.equal(state.shownStacks.value.length, 3)
})
