import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { after, before, test } from 'node:test'
import { createSSRApp, effectScope, ssrContextKey } from 'vue'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'

const require = createRequire(import.meta.url)
let server
let StandaloneNodesPanel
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
  ;({ default: StandaloneNodesPanel } = await server.ssrLoadModule('/src/views/upstream/StandaloneNodesPanel.vue'))
  ;({ api } = await server.ssrLoadModule('/src/api/client.ts'))
  ;({ messageApiInjectionKey: messageKey } = require('naive-ui/lib/message/src/context'))
})

after(async () => {
  await server?.close()
  restoreGlobals()
})

function setup(t) {
  const scope = effectScope()
  t.after(() => scope.stop())
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, { warning() {}, error() {}, success() {}, info() {} })
  return app.runWithContext(() => scope.run(() => StandaloneNodesPanel.setup({}, { emit() {}, expose() {} })))
}

test('独立节点面板支持表单、其他协议 YAML 切换及创建保存', async (t) => {
  const originalPost = api.POST
  const originalGet = api.GET
  t.after(() => {
    api.POST = originalPost
    api.GET = originalGet
  })
  let created = null
  api.POST = async (_path, init) => {
    created = init?.body
    return { data: { id: 1, ...created, referenced_by: [] } }
  }
  api.GET = async () => ({ data: [{ id: 1, ...created, referenced_by: [] }] })

  const state = setup(t)
  state.open()
  assert.equal(state.editorTab.value, 'form')
  assert.equal(state.protocol.value, 'vmess')

  state.editing.value.name = 'hk-vless'
  state.protocol.value = 'other'
  assert.equal(state.editorTab.value, 'yaml')
  assert.equal(state.editing.value.config.type, '')

  state.editing.value.config = { type: 'vless', server: 'hk.example.com', port: 443, uuid: '11111111-1111-4111-8111-111111111111' }
  await state.save()
  assert.equal(created.name, 'hk-vless')
  assert.equal(created.config.type, 'vless')
  assert.equal(state.editing.value, null)
  assert.equal(state.nodes.value.length, 1)
})

test('读取明文凭据后替换编辑中的遮蔽配置并更新 YAML 文本', async (t) => {
  const originalGet = api.GET
  t.after(() => { api.GET = originalGet })
  api.GET = async () => ({
    data: [{ id: 2, name: 'ss-node', config: { type: 'shadowsocks', server: '1.2.3.4', port: 8388, cipher: 'aes-256-gcm', password: 'real-secret-password' }, referenced_by: ['edge1'] }],
  })

  const state = setup(t)
  state.open({ id: 2, name: 'ss-node', config: { type: 'shadowsocks', server: '1.2.3.4', port: 8388, cipher: 'aes-256-gcm', password: '••••••' }, referenced_by: ['edge1'] })
  assert.equal(state.hasMaskedValues.value, true)
  await state.reveal()
  assert.equal(state.hasMaskedValues.value, false)
  assert.equal(state.editing.value.config.password, 'real-secret-password')
  assert.match(state.yamlText.value, /real-secret-password/)
})
