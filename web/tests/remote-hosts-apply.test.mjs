import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { after, before, test } from 'node:test'
import { setImmediate } from 'node:timers/promises'
import { createSSRApp, effectScope, ssrContextKey } from 'vue'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'

const require = createRequire(import.meta.url)
let server
let RemoteHostsView
let api
let taskCenter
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
  ;({ default: RemoteHostsView } = await server.ssrLoadModule('/src/views/RemoteHostsView.vue'))
  ;({ api } = await server.ssrLoadModule('/src/api/client.ts'))
  ;({ taskCenter } = await server.ssrLoadModule('/src/tasks.ts'))
  ;({ messageApiInjectionKey: messageKey } = require('naive-ui/lib/message/src/context'))
})

after(async () => {
  await server?.close()
  restoreGlobals()
})

test('点击应用后追踪后台任务，任务完成时静默刷新列表以停止按钮转圈', async (t) => {
  const originalGet = api.GET
  const originalPost = api.POST
  const originalTrack = taskCenter.track
  const listeners = new Set()
  const originalOnFinished = taskCenter.onFinished
  t.after(() => {
    api.GET = originalGet
    api.POST = originalPost
    taskCenter.track = originalTrack
    taskCenter.onFinished = originalOnFinished
  })

  let applying = true
  const tracked = []
  api.GET = async (path) => {
    if (path === '/api/ssh/identity') return { data: { configured: true, public_key: 'ssh-ed25519 AAAA' } }
    if (path === '/api/remote-hosts') {
      return {
        data: [{
          id: 7, name: 'hk', enabled: true, applying, pending: applying,
          ssh_host: '198.51.100.1', ssh_port: 22, ssh_user: 'root',
          host_key_algorithm: 'ssh-ed25519', host_key_fingerprint: 'SHA256:x',
          protocol: 'vless', server: '198.51.100.1', port: 443, api_port: 18080,
          users: [], clients: [], last_apply_at: '2026-12-24T00:00:00Z', last_apply_error: '',
          last_inspect_at: '0001-01-01T00:00:00Z', last_inspect_error: '',
        }],
      }
    }
    if (path === '/api/users') return { data: { users: [] } }
    return {}
  }
  api.POST = async (path) => {
    if (path === '/api/remote-hosts/{id}/apply') return { data: { task_id: 42 } }
    return {}
  }
  taskCenter.onFinished = (fn) => {
    listeners.add(fn)
    return () => listeners.delete(fn)
  }
  taskCenter.track = async (id) => {
    tracked.push(id)
    return { id, source: 'task', kind: 'remote-host-apply', status: 'running' }
  }

  const scope = effectScope()
  t.after(() => scope.stop())
  const app = createSSRApp({ render: () => null })
  app.provide(ssrContextKey, {})
  app.provide(messageKey, { success() {}, warning() {}, error() {}, info() {} })
  const state = app.runWithContext(() => scope.run(() => RemoteHostsView.setup({}, { expose() {} })))

  await state.load()
  await state.applyHost(state.hosts.value[0])
  assert.deepEqual(tracked, [42])
  assert.equal(state.hosts.value[0].applying, true)

  applying = false
  for (const fn of listeners) {
    fn({ id: 42, source: 'task', kind: 'remote-host-apply', status: 'succeeded' })
  }
  await setImmediate()
  assert.equal(state.hosts.value[0].applying, false)
})
