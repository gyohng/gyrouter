<template lang="pug">
SpeedMap(:points="shown" :stretches="stretches" :size="size")

.overflow-auto
  table.grid.dense.pick.flush
    thead
      tr
        th(scope="col" style="width: 28%") {{ title }}
        th.r(scope="col") Answers
        th.r(scope="col") 10%
        th.r(scope="col") Median
        th.r(scope="col") 90%
        th.r(scope="col") TTFB
        th(scope="col" style="width: 14%") Spread
    tbody
      tr(
        v-for="g in groups"
        :key="g.id"
        :class="{ sel: g.id === picked }"
        @click="picked = picked === g.id ? '' : g.id"
      )
        td.ellipsis(:title="label(g.id)") {{ label(g.id) }}
        td.r {{ whole(g.n) }}
        td.r {{ rate(g.p10) }}
        td.r #[b {{ rate(g.p50) }}]
        td.r {{ rate(g.p90) }}
        td.r {{ secs(g.ttft, 2) }}
        td
          .spread
            i(v-for="(n, k) in g.counts" :key="k" :style="{ height: `${(n / g.most) * 100}%` }")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import SpeedMap from '@/components/SpeedMap.vue'
import { rate, secs, whole } from '@/format'
import { grouped } from '@/grouped'
import { bandsOf, percentile, spread } from '@/speed'
import type { Point } from '@/stores/analytics'
import type { Stretch } from '@/timeline'

// Speeds over time above, and below how each group's are spread, in tokens a second. A group
// picked from the table narrows the map to its own.
const props = defineProps<{
  points: Point[]
  stretches: Stretch[]
  size: number
  title: string // what a group is
  group: (p: Point) => string
  label: (id: string) => string
}>()

const picked = ref('')

const shown = computed(() => {
  if (!picked.value) return props.points
  return props.points.filter(p => props.group(p) === picked.value)
})

// Every group's spread is drawn over the same bands, so the shapes compare.
const groups = computed(() => {
  const { lo, hi } = bandsOf(props.points.map(p => p.speed))

  const list = [...grouped(props.points, props.group)].map(([id, of]) => {
    const speeds = of.map(p => p.speed).sort((a, b) => a - b),
      firsts = of.map(p => p.ttft).sort((a, b) => a - b),
      counts = spread(speeds, lo, hi)

    return {
      id,
      n: of.length,
      counts,
      most: Math.max(...counts),
      p10: percentile(speeds, 0.1),
      p50: percentile(speeds, 0.5),
      p90: percentile(speeds, 0.9),
      ttft: percentile(firsts, 0.5),
    }
  })

  return list.sort((a, b) => b.n - a.n)
})
</script>

<style lang="sass" scoped>
.grid
  min-width: 540px
  margin-top: 12px

.spread
  display: flex
  align-items: flex-end
  gap: 1px
  height: 16px

  > i
    flex: 1
    min-height: 1px
    border-radius: 1px
    background: var(--accent)
</style>
