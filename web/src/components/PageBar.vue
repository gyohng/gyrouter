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

// open is what of the page's is being looked at.
const props = defineProps<{ title: string; open?: string }>()

// What has failed is seen with another tab in front, and one tab is told from another.
watchEffect(() => {
  const n = failures.value
  const parts = [n && `✕ ${n} failed`, props.open, props.title, 'gyrouter']
  document.title = parts.filter(Boolean).join(' · ')
})
</script>

<style lang="sass" scoped>
.menu
  display: none

@media (max-width: 760px), (max-height: 480px)
  .menu
    display: inline-flex
    margin-right: -8px

  .wordmark, .wordmark + .dim
    display: none
</style>
