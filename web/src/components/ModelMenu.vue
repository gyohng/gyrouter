<template lang="pug">
FindMenu(:choices="choices" placeholder="Find a model" @pick="$emit('pick', $event.name)")
</template>

<script setup lang="ts">
import { computed } from 'vue'
import FindMenu from '@/components/FindMenu.vue'
import { chats } from '@/stores/chat'
import { aliases, type Model } from '@/stores/config'
import { modelHealth } from '@/stores/state'

// A menu of models to pick one from, to be put in the button that opens it.
const props = defineProps<{ models: Model[] }>()
defineEmits<{ pick: [id: string] }>()

// Of many, the few the last chats were with come first.
const lately = computed(() => {
  if (props.models.length <= 12) return []

  const known = new Map(props.models.map(m => [m.id, m])),
    used = new Set(chats.list.map(c => c.model))
  return [...used].flatMap(id => known.get(id) ?? []).slice(0, 4)
})

const choices = computed(() => {
  const others = props.models.filter(m => !lately.value.includes(m))
  const of = (models: Model[], kind = '') =>
    models.map(m => ({ kind, name: m.id, words: aliases(m), state: modelHealth(m).state }))

  return lately.value.length ? [...of(lately.value, 'Lately'), ...of(others, 'Others')] : of(others)
})
</script>
