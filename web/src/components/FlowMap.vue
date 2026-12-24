<template lang="pug">
p.sec.dim(v-if="!map.nodes.length") All of it comes to nothing: there is no flow to draw.
.flow(v-else :class="{ narrow: isNarrow }" @mouseleave="pointed = undefined")
  .heads(aria-hidden="true")
    span Key
    span Model
    span Credential
  .map(:style="{ height: `${map.height}px` }")
    svg(:viewBox="`0 0 100 ${map.height}`" preserveAspectRatio="none" aria-hidden="true")
      template(v-for="r in map.ribbons" :key="r.id")
        path(
          v-for="(d, i) in r.paths"
          :key="i"
          :d="d"
          :class="[r.colour, { faint: !isLit(r) }]"
          @mouseenter="pointed = r.ids"
        )
    button.node(
      v-for="n in map.nodes"
      :key="`${n.side} ${n.id}`"
      type="button"
      :class="[`side-${n.side}`, { faint: !passing(n), still: !isOne(n.id) }]"
      :style="{ top: `${n.y}px`, height: `${n.height}px` }"
      :title="n.name"
      @mouseenter="pointed = only(n)"
      @focus="pointed = only(n)"
      @blur="pointed = undefined"
      @click="$event.detail > 1 || choose(n)"
    )
      i(:style="{ height: `${n.thick}px` }")
      .said
        span.name.ellipsis {{ n.label }}
        span.dim {{ say(passing(n)) }}
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Screen } from 'quasar'
import { count } from '@/format'
import { grouped } from '@/grouped'
import type { Sum } from '@/stores/analytics'

// Where the traffic went: from the keys through the models to the credentials that answered,
// each ribbon as thick as its part and in the colour of its key. What is pointed at leaves only
// what passes through it, figures included. The sums are grouped by key, model and credential.
const props = defineProps<{
  sums: Sum[]
  pick: (s: Sum) => number
  say: (n: number) => string
  names: ((id: string) => string)[]
  colour: (key: string) => string
}>()
const emit = defineEmits<{ pick: [side: number, id: string] }>()

const SIDES = [0, 1, 2]
const REST = '\n' // the id of all that have no place of their own
const MOST = 9, // names on a side, before the rest are one
  THICK = 320 // px, all of the traffic

// On a phone a figure stands under its name, and the models leave more room to the credentials.
const isNarrow = computed(() => Screen.width <= 760),
  line = computed(() => (isNarrow.value ? 34 : 24)), // px, the least a name needs
  middle = computed(() => (isNarrow.value ? 40 : 50))

type Ribbon = { ids: string[]; n: number }

const flow = computed(() => {
  const all = props.sums.map(s => ({ ids: s.group.slice(0, 3), n: props.pick(s) }))
  const used = all.filter(r => r.n)

  const sides = SIDES.map(side => {
    const list = [...grouped(used, r => r.ids[side]!)].map(([id, of]) => ({ id, n: sum(of) }))
    return list.sort((a, b) => b.n - a.n).map(g => g.id)
  })

  const kept = sides.map(ids => (ids.length > MOST + 1 ? ids.slice(0, MOST) : ids))
  const placed = used.map(({ ids, n }) => ({
    ids: ids.map((id, side) => (kept[side]!.includes(id) ? id : REST)),
    n,
  }))

  const ribbons = [...grouped(placed, r => r.ids.join(' '))].map(([id, of]) => {
    return { id, ids: of[0]!.ids, n: sum(of) }
  })

  const names = sides.map((ids, side) => {
    const isCut = ids.length > kept[side]!.length
    return isCut ? [...kept[side]!, REST] : ids
  })

  return { ribbons, names, left: sides.map(ids => ids.length - MOST) }
})

const map = computed(() => {
  const { ribbons, names, left } = flow.value,
    scale = THICK / (sum(ribbons) || 1)

  const sized = SIDES.map(side =>
    names[side]!.map(id => {
      const n = sum(ribbons.filter(r => r.ids[side] === id)),
        thick = Math.max(n * scale, 1.5)
      return { id, side, thick, height: Math.max(thick, line.value) + 6 }
    })
  )

  const height = Math.max(...sized.map(list => list.reduce((h, n) => h + n.height, 0)))

  // each side stands in the middle of the height
  const nodes = sized.flatMap(list => {
    let y = (height - list.reduce((h, n) => h + n.height, 0)) / 2

    return list.map(n => {
      const name = n.id === REST ? count(left[n.side]!, 'other') : props.names[n.side]!(n.id)
      const node = { ...n, name, label: n.side === 1 ? bare(name) : name, y }
      y += n.height
      return node
    })
  })

  // Where on a side each ribbon meets it: in the order of what it comes from, or goes to.
  const met = (side: number, other: number) => {
    const rank = (r: Ribbon, s: number) => names[s]!.indexOf(r.ids[s]!),
      third = 3 - side - other,
      at = new Map<string, number>()

    for (const node of nodes.filter(n => n.side === side)) {
      const its = ribbons.filter(r => r.ids[side] === node.id)
      its.sort((a, b) => rank(a, other) - rank(b, other) || rank(a, third) - rank(b, third))

      let y = node.y + (node.height - node.thick) / 2
      for (const r of its) {
        at.set(r.id, y)
        y += r.n * scale
      }
    }

    return at
  }

  const ends = [met(0, 1), met(1, 0), met(1, 2), met(2, 1)]

  const drawn = ribbons.map(r => {
    const [a, b, c, d] = ends.map(at => at.get(r.id)!),
      thick = Math.max(r.n * scale, 0.5),
      paths = [band(0, a!, middle.value, b!, thick), band(middle.value, c!, 100, d!, thick)]

    return { ...r, paths, colour: r.ids[0] === REST ? 's6' : props.colour(r.ids[0]!) }
  })

  return { height, nodes, ribbons: drawn }
})

// A model's name without its folder, where there is no room for both.
function bare(name: string) {
  return isNarrow.value ? name.slice(name.lastIndexOf('/') + 1) : name
}

function band(x: number, y: number, x2: number, y2: number, thick: number) {
  const mid = (x + x2) / 2
  const there = `C${mid},${y} ${mid},${y2} ${x2},${y2}`,
    back = `C${mid},${y2 + thick} ${mid},${y + thick} ${x},${y + thick}`

  return `M${x},${y}${there}v${thick}${back}z`
}

function sum(list: { n: number }[]) {
  return list.reduce((n, r) => n + r.n, 0)
}

// A name on one side, or a ribbon by all three; none leaves everything lit.
const pointed = ref<(string | undefined)[]>()

function only(n: { side: number; id: string }) {
  return SIDES.map(side => (side === n.side ? n.id : undefined))
}

// isOne is whether an id is of one thing to narrow to, not of the rest, nor of none.
function isOne(id: string) {
  return id !== '' && id !== REST
}

function choose({ side, id }: { side: number; id: string }) {
  if (!isOne(id)) return

  pointed.value = undefined // what is drawn next is lit as a whole
  emit('pick', side, id)
}

function isLit(r: Ribbon) {
  return !pointed.value || pointed.value.every((id, side) => id === undefined || id === r.ids[side])
}

function passing({ side, id }: { side: number; id: string }) {
  return sum(flow.value.ribbons.filter(r => r.ids[side] === id && isLit(r)))
}
</script>

<style lang="sass" scoped>
.flow
  padding: 0 20px 24px

.heads
  position: relative
  height: 28px
  font: 500 12px/28px var(--sans)
  color: var(--ink-3)

  span
    position: absolute

    &:nth-child(2)
      left: 50%

    &:nth-child(3)
      right: 0

.map
  position: relative

svg
  position: absolute
  inset: 0
  width: 100%
  height: 100%

path
  opacity: 0.38
  transition: opacity 120ms

  &.faint
    opacity: 0.06

  @each $n, $series in (1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: other)
    &.s#{$n}
      fill: var(--series-#{$series})

.node
  position: absolute
  display: flex
  align-items: center
  gap: 8px
  max-width: 32%
  padding: 0
  border: 0
  background: none
  font: 12px/16px var(--sans)
  color: var(--ink)
  text-align: left
  cursor: pointer
  transition: opacity 120ms

  i
    flex: none
    width: 6px
    border-radius: 2px
    background: var(--ink-2)

  .said
    display: flex
    gap: 8px
    min-width: 0

  .name
    font-weight: 500

  .dim
    flex: none
    font-variant-numeric: tabular-nums
    color: var(--ink-2)

  &.faint
    opacity: 0.3

  &.still
    cursor: default

  &:hover:not(.still) .name
    text-decoration: underline

.side-1
  left: 50%

.side-2
  right: 0

  &, .said
    flex-direction: row-reverse

.narrow
  .heads span:nth-child(2), .side-1
    left: 40%

  .side-1
    max-width: 35%

  .side-2
    max-width: 24%
    text-align: right

  .node
    gap: 4px

  .said
    flex-direction: column
    gap: 0
    line-height: 14px
</style>
