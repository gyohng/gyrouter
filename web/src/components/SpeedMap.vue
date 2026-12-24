<template lang="pug">
.map
  .yaxis
    span(v-for="b in bands" :key="b") {{ isDecade(b) || b === range.lo ? whole(edge(b)) : '' }}
  .plot(v-walk.across)
    div(
      v-for="c in cols"
      :key="c.t"
      :class="{ some: c.n }"
      role="button"
      :aria-label="`${c.title}: ${c.n ? `${rate(c.p50)} tokens a second` : 'no answers'}`"
      @pointerdown="press"
      @click="c.n && isTap($event) && emit('open', c.t)"
    )
      i(v-for="(n, k) in c.counts" :key="k" :style="{ opacity: n && 0.12 + (0.88 * n) / c.most }")
      b(v-if="c.n" :style="{ bottom: at(c.p50) }")
      q-tooltip.tip(v-if="c.n" anchor="top middle" self="bottom middle" :offset="[0, 6]")
        b {{ c.title }}
        div
          span.dim Answers
          b {{ whole(c.n) }}
        div
          span.dim Median
          b {{ rate(c.p50) }} tokens/s
        div
          span.dim Middle 80%
          b {{ rate(c.p10) }}–{{ rate(c.p90) }}
        div
          span.dim {{ opens }}
  .xaxis
    span(v-for="c in cols" :key="c.t") {{ c.tick }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { rate, whole } from '@/format'
import { grouped } from '@/grouped'
import { edge, isDecade, percentile, scale, spread } from '@/speed'
import type { Point } from '@/stores/analytics'
import { isTap, press } from '@/tap'
import type { Stretch } from '@/timeline'
import { vWalk } from '@/walk'

// How speeds were spread over time: a column to a stretch, a row to a band of speed, each
// cell as deep as its share of the column, or paler where a few answers are all there is. The
// mark is the column's median. opens says what a click on a column shows.
const props = defineProps<{
  points: Point[]
  stretches: Stretch[]
  size: number
  range: { lo: number; hi: number } // the bands to draw
  opens: string
}>()
const emit = defineEmits<{ open: [t: number] }>()

const FEW = 4

const bands = computed(() => {
  const { lo, hi } = props.range
  return Array.from({ length: hi - lo + 1 }, (_, i) => lo + i)
})

const cols = computed(() => {
  const start = props.stretches[0]?.t ?? 0 // none, while a date is being typed
  const byStretch = grouped(props.points, p => Math.floor((p.ts - start) / props.size))

  return props.stretches.map((s, i) => {
    const speeds = (byStretch.get(i) ?? []).map(p => p.speed).sort((a, b) => a - b)
    const counts = spread(speeds, props.range.lo, props.range.hi)

    return {
      ...s,
      counts,
      n: speeds.length,
      most: Math.max(...counts, FEW),
      p10: percentile(speeds, 0.1),
      p50: percentile(speeds, 0.5),
      p90: percentile(speeds, 0.9),
    }
  })
})

// Where a speed sits up the column, on the same log scale as the bands.
function at(speed: number) {
  const { lo, hi } = props.range
  return `${(Math.max(scale(speed) - lo, 0) / (hi - lo + 1)) * 100}%`
}
</script>

<style lang="sass" scoped>
.map
  display: grid
  grid-template-columns: 44px minmax(0, 1fr)
  gap: 6px 8px

// the slowest band at the bottom; a label sits on its band's lower edge, the speed it starts at
.yaxis
  display: flex
  flex-direction: column-reverse
  height: 200px
  font: 11px/16px var(--sans)
  color: var(--ink-3)
  text-align: right

  > span
    flex: 1
    display: flex
    align-items: flex-end
    justify-content: flex-end
    transform: translateY(8px)

.plot
  display: flex
  height: 200px
  border-bottom: 1px solid var(--line-strong)

  > div
    position: relative
    flex: 1
    display: flex
    flex-direction: column-reverse
    gap: 1px
    padding: 0 1px

    > i
      flex: 1
      border-radius: 2px
      background: var(--accent)
      opacity: 0

    > b
      position: absolute
      left: 1px
      right: 1px
      height: 2px
      margin-bottom: -1px
      border-radius: 1px
      background: var(--ink)

    &.some
      cursor: pointer

    &:hover
      background: rgba(27, 28, 30, 0.04)

.xaxis
  grid-column: 2
  display: flex
  font: 11px/16px var(--sans)
  color: var(--ink-3)
  text-align: center
  white-space: nowrap

  > span
    flex: 1
    width: 0
</style>
