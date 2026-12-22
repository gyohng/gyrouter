<template lang="pug">
.chips
  router-link.chip.big(
    v-for="m in isWhole ? models : models.slice(0, MOST)"
    :key="m.id"
    :to="{ path: '/models', query: { model: m.id } }"
  )
    span.ellipsis(:title="m.id") {{ m.id }}
  button.chip.big.off(
    v-if="!isWhole && models.length > MOST"
    type="button"
    @click="isWhole = true"
  )
    | {{ models.length - MOST }} more
</template>

<script setup lang="ts">
import { ref } from 'vue'
import type { Model } from '@/stores/config'

// The models something is used by, each a way to its own form.
defineProps<{ models: Model[] }>()

const MOST = 40,
  isWhole = ref(false)
</script>

<style lang="sass" scoped>
.chip
  max-width: 100%
</style>
