import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { createServer } from 'vite'

let server
let helpers

before(async () => {
  server = await createServer({ configFile: false, server: { middlewareMode: true }, logLevel: 'silent' })
  helpers = await server.ssrLoadModule('/src/views/templates/policyHelpers.ts')
})
after(async () => { await server?.close() })

const sampleManifest = {
  format: 'premium',
  supports_rule_providers: true,
  supports_extra_proxies: true,
  default_header: 'port: 7890\n',
  default_test_url: 'http://www.gstatic.com/generate_204',
  default_rule_set_base_url: 'https://pub-dd72fbc6e3904a7faf46f1599a3a4f6c.r2.dev',
  default_final_target: 'FinalList',
  default_region_groups: { enabled: true, url: 'http://www.gstatic.com/generate_204', interval: 120, tolerance: 200 },
  extra_proxies: [
    { id: 'ts', name: 'ts', type: 'tailscale', default_enabled: false, options: { 'auth-key': 'tskey-auth-xxx' } },
  ],
  proxy_groups: [
    { name: 'ProxyList', type: 'select', proxies: ['AutoGroup', 'DIRECT'], default_enabled: true },
    { name: 'LAN10_1_1', type: 'select', proxies: ['ts', 'DIRECT'], default_enabled: false },
  ],
  group_order: ['ProxyList', '@region_groups', 'LAN10_1_1'],
  rule_providers: [
    {
      name: 'ClaudeRules',
      behavior: 'classical',
      type: 'http',
      url: 'https://pub-dd72fbc6e3904a7faf46f1599a3a4f6c.r2.dev/clash/claude.yaml',
      path: './rules/claude.yaml',
      interval: 86400,
    },
  ],
  rules: [
    { id: 'lan_10_1_1', label: '内网', rule: 'IP-CIDR,10.1.1.0/24,LAN10_1_1,no-resolve', target: 'LAN10_1_1', default_enabled: false },
    { id: 'ruleset_claude', label: 'claude', rule: 'RULE-SET,ClaudeRules,Claude', target: 'Claude', default_enabled: true },
  ],
}

test('静态代理、代理组与规则的开关与前缀替换正确合并', () => {
  const policy = helpers.emptyFormatPolicy()
  assert.equal(helpers.isPolicyEmpty(policy), true)

  helpers.toggleExtraProxy(sampleManifest, policy, 'ts', true)
  helpers.toggleProxyGroup(sampleManifest, policy, 'LAN10_1_1', true)
  helpers.toggleRule(sampleManifest, policy, 'lan_10_1_1', true)
  policy.rule_set_base_url = 'https://mirror.example.com/ruleset/'

  assert.equal(helpers.isPolicyEmpty(policy), false)

  const extras = helpers.resolveExtraProxies(sampleManifest, policy)
  assert.equal(extras[0].enabled, true)

  const groups = helpers.resolveProxyGroups(sampleManifest, policy)
  assert.equal(groups.find((g) => g.key === 'LAN10_1_1').enabled, true)
  assert.equal(groups.find((g) => g.key === '@region_groups').isRegionSlot, true)

  const providers = helpers.resolveRuleProviders(sampleManifest, policy)
  assert.equal(providers[0].spec.url, 'https://mirror.example.com/ruleset/clash/claude.yaml')

  const rules = helpers.resolveRules(sampleManifest, policy)
  assert.equal(rules.find((r) => r.id === 'lan_10_1_1').enabled, true)
  assert.equal(rules.find((r) => r.id === 'lan_10_1_1').target, 'LAN10_1_1')
})

test('extractRuleTarget 正确处理带括号的复合规则与尾随标志', () => {
  assert.equal(helpers.extractRuleTarget('IP-CIDR,10.1.1.0/24,LAN10_1_1,no-resolve'), 'LAN10_1_1')
  assert.equal(helpers.extractRuleTarget('RULE-SET,https://a/b.list,China,extended-matching'), 'China')
  assert.equal(helpers.extractRuleTarget('AND,((DOMAIN,a.com),(DOMAIN,b.com)),ProxyList'), 'ProxyList')
})

test('统一注释字段在 resolveExtraProxies/Groups/Providers/Rules 与 region_groups 中正确合并', () => {
  const policy = helpers.emptyFormatPolicy()
  policy.region_groups = { comment: '地区自动测速' }
  policy.extra_proxy_overrides = [{ id: 'ts', name: 'ts', type: 'tailscale', comment: 'Tailscale 说明' }]
  policy.group_overrides = [{ name: 'ProxyList', type: 'select', proxies: ['AutoGroup'], comment: '主力代理组' }]
  policy.rule_provider_overrides = [{ name: 'ClaudeRules', comment: 'Claude 规则集' }]
  policy.rule_overrides = [{ id: 'ruleset_claude', comment: 'Claude 规则' }]

  assert.equal(helpers.isPolicyEmpty(policy), false)

  const extras = helpers.resolveExtraProxies(sampleManifest, policy)
  assert.equal(extras[0].spec.comment, 'Tailscale 说明')

  const groups = helpers.resolveProxyGroups(sampleManifest, policy)
  assert.equal(groups.find((g) => g.key === 'ProxyList').spec.comment, '主力代理组')
  assert.equal(groups.find((g) => g.key === '@region_groups').spec.comment, '地区自动测速')

  const providers = helpers.resolveRuleProviders(sampleManifest, policy)
  assert.equal(providers[0].spec.comment, 'Claude 规则集')

  const rules = helpers.resolveRules(sampleManifest, policy)
  assert.equal(rules.find((r) => r.id === 'ruleset_claude').comment, 'Claude 规则')
})

test('置顶/置底/插入下方与自动生成 _COPY 名称行为正确', () => {
  assert.deepEqual(helpers.moveArrayItemTo(['a', 'b', 'c', 'd'], 2, 0), ['c', 'a', 'b', 'd'])
  assert.deepEqual(helpers.moveArrayItemTo(['a', 'b', 'c', 'd'], 1, 3), ['a', 'c', 'd', 'b'])
  assert.deepEqual(helpers.insertAfterInOrder(['a', 'b', 'c'], 'b', 'b_COPY'), ['a', 'b', 'b_COPY', 'c'])
  assert.equal(helpers.makeCopyName('Claude', ['Claude', 'ProxyList']), 'Claude_COPY')
  assert.equal(helpers.makeCopyName('Claude', ['Claude', 'Claude_COPY']), 'Claude_COPY_2')
})
