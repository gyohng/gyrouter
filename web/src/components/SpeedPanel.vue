<template lang="pug">
SpeedMap(
  v-if="points.length >= ENOUGH"
  :points="shown"
  :stretches="stretches"
  :size="size"
  :range="range"
  :opens="opens"
  @open="emit('open', $event, own.length ? (picked ?? '') : '')"
)
p.hint(v-if="each > 1") Drawn from one answer in {{ each }}.

.overflow-auto
  table.grid.dense.pick.flush
    thead
      tr
        SortHead(v-model="order" name="" :title="title" style="width: 28%")
        SortHead(v-for="(_, name) in FIGURES" :key="name" v-model="order" :name="name")
        th(scope="col" style="width: 14%") Spread
    tbody(v-walk)
      tr(
        v-for="g in lines"
        :key="g.id"
        :class="{ sel: g.id === picked }"
        @click="picked = picked === g.id ? undefined : g.id"
      )
        td.ellipsis(:title="label(g.id)")
          ModelName(v-if="title === 'Model'" :id="g.id")
          template(v-else) {{ label(g.id) }}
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
import ModelName from '@/components/ModelName.vue'
import SortHead from '@/components/SortHead.vue'
import SpeedMap from '@/components/SpeedMap.vue'
import { rate, secs, whole } from '@/format'
import { vWalk } from '@/walk'
import { grouped } from '@/grouped'
import { arranged, type Order } from '@/order'
import { bandsOf, percentile, spread } from '@/speed'
import type { Point } from '@/stores/analytics'
import type { Stretch } from '@/timeline'

const FIGURES = {
  Answers: 'n',
  '10%': 'p10',
  Median: 'p50',
  '90%': 'p90',
  'Median first byte': 'ttft',
} as const

// Speeds over time above, and below how each group's are spread, in tokens a second. A group
// picked from the table narrows the map to its own.
const props = defineProps<{
  each: number // the points are of one answer in so many
  points: Point[]
  stretches: Stretch[]
  size: number
  title: string // what a group is
  group: (p: Point) => string
  label: (id: string) => string
  opens: string // what a click on a column shows
}>()
const emit = defineEmits<{ open: [t: number, picked: string] }>()

// Fewer answers make no pattern, and the table says all there is.
const ENOUGH = 10

const picked = ref<string>(), // '' is a group too: no folder
  order = ref<Order>({ by: 'Answers', isUp: false })

// One that was picked may have no answers in another range, or be of another kind.
const own = computed(() => props.points.filter(p => props.group(p) === picked.value))
const shown = computed(() => (own.value.length ? own.value : props.points))

// The map and every group's spread are drawn over the same bands, so the shapes compare.
const range = computed(() => bandsOf(props.points.map(p => p.speed)))

const groups = computed(() => {
  const { lo, hi } = range.value

  return [...grouped(props.points, props.group)].map(([id, of]) => {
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
})

const lines = computed(() =>
  arranged(
    groups.value,
    order.value,
    g => props.label(g.id),
    (g, column) => g[FIGURES[column as keyof typeof FIGURES]]
  )
)
</script>

<style lang="sass" scoped>
.grid
  min-width: 500px
  table-layout: auto // no heading is cut, sorted by or not
  margin-top: 12px

  td.ellipsis
    max-width: 0

  :is(th, td):last-child
    padding-left: 16px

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
