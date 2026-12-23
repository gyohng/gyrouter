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
import { credentialsByName, modelsByName, type Target } from '@/stores/config'
import { spentOf } from '@/stores/quota'
import { credentialHealth, modelHealth } from '@/stores/state'

// What a model can be given as a target: a credential, or a model other than itself.
const props = defineProps<{ self: string }>()
defineEmits<{ pick: [target: Partial<Target>] }>()

const choices = computed(() => {
  const credentials = credentialsByName.value.map(c => ({
    kind: 'Credentials',
    name: c.name,
    state: credentialHealth(c.id).state,
    note: spentOf(c.id) && 'limit spent',
    target: { credential: c.id, model: '' } as Partial<Target>,
  }))

  const others = modelsByName.value.filter(m => m.id !== props.self)
  const models = others.map(m => ({
    kind: 'Models',
    name: m.id,
    state: modelHealth(m).state,
    target: { use: m.id } as Partial<Target>,
  }))

  return [...credentials, ...models]
})
</script>
