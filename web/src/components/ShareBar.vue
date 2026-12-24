<template lang="pug">
.share-bar
  .room
    .bar-of(:style="{ width: `${(all / most) * 100}%` }")
      i(v-for="p in drawn" :key="p.colour" :class="p.colour" :style="{ flexGrow: p.n }")
      q-tooltip.tip(v-if="all" anchor="bottom left" self="top left" :offset="[0, 6]")
        div(v-for="p in said" :key="p.name")
          i.key(:class="p.colour")
          | {{ p.name }}
          b {{ say(p.n) }}
        div(v-if="parts.length > SAID")
          span.dim {{ parts.length - SAID }} more
  span.of {{ portion }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { grouped } from '@/grouped'

export type Part = { name: string; n: number; colour: string }

// A bar as long as its sum is against the most of any, in the colours of what it is made of,
// and its share of the whole.
const props = defineProps<{
  parts: Part[]
  most: number
  whole: number
  say: (n: number) => string
}>()

const SAID = 8 // parts, in the tooltip: the largest
const said = computed(() => props.parts.toSorted((a, b) => b.n - a.n).slice(0, SAID))

const all = computed(() => props.parts.reduce((n, p) => n + p.n, 0))

const portion = computed(() => {
  const percent = Math.round((all.value / props.whole) * 100)
  return all.value ? `${percent || '<1'}%` : ''
})

// The colours go in one order on every bar, with those that have none of their own as one piece.
// Slivers make stripes: the smallest are in the tooltip alone, unless they are all there is.
const drawn = computed(() => {
  const pieces = [...grouped(props.parts, p => p.colour)].map(([colour, of]) => {
    return { colour, n: of.reduce((n, p) => n + p.n, 0) }
  })
  const seen = pieces.filter(p => p.n > props.most / 100)
  const kept = seen.length ? seen : pieces.filter(p => p.n).slice(0, 1)

  return kept.sort((a, b) => a.colour.localeCompare(b.colour))
})
</script>

<style lang="sass" scoped>
.share-bar
  display: flex
  align-items: center
  gap: 8px

.room
  flex: 1

.bar-of
  display: flex
  gap: 1px
  height: 10px
  min-width: 2px
  border-radius: 3px
  overflow: hidden

  i
    flex: 0 1 0

.of
  width: 32px
  font-size: 12px
  text-align: right
  color: var(--ink-3)
</style>
