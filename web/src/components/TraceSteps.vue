<template lang="pug">
ol.trace
  li(v-for="(s, i) in steps" :key="i")
    i.st(:class="glyph(s)")
    div
      .lane
        b {{ credentialName(s.credential) }}
        span.mono.dim.ellipsis {{ s.upstream }}
      .chips
        span.chip.mono {{ s.class || 'ok' }}
        span.chip.mono(v-if="s.status") {{ s.status }}
        span.chip.mono {{ s.ms }} ms
        span.chip.mono(v-if="s.via") as {{ s.via }}
        span.chip.mono(v-if="s.wait") back in {{ s.wait }}
        span.chip.mono(v-for="l in s.learned" :key="l") learned: {{ l }}
      p(v-if="s.note") {{ s.note }}
</template>

<script setup lang="ts">
import { credentialName } from '@/stores/config'
import { LIMITS, type Step } from '@/stores/state'

// The attempts a request took, in order: where each went and how it ended.
defineProps<{ steps: Step[] }>()

function glyph(s: Step) {
  if (!s.class) return 'healthy'
  return LIMITS.includes(s.class) ? 'cooling' : 'failed'
}
</script>

<style lang="sass" scoped>
.trace
  margin: 0
  padding: 0
  list-style: none

  li
    display: grid
    grid-template-columns: 10px minmax(0, 1fr)
    gap: 6px 10px
    padding: 10px 0

    + li
      border-top: 1px solid var(--line)

    &:first-child
      padding-top: 0

    &:last-child
      padding-bottom: 0

    > div
      display: grid
      gap: 6px
      min-width: 0

  .st
    margin-top: 5px

  p
    font-size: 12px
    line-height: 16px
    color: var(--ink-2)
    overflow-wrap: anywhere
</style>
