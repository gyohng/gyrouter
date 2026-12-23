<template lang="pug">
.share-bar
  .room
    .bar-of(:style="{ width: `${(all / most) * 100}%` }")
      i(v-for="p in drawn" :key="p.name" :class="p.colour" :style="{ flexGrow: p.n }")
      q-tooltip.tip(v-if="all" anchor="bottom left" self="top left" :offset="[0, 6]")
        div(v-for="p in parts.slice(0, SAID)" :key="p.name")
          i.key(:class="p.colour")
          | {{ p.name }}
          b {{ say(p.n) }}
        div(v-if="parts.length > SAID")
          span.dim {{ parts.length - SAID }} more
  span.of {{ all ? `${Math.round((all / whole) * 100)}%` : '' }}
</template>

<script setup lang="ts">
import { computed } from 'vue'

export type Part = { name: string; n: number; colour: string }

// A bar as long as its sum is against the most of any, in the colours of what it is made of,
// and its share of the whole.
const props = defineProps<{
  parts: Part[]
  most: number
  whole: number
  say: (n: number) => string
}>()

const SAID = 8 // parts, in the tooltip

const all = computed(() => props.parts.reduce((n, p) => n + p.n, 0))

// Slivers make stripes: the smallest parts are in the tooltip alone, unless they are all there is.
const drawn = computed(() => {
  const seen = props.parts.filter(p => p.n > props.most / 100)
  return seen.length ? seen : props.parts.filter(p => p.n).slice(0, 1)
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
