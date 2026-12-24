<template lang="pug">
FindMenu(
  :choices="choices"
  placeholder="Find a credential or a model"
  @pick="$emit('pick', $event.target)"
)
</template>

<script setup lang="ts">
import { computed } from 'vue'
import FindMenu from '@/components/FindMenu.vue'
import { aliases, credentialOf, credentialsByName, isPeer, modelsByName } from '@/stores/config'
import type { Credential, Target } from '@/stores/config'
import { accountHealth, spentNote } from '@/stores/quota'
import { modelHealth } from '@/stores/state'

// What a model can be given as a target: a credential, or a model other than itself. The other
// accounts of a provider it has already are what it most likely falls back on.
const props = defineProps<{ self: string; targets?: Target[] }>()
defineEmits<{ pick: [target: Partial<Target>] }>()

const choices = computed(() => {
  const used = props.targets?.map(t => credentialOf(t.credential)) ?? []
  const isNear = (c: Credential) => !used.includes(c) && used.some(u => u && isPeer(c, u))

  const near = credentialsByName.value.filter(isNear),
    rest = credentialsByName.value.filter(c => !near.includes(c))

  const credentials = [...near, ...rest].map(c => ({
    kind: near.includes(c) ? 'Same provider' : 'Credentials',
    name: c.name,
    words: c.command || c.baseURL,
    state: accountHealth(c.id).state,
    note: spentNote(c.id),
    target: { credential: c.id, model: '' } as Partial<Target>,
  }))

  const others = modelsByName.value.filter(m => m.id !== props.self)
  const models = others.map(m => ({
    kind: 'Models',
    name: m.id,
    words: aliases(m),
    state: modelHealth(m).state,
    target: { use: m.id } as Partial<Target>,
  }))

  return [...credentials, ...models]
})
</script>
