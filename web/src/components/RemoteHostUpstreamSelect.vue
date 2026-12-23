<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { NSelect, NText, type SelectGroupOption, type SelectOption } from 'naive-ui'
import { api, type Schemas } from '../api/client'

const props = defineProps<{
  remoteHost?: string
  user?: string
  profile?: string
  remoteClient?: string
  hostFeedback?: string
  accountFeedback?: string
}>()

const emit = defineEmits<{
  'update:remoteHost': [value: string]
  'update:user': [value: string]
  'update:profile': [value: string]
  'update:remoteClient': [value: string]
}>()

const hosts = ref<Schemas['RemoteHostView'][]>([])
const loading = ref(false)

onMounted(async () => {
  loading.value = true
  const { data } = await api.GET('/api/remote-hosts')
  loading.value = false
  hosts.value = data ?? []
})

const hostOptions = computed<SelectOption[]>(() =>
  hosts.value.map((host) => ({
    label: `${host.name} (${host.protocol.toUpperCase()} · ${host.server}:${host.port})`,
    value: host.name,
  })),
)

const selectedHost = computed(() => hosts.value.find((host) => host.name === props.remoteHost))

const accountOptions = computed<(SelectOption | SelectGroupOption)[]>(() => {
  const host = selectedHost.value
  if (!host) return []
  const groups: SelectGroupOption[] = []
  if (host.users?.length) {
    groups.push({
      type: 'group',
      label: '托管用户',
      key: 'users',
      children: host.users.map((ref) => {
        const prof = ref.profile || ''
        return {
          label: `${ref.user} / ${prof || 'default'}`,
          value: `u:${ref.user}\u0000${prof}`,
        }
      }),
    })
  }
  if (host.clients?.length) {
    groups.push({
      type: 'group',
      label: '独立客户端',
      key: 'clients',
      children: host.clients.map((c) => ({
        label: `[独立] ${c.email}${c.enabled ? '' : '（已禁用）'}`,
        value: `c:${c.email}`,
      })),
    })
  }
  return groups
})

const selectedAccount = computed<string | null>({
  get() {
    if (props.remoteClient) return `c:${props.remoteClient}`
    if (props.user) return `u:${props.user}\u0000${props.profile || ''}`
    return null
  },
  set(value) {
    if (!value) {
      emit('update:user', '')
      emit('update:profile', '')
      emit('update:remoteClient', '')
      return
    }
    if (value.startsWith('c:')) {
      emit('update:user', '')
      emit('update:profile', '')
      emit('update:remoteClient', value.slice(2))
      return
    }
    if (value.startsWith('u:')) {
      const [user, profile] = value.slice(2).split('\u0000')
      emit('update:remoteClient', '')
      emit('update:user', user ?? '')
      emit('update:profile', profile ?? '')
    }
  },
})

function onHostChange(name: string | null) {
  emit('update:remoteHost', name ?? '')
  emit('update:user', '')
  emit('update:profile', '')
  emit('update:remoteClient', '')
  const next = hosts.value.find((host) => host.name === name)
  if (!next) return
  if (next.users.length === 1 && next.clients.length === 0) {
    emit('update:user', next.users[0].user)
    emit('update:profile', next.users[0].profile ?? '')
  } else if (next.clients.length === 1 && next.users.length === 0) {
    emit('update:remoteClient', next.clients[0].email)
  }
}
</script>

<template>
  <div style="width: 100%; display: grid; gap: 8px">
    <NSelect
      :value="remoteHost || null"
      :options="hostOptions"
      :loading="loading"
      filterable
      clearable
      placeholder="选择远端主机"
      :status="hostFeedback ? 'error' : undefined"
      @update:value="onHostChange"
    />
    <NText v-if="hostFeedback" type="error" style="font-size: 12px">{{ hostFeedback }}</NText>

    <NSelect
      v-if="remoteHost"
      v-model:value="selectedAccount"
      :options="accountOptions"
      filterable
      clearable
      placeholder="选择连接凭据（托管用户或独立客户端）"
      :status="accountFeedback ? 'error' : undefined"
    />
    <NText v-if="accountFeedback" type="error" style="font-size: 12px">{{ accountFeedback }}</NText>
    <NText v-if="selectedHost && !selectedHost.users.length && !selectedHost.clients.length" type="warning" style="font-size: 12px">
      该远端主机尚未配置任何用户或独立客户端。
    </NText>
  </div>
</template>
