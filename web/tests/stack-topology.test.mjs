import assert from 'node:assert/strict'
import { before, after, test } from 'node:test'
import { createServer } from 'vite'

let server
let stackTopology
let stackFlow
let edgeExitMeta
before(async () => {
  server = await createServer({ configFile: false, server: { middlewareMode: true }, logLevel: 'silent' })
  ;({ stackTopology, stackFlow, edgeExitMeta } = await server.ssrLoadModule('/src/util/flow.ts'))
})
after(async () => { await server?.close() })

let nextId = 1
function stack(name, options = {}) {
  return {
    id: nextId++, name, role: 'edge', enabled: true, xray_enabled: true, mihomo_enabled: true, members: [],
    outbound: { type: 'mihomo', target: '' }, upstreams: [],
    inbounds: [{ name: 'main', protocol: 'vmess', port: 10000, sub: true }],
    ...options,
  }
}
const raw = (name) => ({ type: 'raw', name, protocol: 'vmess', stack: '', inbound: '' })
const relay = (target) => ({ type: 'xray-socks5', name: target, protocol: 'socks5', stack: target, inbound: 'relay' })

test('没有 stack 时不画图', () => {
  assert.deepEqual(stackTopology([]), { nodes: [], edges: [], columns: [] })
})

test('按类别汇总节点，箭头标出走这条路的 stack 数量', () => {
  const hk = stack('hk', { upstreams: [raw('a'), raw('b')] })
  const jp = stack('jp', { upstreams: [raw('c')] })
  const direct = stack('plain', { outbound: { type: 'direct', target: '' }, inbounds: [] })
  const ext = stack('ext', { outbound: { type: 'socks', target: '1.2.3.4:1080' }, enabled: false })
  const auto = stack('auto1', { role: 'auto', members: ['hk', 'jp'], upstreams: [relay('hk'), relay('jp')] })
  const graph = stackTopology([hk, jp, direct, ext, auto])

  assert.deepEqual(graph.columns, ['客户端', '聚合 Stack', '独立出口 Stack', '出口', '互联网'])
  assert.deepEqual(graph.nodes.map((node) => node.id), ['client', 'auto', 'edge', 'upstream', 'external', 'direct', 'internet'])
  const node = (id) => graph.nodes.find((item) => item.id === id)
  assert.equal(node('edge').subtitle, '4 个 Stack（1 个停用）')
  assert.deepEqual(node('edge').filter.stackIds, [hk.id, jp.id, direct.id, ext.id])
  assert.deepEqual(node('upstream').lines, ['3 个独立节点'])
  assert.deepEqual(node('external').lines, ['SOCKS 1.2.3.4:1080'])
  assert.deepEqual(node('client').filter.stackIds, [hk.id, jp.id, ext.id, auto.id])
  assert.match(node('upstream').hint, /包含：hk、jp/)

  const edge = (from, to) => graph.edges.find((item) => item.from === from && item.to === to)
  assert.equal(edge('client', 'edge').label, '3 个 Stack')
  assert.equal(edge('client', 'auto').label, '1 个 Stack')
  assert.equal(edge('auto', 'edge').label, '引用 2 个')
  assert.equal(edge('edge', 'upstream').label, '2 个 Stack')
  assert.equal(edge('edge', 'direct').label, '1 个 Stack')
  // 聚合 stack 只经成员转发，自己没有出口。
  assert.equal(graph.edges.some((item) => item.from === 'auto' && item.to !== 'edge'), false)
  assert.equal(graph.summary, '从 4 个订阅入站进入 → 经过 4 个独立出口 Stack、1 个聚合测速 Stack → 从上游节点（2）、外部代理（1）、本机直连（1）出去')
})

test('没有聚合 stack 时省去聚合列；只经其他 stack 转发的 stack 不单独出口', () => {
  const exit = stack('exit', { upstreams: [raw('a')] })
  const chained = stack('chain', { upstreams: [relay('exit')] })
  const empty = stack('empty')
  const graph = stackTopology([exit, chained, empty])
  assert.deepEqual(graph.columns, ['客户端', 'Stack', '出口', '互联网'])
  const node = (id) => graph.nodes.find((item) => item.id === id)
  assert.deepEqual(node('edge').lines, ['其中 1 个经其他 Stack 转发'])
  assert.deepEqual(node('upstream').filter.stackIds, [exit.id])
  // 没有任何上游的 stack 只剩 DIRECT。
  assert.deepEqual(node('direct').filter.stackIds, [empty.id])
})


test('仅使用订阅来源的 Stack 显示动态上游出口，代理组流向包含订阅引用', () => {
  const summary = stack('provider-only', { providers: ['airport'] })
  const topology = stackTopology([summary])
  assert.equal(topology.nodes.some((node) => node.id === 'direct'), false)
  assert.deepEqual(topology.nodes.find((node) => node.id === 'upstream').lines, ['1 个订阅来源（动态节点）'])
  const detail = {
    name: summary.name,
    xray: { enabled: true, inbounds: [], outbound: { type: 'mihomo' } },
    mihomo: {
      enabled: true, mode: 'Rule', socks: { name: 'socks', listen: '127.0.0.1', port: 1080, auth: 'none', accounts: [] },
      http: { enabled: false }, rules: { final: 'AllProxy', extra: [] }, upstreams: [],
      groups: [{ name: 'AllProxy', type: 'select', proxies: [], use: ['airport'] }],
      providers: [{ name: 'airport', fetch_mode: 'direct' }],
      provider_refs: ['airport'],
    },
  }
  const flow = stackFlow(detail, [summary])
  assert.equal(flow.nodes.find((node) => node.id === 'provider:airport').dim, false)
  assert.ok(flow.edges.some((edge) => edge.from === 'group:AllProxy' && edge.to === 'provider:airport'))
  assert.ok(flow.edges.some((edge) => edge.from === 'provider:airport' && edge.to === 'internet'))
})

test('全局独立节点类型 node 和 provider_refs 在详细流向与列表元信息中正确渲染', () => {
  const s = stack('node-edge', {
    upstreams: [{ type: 'node', name: 'up-hk', node: 'hk-standalone', protocol: 'vmess', server: '1.2.3.4:443', stack: '', inbound: '' }],
    providers: ['airport'],
  })
  const meta = edgeExitMeta(s)
  assert.equal(meta.hasRaw, true)
  assert.equal(meta.kind, 'mixed')
  const detail = {
    name: s.name,
    xray: { enabled: true, inbounds: [], outbound: { type: 'mihomo' } },
    mihomo: {
      enabled: true, mode: 'Rule', socks: { name: 'socks', listen: '127.0.0.1', port: 1080, auth: 'none', accounts: [] },
      http: { enabled: false }, rules: { final: 'AllProxy', extra: [] },
      upstreams: [{ name: 'up-hk', enabled: true, type: 'node', node: 'hk-standalone', stack: '', inbound: '' }],
      groups: [{ name: 'AllProxy', type: 'select', proxies: ['up-hk'], use: ['airport'] }],
      provider_refs: ['airport'],
    },
  }
  const flow = stackFlow(detail, [s])
  const upNode = flow.nodes.find((item) => item.id === 'up:up-hk')
  assert.equal(upNode.subtitle, '独立节点')
  assert.deepEqual(upNode.lines, ['hk-standalone'])
  assert.equal(flow.nodes.find((item) => item.id === 'provider:airport').dim, false)
})

test('停用的上游节点不计入拓扑出口也不在详细流向中连线', () => {
  const hk = stack('hk', { upstreams: [{ ...raw('a'), enabled: true }, { ...raw('b'), enabled: false }] })
  const jp = stack('jp', { upstreams: [{ ...raw('c'), enabled: false }] })
  const topology = stackTopology([hk, jp])
  const node = (id) => topology.nodes.find((item) => item.id === id)
  assert.deepEqual(node('upstream').lines, ['1 个独立节点'])
  assert.deepEqual(node('upstream').filter.stackIds, [hk.id])
  assert.deepEqual(node('direct').filter.stackIds, [jp.id])

  const detail = {
    name: 'hk',
    xray: { enabled: true, inbounds: [], outbound: { type: 'mihomo' } },
    mihomo: {
      enabled: true, mode: 'Rule', socks: { name: 'socks', listen: '127.0.0.1', port: 1080, auth: 'none', accounts: [] },
      http: { enabled: false }, rules: { final: 'AllProxy', extra: [] },
      upstreams: [
        { name: 'a', enabled: true, type: 'raw', config: { type: 'vmess', server: 'a.example.com', port: 443 } },
        { name: 'b', enabled: false, type: 'raw', config: { type: 'vmess', server: 'b.example.com', port: 443 } },
      ],
      groups: [{ name: 'AllProxy', type: 'select', proxies: ['b', 'a', 'DIRECT'] }],
    },
  }
  const flow = stackFlow(detail, [hk, jp])
  const disabledNode = flow.nodes.find((item) => item.id === 'up:b')
  assert.equal(disabledNode.dim, true)
  assert.equal(disabledNode.badge, '已停用')
  assert.equal(flow.edges.some((edge) => edge.to === 'up:b' || edge.from === 'up:b'), false)
  const groupNode = flow.nodes.find((item) => item.id === 'group:AllProxy')
  assert.deepEqual(groupNode.lines, ['★ a', '· DIRECT'])
})

test('通用引用沿其他 stack 转发，详情图显示引用的来源和去向', () => {
  const target = stack('vmess-exit', { upstreams: [raw('remote')] })
  const reference = { name: 'internal-vmess', type: 'xray-inbound', stack: target.name, inbound: 'main', user: 'alice', profile: 'mobile', enabled: true }
  const auto = stack('auto', { role: 'auto', upstreams: [reference] })
  const topology = stackTopology([target, auto])
  assert.equal(topology.edges.some((edge) => edge.from === 'auto' && edge.to === 'edge'), true)
  assert.equal(topology.edges.some((edge) => edge.from === 'auto' && edge.to === 'direct'), false)
  const detail = {
    name: auto.name,
    xray: { enabled: true, inbounds: [], outbound: { type: 'mihomo' } },
    mihomo: {
      enabled: true, mode: 'Rule', socks: { name: 'socks', listen: '127.0.0.1', port: 1080, auth: 'none', accounts: [] },
      http: { enabled: false }, rules: { final: 'AllProxy', extra: [] }, upstreams: [reference],
      groups: [{ name: 'AllProxy', type: 'select', proxies: [reference.name] }],
    },
  }
  const flow = stackFlow(detail, [target, auto])
  assert.equal(flow.nodes.find((node) => node.id === 'up:internal-vmess').stackId, target.id)
  assert.equal(flow.nodes.find((node) => node.id === 'up:internal-vmess').tone, 'stack')
  detail.name = target.name
  detail.xray.inbounds = [{ name: 'main', protocol: 'vmess', users: [{ user: 'alice', profile: 'mobile' }], sub: false }]
  detail.mihomo.enabled = false
  const targetFlow = stackFlow(detail, [target, auto])
  assert.ok(targetFlow.nodes.some((node) => node.id === 'ref:auto'))
  assert.ok(targetFlow.edges.some((edge) => edge.from === 'ref:auto' && edge.to === 'in:main'))
})

test('远端主机出口与混合出口识别，并在拓扑图和详情流向中展示远端主机节点', () => {
  const remoteOnly = stack('rh-only', {
    upstreams: [{ type: 'remote-host', name: 'hk-node', remote_host: 'hk', user: 'alice', enabled: true }],
  })
  const rawOnly = stack('raw-only', { upstreams: [raw('a')] })
  const mixed = stack('mixed', {
    upstreams: [
      { type: 'remote-host', name: 'jp-node', remote_host: 'jp', remote_client: 'guest', enabled: true },
      raw('b'),
    ],
  })
  assert.equal(edgeExitMeta(remoteOnly).label, 'edge · 远端主机')
  assert.deepEqual(edgeExitMeta(remoteOnly).remoteHosts, ['hk'])
  assert.equal(edgeExitMeta(rawOnly).label, 'edge · 独立节点')
  assert.equal(edgeExitMeta(mixed).label, 'edge · 混合出口')

  const graph = stackTopology([remoteOnly, rawOnly, mixed])
  const node = (id) => graph.nodes.find((item) => item.id === id)
  assert.equal(node('remote-host').title, '远端主机')
  assert.deepEqual(node('remote-host').lines, ['2 个远端主机节点', 'hk', 'jp'])
  assert.deepEqual(node('remote-host').filter.stackIds, [remoteOnly.id, mixed.id])
  assert.deepEqual(node('upstream').filter.stackIds, [rawOnly.id, mixed.id])

  const flow = stackFlow({
    name: remoteOnly.name,
    xray: { enabled: true, inbounds: [], outbound: { type: 'mihomo' } },
    mihomo: {
      enabled: true, mode: 'Rule',
      socks: { name: 'socks', listen: '127.0.0.1', port: 1080, auth: 'none', accounts: [] },
      http: { enabled: false },
      rules: { final: 'AllProxy', extra: [] },
      upstreams: [{ name: 'hk-node', enabled: true, type: 'remote-host', remote_host: 'hk', user: 'alice', profile: '' }],
      groups: [{ name: 'AllProxy', type: 'select', proxies: ['hk-node'] }],
    },
  }, [remoteOnly])
  const upNode = flow.nodes.find((item) => item.id === 'up:hk-node')
  assert.equal(upNode.subtitle, '远端主机')
  assert.deepEqual(upNode.lines, ['hk', 'alice / default'])
})
