<template lang="pug">
figure.trend
  figcaption
    h2 {{ title }}
    b
      | {{ value }}
      span {{ unit }}
  svg.spark(viewBox="0 0 150 32" preserveAspectRatio="none" role="img" :aria-label="title")
    polyline(:points="line")
    path(:d="`M150 ${ys.at(-1)}h0`")
</template>

<script setup lang="ts">
import { computed } from 'vue'

// One figure of the window and how it went, stretch by stretch.
const props = defineProps<{ title: string; value: string; unit: string; points: number[] }>()

const ys = computed(() => {
  const top = Math.max(...props.points) || 1
  return props.points.map(v => 28 - (v / top) * 24)
})

const line = computed(() => {
  const step = 150 / (ys.value.length - 1)
  return ys.value.map((y, i) => `${i * step},${y}`).join(' ')
})
</script>

<style lang="sass" scoped>
.trend
  display: flex
  align-items: center
  justify-content: space-between
  gap: 12px
  height: 56px
  margin: 0
  padding: 0 16px 0 20px

  + .trend
    border-left: 1px solid var(--line)

  figcaption
    flex: none

  b
    display: block
    font: 600 15px/20px var(--sans)
    letter-spacing: -0.01em

    span
      margin-left: 4px
      font: 12px var(--sans)
      color: var(--ink-3)

@media (max-width: 760px)
  .trend + .trend
    border-left: 0
    border-top: 1px solid var(--line)

// the line gives way to the figure beside it, and stays as thick however far it is squeezed
.spark
  flex: 0 1 150px
  min-width: 0
  height: 32px
  overflow: visible

  polyline, path
    fill: none
    stroke: var(--series-1)
    stroke-width: 2
    stroke-linejoin: round
    stroke-linecap: round
    vector-effect: non-scaling-stroke

  // the newest stretch, a dot
  path
    stroke-width: 8
</style>
