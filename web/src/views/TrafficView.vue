<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NEmpty, NSpace, NTab, NTabs } from 'naive-ui'
import { api } from '../api/client'
import { loadTimezone } from '../composables/useTrafficTrend'
import StatsPanel from './traffic/StatsPanel.vue'
import RankingPanel from './traffic/RankingPanel.vue'
import AccessPanel from './traffic/AccessPanel.vue'

type Tab = 'user' | 'stack' | 'remote_host' | 'ranking' | 'access'
const route = useRoute()
const router = useRouter()
const tabs: Tab[] = ['user', 'stack', 'remote_host', 'ranking', 'access']
const tab = ref<Tab>(tabs.includes(route.query.tab as Tab) ? (route.query.tab as Tab) : 'user')
// 已在本页时从全局搜索打开另一个标签页。
watch(() => route.query.tab, (value) => { if (route.name === 'traffic') tab.value = tabs.includes(value as Tab) ? (value as Tab) : 'user' })
watch(tab, (next) => {
  void router.replace({ query: { ...route.query, tab: next === 'user' ? undefined : next } })
})

const timezone = ref('')
const userOptions = ref<{ label: string; value: number }[]>([])
const stackOptions = ref<{ label: string; value: number }[]>([])
const hostOptions = ref<{ label: string; value: number }[]>([])
onMounted(async () => {
  const [zone, { data: stacks }, { data: users }, { data: hosts }] = await Promise.all([
    loadTimezone(),
    api.GET('/api/stacks'),
    api.GET('/api/users'),
    api.GET('/api/remote-hosts'),
  ])
  stackOptions.value = (stacks?.stacks ?? []).map((stack) => ({ label: stack.role === 'auto' ? `${stack.name}（auto）` : stack.name, value: stack.id }))
  userOptions.value = (users?.users ?? []).map((user) => ({ label: user.remark ? `${user.name}（${user.remark}）` : user.name, value: user.id! }))
  hostOptions.value = (hosts ?? []).filter((h) => h.id).map((h) => ({ label: `${h.name} (${h.protocol.toUpperCase()})`, value: h.id! }))
  timezone.value = zone
})
</script>

<template>
  <NSpace vertical :size="16">
    <NTabs v-model:value="tab" type="line" animated>
      <NTab name="user" tab="按用户" />
      <NTab name="stack" tab="按 Stack" />
      <NTab name="remote_host" tab="按远端主机" />
      <NTab name="ranking" tab="排行" />
      <NTab name="access" tab="访问域名" />
    </NTabs>
    <template v-if="timezone">
      <RankingPanel v-if="tab === 'ranking'" :timezone="timezone" :stack-options="stackOptions" />
      <AccessPanel v-else-if="tab === 'access'" :timezone="timezone" />
      <StatsPanel v-else :key="tab" :view="tab" :timezone="timezone" :user-options="userOptions" :stack-options="stackOptions" :host-options="hostOptions" />
    </template>
    <NEmpty v-else description="正在加载" />
  </NSpace>
</template>
