<template lang="pug">
header.bar
  q-btn.icon.menu(flat :icon="symOutlinedMenu" aria-label="Menu" @click="shell.drawer = true")
  .crumb
    span.wordmark gyrouter
    span.dim /
    h1 {{ title }}
  slot
</template>

<script setup lang="ts">
import { watchEffect } from 'vue'
import { symOutlinedMenu } from '@quasar/extras/material-symbols-outlined'
import { shell } from '@/stores/session'
import { failures } from '@/stores/state'

const props = defineProps<{ title: string }>()

// What has failed is seen with another tab in front.
watchEffect(() => {
  const n = failures.value
  document.title = `${n ? `✕ ${n} failed · ` : ''}${props.title} · gyrouter`
})
</script>

<style lang="sass" scoped>
.menu
  display: none

@media (max-width: 760px)
  .menu
    display: inline-flex
    margin-right: -8px

  .wordmark, .wordmark + .dim
    display: none
</style>
