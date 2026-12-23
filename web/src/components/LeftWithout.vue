<template lang="pug">
.hint(v-if="models.length")
  template(v-for="(m, i) in named" :key="m.id")
    | {{ i ? ', ' : '' }}
    router-link(:to="{ path: '/models', query: { model: m.id } }") {{ m.id }}
  |
  | {{ rest }} no target that works
  template(v-if="models.length === 1")
    | .
    |
    router-link(:to="{ path: '/models', query: { model: models[0].id, fallback: null } }") Add one
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { Model } from '@/stores/config'

// The models nobody answers for, each a click from being given another target.
const props = defineProps<{ models: Model[] }>()

const named = computed(() => props.models.slice(0, 2))

const rest = computed(() => {
  const more = props.models.length - named.value.length
  if (more) return `and ${more} more have`

  return props.models.length > 1 ? 'have' : 'has'
})
</script>

<style lang="sass" scoped>
a
  text-decoration: underline
  text-underline-offset: 2px
</style>
