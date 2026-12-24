<template lang="pug">
table.grid.dense.pick(:class="{ roomy: isRoomy }")
  thead
    tr
      SortHead(v-model="order" name="" title="Key")
        q-btn.icon.small(
          flat
          :icon="turned(isAllOpen)"
          :aria-label="isAllOpen ? 'Fold all' : 'Unfold all'"
          :title="isAllOpen ? 'Fold all' : 'Show the models of every key'"
          @click="openAll"
        )
      template(v-if="isRoomy")
        th(scope="col" style="width: 22%") By model
        th(scope="col" style="width: 104px" title="Each on a scale of its own") Trend
      SortHead(v-for="f in figures" :key="f.name" v-model="order" :name="f.name" :title="f.note")
      th(scope="col" style="width: 92px" aria-label="Edit, log")

  tbody(v-for="k in keys" :key="k.id")
    tr(@click="toggle(k.id)")
      td
        .named
          q-btn.icon.small(
            flat
            :icon="turned(open.has(k.id))"
            :aria-expanded="open.has(k.id)"
            :aria-label="`Models of ${k.name}`"
            @click.stop="toggle(k.id)"
          )
          b.ellipsis(:title="k.name") {{ k.name }}
        ShareBar.beneath(v-if="!isRoomy" v-bind="scale" :parts="k.models")
      template(v-if="isRoomy")
        td
          ShareBar(v-bind="scale" :parts="k.models")
        td
          .run(aria-hidden="true")
            i(v-for="(n, i) in k.run" :key="i" :style="{ height: `${n * 100}%` }")
      td.r(v-for="f in figures" :key="f.name" :title="exact(f, k.sum)")
        router-link.to(
          v-if="f.name === 'Errors' && k.sum.errors && k.id"
          :to="logOf(k.id, '', 'failed')"
          title="The failed requests in the log"
          @click.stop
        ) {{ f.say(k.sum) }}
        template(v-else) {{ f.say(k.sum) }}
      td.r
        q-btn.icon.small(
          v-if="k.key"
          flat
          :icon="symOutlinedEdit"
          :aria-label="`Edit ${k.name}`"
          title="Its limits and models"
          @click.stop="emit('edit', k.key)"
        )
        q-btn.icon.small(
          flat
          :icon="symOutlinedReceiptLong"
          :to="logOf(k.id)"
          aria-label="Its requests in the log"
          @click.stop
        )

    template(v-if="open.has(k.id)")
      tr.under(v-for="m in k.models" :key="m.name")
        td
          .named
            i.key(:class="m.colour")
            ModelName(:id="m.name" :title="m.name")
        template(v-if="isRoomy")
          td
            ShareBar(v-bind="scale" :parts="[m]")
          td.dim.ellipsis(:title="m.via") {{ m.via }}
        td.r(v-for="f in figures" :key="f.name" :title="exact(f, m.sum)")
          router-link.to(
            v-if="f.name === 'Errors' && m.sum.errors && k.id"
            :to="logOf(k.id, m.name, 'failed')"
            title="The failed requests in the log"
          ) {{ f.say(m.sum) }}
          template(v-else) {{ f.say(m.sum) }}
        td.r
          q-btn.icon.small(
            flat
            :icon="symOutlinedReceiptLong"
            :to="logOf(k.id, m.name)"
            aria-label="Its requests in the log"
          )

  tfoot
    tr
      td {{ count(keys.length, 'key') }}
      template(v-if="isRoomy")
        td
        td
      td.r(v-for="f in figures" :key="f.name" :title="exact(f, all)") {{ f.say(all) }}
      td
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { Screen } from 'quasar'
import {
  symOutlinedChevronRight,
  symOutlinedEdit,
  symOutlinedKeyboardArrowDown,
  symOutlinedReceiptLong,
} from '@quasar/extras/material-symbols-outlined'
import ModelName from '@/components/ModelName.vue'
import ShareBar from '@/components/ShareBar.vue'
import SortHead from '@/components/SortHead.vue'
import { count, whole } from '@/format'
import { grouped } from '@/grouped'
import { arranged, type Order } from '@/order'
import { split, total, type Sum } from '@/stores/analytics'
import { config, credentialName, keyName, type Key } from '@/stores/config'

export type Figure = {
  name: string
  of: (s: Sum) => number | undefined // where it is not known
  say: (s: Sum) => string
  note?: string // on the heading
}

// What each key used, and under it the models it was used on. The bars are of the metric picked
// above, all on one scale, in the colours the chart gives the models. The sums are grouped by
// key, model and credential, in that order.
const props = defineProps<{
  sums: Sum[]
  times: number[] // where each stretch starts
  figures: Figure[]
  pick: (s: Sum) => number
  say: (n: number) => string
  colour: (model: string) => string
  logOf: (key: string, model?: string, outcome?: string) => RouteLocationRaw
}>()
const emit = defineEmits<{ edit: [key: Key] }>()
const order = defineModel<Order>('order', { required: true })

const isRoomy = computed(() => Screen.width >= 1200)

const all = computed(() => total(props.sums))

const keys = computed(() => {
  const list = [...grouped(props.sums, s => s.group[0]!)].map(([id, of]) => ({
    id,
    name: keyName(id),
    key: config.keys.find(k => k.id === id), // none, once it is deleted
    sum: total(of),
    run: runOf(of),
    models: sorted(modelsOf(of)),
  }))

  return sorted(list)
})

function modelsOf(sums: Sum[]) {
  const via = grouped(sums, s => s.group[1]!)

  return split(sums, s => s.group[1]!).map(sum => {
    const name = sum.group[0]!
    const credentials = new Set(via.get(name)!.map(s => credentialName(s.group[2]!)))

    return {
      name,
      sum,
      n: props.pick(sum),
      colour: props.colour(name),
      via: [...credentials].filter(Boolean).join(', '),
    }
  })
}

// How it went over time, each stretch against the busiest.
function runOf(sums: Sum[]) {
  const at = grouped(sums, s => s.t)
  const run = props.times.map(t => (at.get(t) ?? []).reduce((n, s) => n + props.pick(s), 0))
  const most = Math.max(...run) || 1

  return run.map(n => n / most)
}

function sorted<T extends { name: string; sum: Sum }>(rows: T[]) {
  const figure = props.figures.find(f => f.name === order.value.by)
  return arranged(
    rows,
    order.value,
    r => r.name,
    r => figure?.of(r.sum)
  )
}

const scale = computed(() => ({
  most: Math.max(...keys.value.map(k => props.pick(k.sum))) || 1,
  whole: props.pick(all.value) || 1,
  say: props.say,
}))

const open = ref(new Set<string>())
const isAllOpen = computed(() => keys.value.every(k => open.value.has(k.id)))

// One key alone has nothing to be compared with: its models are what there is to see.
watch(
  () => (keys.value.length === 1 ? keys.value[0]!.id : ''),
  id => id && open.value.add(id),
  { immediate: true }
)

function toggle(id: string) {
  if (!open.value.delete(id)) open.value.add(id)
}

function openAll() {
  open.value = new Set(isAllOpen.value ? [] : keys.value.map(k => k.id))
}

function turned(isOpen: boolean) {
  return isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight
}

// The tokens are written short, and whole when pointed at.
function exact(f: Figure, s: Sum) {
  return ['Tokens', 'Input', 'Output'].includes(f.name) ? whole(f.of(s)!) : undefined
}
</script>

<style lang="sass" scoped>
.grid.pick
  min-width: 740px

  th:first-child
    width: 24%

  &.roomy
    min-width: 1100px

    th:first-child
      width: 19%

  th:first-child, td:first-child
    padding-left: 12px

  // the total under the names, past where the arrows are
  tfoot td:first-child
    padding-left: 40px

  // the heading beside the arrow that unfolds them all
  th:first-child :deep(button:last-child)
    width: calc(100% - 40px)
    margin-left: 4px

.named
  display: flex
  align-items: center
  gap: 4px
  min-width: 0

.beneath
  padding: 2px 0 6px 28px

tbody > tr:not(.under) td
  height: 40px

.under
  cursor: default

  td
    font-size: 12px

  .named
    padding-left: 32px

  .key
    flex: none
    margin-right: 4px

.run
  display: flex
  align-items: flex-end
  gap: 1px
  height: 22px

  i
    flex: 1
    max-width: 10px
    border-radius: 1px 1px 0 0
    background: var(--ink-4)

// an arrow is wider for a finger
@media (max-width: 760px), (pointer: coarse)
  .grid.pick tfoot td:first-child
    padding-left: 48px

  .beneath
    padding-left: 36px

@media (max-width: 760px)
  .grid.pick
    min-width: 780px // three figures in sight, and room for an arrow between them

    th:first-child
      width: 18%

  .named > b
    line-height: 16px
    white-space: normal
    overflow-wrap: anywhere
</style>
