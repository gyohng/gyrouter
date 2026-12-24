<template lang="pug">
.chart
  .yaxis
    span 0
    span(v-for="n in 4" :key="n") {{ say((top * n) / 4, top) }}
  .plot(v-walk.across)
    div(
      v-for="(b, i) in bars"
      :key="b.t"
      role="button"
      :aria-label="`${b.title}: ${say(sum(b.values), top)}`"
      @pointerdown="press"
      @click="open($event, b.t)"
    )
      template(v-for="(v, k) in b.values" :key="k")
        i(v-if="v" :class="`s${k + 1}`" :style="{ height: `${(v / top) * 220}px` }")
      q-tooltip.tip(v-bind="beside(i)" :offset="[6, 0]")
        b {{ b.title }}
        div(v-for="(v, k) in b.values" :key="k")
          i.key(:class="`s${k + 1}`")
          | {{ series[k] }}
          b {{ say(v, top) }}
        div
          span.dim Total
          b {{ say(sum(b.values), top) }}
        div
          span.dim {{ opens }}
  .xaxis
    span(v-for="b in bars" :key="b.t") {{ b.tick }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { vWalk } from '@/walk'

export type Bar = { t: number; title: string; tick: string; values: number[] }

// Bars over time, each stacked from the same series in the same order. say writes a figure as
// finely as the top of the scale asks for. opens says what a click on a bar shows.
type Say = (n: number, top: number) => string
const props = defineProps<{ bars: Bar[]; series: string[]; say: Say; opens: string }>()
const emit = defineEmits<{ open: [t: number] }>()

// A finger held on a bar reads its figures, and opens nothing as it lets go.
const HOLD = 300 // ms
let touched = Infinity

function press(e: PointerEvent) {
  touched = e.pointerType === 'touch' ? e.timeStamp : Infinity
}

// The second click of a double one would open what the first led to.
function open(e: MouseEvent, t: number) {
  if (e.detail < 2 && e.timeStamp - touched < HOLD) emit('open', t)
}

// The scale ends on a round figure that quarters well.
const top = computed(() => {
  const most = Math.max(...props.bars.map(b => sum(b.values))) || 1
  const unit = 10 ** Math.floor(Math.log10(most))

  return [1, 2, 4, 6, 8, 10].map(n => n * unit).find(n => n >= most)!
})

// Above a bar there is no room for the figures of many series: they stand towards the middle.
function beside(i: number) {
  return i < props.bars.length / 2
    ? ({ anchor: 'top right', self: 'top left' } as const)
    : ({ anchor: 'top left', self: 'top right' } as const)
}

function sum(values: number[]) {
  return values.reduce((a, b) => a + b, 0)
}
</script>

<style lang="sass" scoped>
.chart
  display: grid
  grid-template-columns: 44px minmax(0, 1fr)
  gap: 6px 8px

.yaxis
  display: flex
  flex-direction: column-reverse
  justify-content: space-between
  height: 237px
  margin: -8px 0
  font: 11px/16px var(--sans)
  color: var(--ink-3)
  text-align: right

.plot
  display: flex
  align-items: flex-end
  height: 221px
  border-bottom: 1px solid var(--line-strong)
  cursor: pointer
  background: repeating-linear-gradient(to top, transparent 0 54px, var(--line) 54px 55px)

  > div
    flex: 1
    display: flex
    flex-direction: column-reverse
    align-items: center
    gap: 2px
    height: 100%

    > i
      display: block
      width: min(20px, 70%)

      &:last-of-type
        border-radius: 4px 4px 0 0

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
