<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NTabPane, NTabs } from 'naive-ui'
import { api } from '../api/client'
import StandaloneNodesPanel from './upstream/StandaloneNodesPanel.vue'
import GlobalProvidersPanel from './upstream/GlobalProvidersPanel.vue'

/** 供各 Stack Mihomo 上游引用的全局节点资源：单条独立节点与动态订阅来源。 */
const route = useRoute()
const router = useRouter()
type Tab = 'standalone' | 'providers'
const tab = ref<Tab>(route.query.tab === 'providers' ? 'providers' : 'standalone')
watch(() => route.query.tab, (value) => {
  if (route.name === 'upstream-nodes') tab.value = value === 'providers' ? 'providers' : 'standalone'
})
watch(tab, (name) => {
  if (route.query.tab !== name) {
    void router.replace({ query: { ...route.query, tab: name === 'standalone' ? undefined : name } })
  }
})

const standaloneCount = ref<number | null>(null)
const providerCount = ref<number | null>(null)

onMounted(async () => {
  const [nodes, providers] = await Promise.all([api.GET('/api/standalone-nodes'), api.GET('/api/providers')])
  if (standaloneCount.value === null) standaloneCount.value = nodes.data?.length ?? null
  if (providerCount.value === null) providerCount.value = providers.data?.length ?? null
})
const label = (text: string, count: number | null) => (count === null ? text : `${text} ${count}`)
</script>

<template>
  <NTabs v-model:value="tab" type="line" class="upstream-tabs">
    <NTabPane name="standalone" :tab="label('独立节点', standaloneCount)" display-directive="show:lazy">
      <StandaloneNodesPanel @count="(value: number) => (standaloneCount = value)" />
    </NTabPane>
    <NTabPane name="providers" :tab="label('订阅来源', providerCount)" display-directive="show:lazy">
      <GlobalProvidersPanel @count="(value: number) => (providerCount = value)" />
    </NTabPane>
  </NTabs>
</template>

<style scoped>
.upstream-tabs > :deep(.n-tabs-nav) { margin-bottom: 4px; }
</style>
