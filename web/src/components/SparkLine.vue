<template lang="pug">
figure.trend(:class="{ leads: to }" @mousemove="point" @mouseleave="emit('hover')")
  figcaption(ref="caption" :style="{ width: held }")
    h2
      router-link.whole(v-if="to" :to="to") {{ title }}
      template(v-else) {{ title }}
      span(v-if="over && at === undefined") {{ over }}
    b
      | {{ shown }}
      router-link.to(v-if="unitTo" :to="unitTo") {{ unit }}
      span(v-else) {{ unit }}
  svg.spark(
    ref="spark"
    viewBox="0 0 150 32"
    preserveAspectRatio="none"
    role="img"
    :aria-label="title"
  )
    defs
      linearGradient(:id="id" x2="0" y2="1")
        stop(offset="0" stop-color="var(--series-1)" stop-opacity="0.22")
        stop(offset="1" stop-color="var(--series-1)" stop-opacity="0")
    polygon(:points="`${x(0)},32 ${lineOf(points)} 150,32`" :fill="`url(#${id})`")
    polyline.bad(v-if="bad" :points="lineOf(bad)")
    polyline(:points="lineOf(points)")
    polygon.bad(v-if="bad" :points="`${x(0)},28 ${lineOf(bad)} 150,28`")
    path(:d="`M150 ${y(points.at(-1) ?? 0)}h0`")
    line(v-if="at !== undefined" :x1="x(at)" :x2="x(at)" y1="0" y2="32")
  .when(v-if="at !== undefined") {{ when }}
</template>

<script setup lang="ts">
import { computed, ref, useId, useTemplateRef, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'

// One figure of the window and how it went, stretch by stretch. The trends of a page point
// at one stretch together: `at` is the one pointed at, `when` its time, and `format` says
// its figure; `bad` is the part of the points that failed, on the same scale. `to` is where
// the whole of it leads, `unitTo` what its unit alone does, and `over` how long a time it is of.
const props = defineProps<{
  title: string
  value: string
  unit: string
  points: number[]
  format: (v: number) => string
  bad?: number[]
  at?: number
  when?: string
  over?: string
  to?: RouteLocationRaw
  unitTo?: RouteLocationRaw
}>()

const emit = defineEmits<{ hover: [at?: number] }>()

const id = useId()
const spark = useTemplateRef<SVGElement>('spark'),
  caption = useTemplateRef('caption')

// While a stretch is pointed at, the words keep their room: a figure of another width would move
// the line from under the cursor.
const held = ref<string>()

watch(
  () => props.at,
  (at, was) => {
    if (at === undefined) held.value = undefined
    else if (was === undefined) held.value = `${caption.value!.getBoundingClientRect().width}px`
  }
)

const top = computed(() => Math.max(...props.points) || 1)

const shown = computed(() => {
  const v = props.at === undefined ? undefined : props.points[props.at]
  return v === undefined ? props.value : props.format(v)
})

// A single one stands at the end, as the newest does.
function x(i: number) {
  const last = props.points.length - 1
  return last ? (i * 150) / last : 150
}

function y(v: number) {
  return 28 - (v / top.value) * 24
}

function lineOf(values: number[]) {
  return values.map((v, i) => `${x(i)},${y(v)}`).join(' ')
}

// Listened to on the figure: where it leads somewhere, the link lies over the line.
function point(e: MouseEvent) {
  const box = spark.value!.getBoundingClientRect()
  const share = (e.clientX - box.left) / box.width

  if (share < 0 || share > 1) emit('hover')
  else emit('hover', Math.round(share * (props.points.length - 1)))
}
</script>

<style lang="sass" scoped>
.trend
  position: relative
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
    white-space: nowrap

    h2 span
      margin-left: 6px
      font-weight: 400
      color: var(--ink-3)

  b
    display: block
    font: 600 15px/20px var(--sans)
    font-variant-numeric: tabular-nums
    letter-spacing: -0.01em

    span, a
      margin-left: 4px
      font: 12px var(--sans)
      color: var(--ink-3)

// under the line, where it takes no room from it
.when
  position: absolute
  right: 16px
  bottom: 0
  font-size: 10px
  line-height: 11px
  color: var(--ink-3)

.leads
  &:hover
    background: var(--ground)

  .whole:after
    content: ''
    position: absolute
    inset: 0

  .to
    position: relative
    z-index: 1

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

  polyline.bad
    stroke: var(--failed)
    stroke-width: 1.5

  // over the points, whose line hides the other where all of them failed
  polygon.bad
    fill: var(--failed)
    opacity: 0.4

  // the newest stretch, a dot
  path
    stroke-width: 8

  line
    stroke: var(--ink-4)
    stroke-width: 1
    vector-effect: non-scaling-stroke
</style>
