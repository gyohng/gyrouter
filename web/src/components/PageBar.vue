<template lang="pug">
header.bar
  q-btn.icon.menu(
    flat
    :icon="symOutlinedMenu"
    :aria-label="failures || down.length ? `Menu, ${troubled}` : 'Menu'"
    @click="shell.drawer = true"
  )
    i.trouble(v-if="failures || down.length")
  .crumb
    span.wordmark gyrouter
    span.dim /
    h1 {{ title }}
    span.chip.offline(
      v-if="!state.live"
      role="status"
      title="Not up to date until gyrouter answers"
    )
      | Offline
  slot
</template>

<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import { symOutlinedMenu } from '@quasar/extras/material-symbols-outlined'
import { shell } from '@/stores/session'
import { down, failures, state, troubled } from '@/stores/state'

// open is what of the page's is being looked at.
const props = defineProps<{ title: string; open?: string }>()

const trouble = computed(() => {
  const [one, another] = down.value
  if (one) return another ? `✕ ${down.value.length} models down` : `✕ ${one.id} is down`

  return failures.value && `✕ ${failures.value} failed`
})

// What has failed is seen with another tab in front, and one tab is told from another.
watchEffect(() => {
  const parts = [trouble.value, props.open, props.title, 'gyrouter']
  document.title = parts.filter(Boolean).join(' · ')
})
</script>

<style lang="sass" scoped>
.menu
  display: none

// what the menu would tell of
.trouble
  position: absolute
  top: 6px
  right: 6px
  width: 8px
  height: 8px
  border-radius: 50%
  background: var(--failed)

// not for a connection that is back at once
.offline
  background: var(--failed-wash)
  color: var(--failed)
  animation: tell 1.5s steps(1)

@keyframes tell
  from
    visibility: hidden
    max-width: 0
    padding: 0
    margin-left: -8px

@media (max-width: 760px), (max-height: 480px) and (max-width: 999px)
  .menu
    display: inline-flex
    margin-right: -8px

  .wordmark, .wordmark + .dim
    display: none

// a full bar has room for one of them
@media (max-width: 760px)
  h1:has(+ .offline)
    max-width: 0
    margin-right: -8px
    overflow: hidden
    animation: yield 1.5s steps(1)

@keyframes yield
  from
    max-width: 50vw
    margin-right: 0
</style>
