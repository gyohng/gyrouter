<template lang="pug">
//- Drawn for the eye only: the words beside it say the same.
svg(viewBox="0 0 136 44" width="136" height="44" aria-hidden="true")
  line(v-for="y in [8, 22, 36]" :key="y" x1="0" x2="136" :y1="y" :y2="y")
  g(v-for="(r, i) in requests" :key="i")
    rect(:x="i * 17 + 3" :y="r.target * 14 + 2" :width="r.lasts * 17 - 5" height="12" rx="6")
    text(v-if="r.of" :x="i * 17 + 9" :y="r.target * 14 + 11") {{ r.of }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { Strategy } from '@/strategies'

// Where a strategy sends eight requests: a line for each of three targets, and on it a dot for
// each request, from left to right.
const props = defineProps<{ of: Strategy }>()

const requests = computed(() =>
  [...props.of.lands].map((target, i) => ({
    target: Number(target) - 1,
    lasts: Number(props.of.lasts?.[i] ?? 1),
    of: props.of.sessions?.[i],
  }))
)
</script>

<style lang="sass" scoped>
line
  stroke: var(--line)

rect
  fill: var(--accent)

text
  font: 600 9px/1 var(--sans)
  fill: var(--white)
  text-anchor: middle
</style>
