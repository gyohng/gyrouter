<template lang="pug">
q-page.page.narrow
  PageBar(title="Analytics")
    .figs.gt-sm
      span
        b {{ whole(all.requests) }}
        | requests
      span
        b {{ share(all.errors, all.requests) }}
        | errors
      span(title="The share of the prompt read from a cache")
        b {{ cached(all) }}
        | cached
      span
        b {{ money(all.cost) }}
        | at list prices
    q-btn-toggle.seg(v-model="range" :options="options(RANGES)" v-bind="SEG")

  .pane
    .tools
      span.hint.gt-xs By
      q-btn-toggle.seg(v-model="by" :options="options(GROUPS)" aria-label="Group by" v-bind="SEG")
      .lane(v-if="range === 'custom'")
        q-input(v-model="custom.from" type="date" aria-label="From" outlined dense)
        span.dim to
        q-input(v-model="custom.to" type="date" aria-label="To" outlined dense)
      .lane.push
        FilterChip(v-model="only.key" label="Any key" :options="choices.key")
        FilterChip(v-model="only.model" label="Any model" :options="choices.model")
        FilterChip(v-model="only.credential" label="Any credential" :options="choices.credential")
        q-btn.icon.gt-xs(
          flat
          :icon="symOutlinedDownload"
          title="Download as CSV"
          aria-label="Download as CSV"
          @click="download"
        )

    section.sec
      header
        q-btn-toggle.seg(
          v-model="metric"
          :options="options(METRICS)"
          aria-label="Metric"
          v-bind="SEG"
        )
        span.hint {{ per }}
        .legend(v-if="metric !== 'speed'")
          span(v-for="(name, k) in series" :key="name")
            i.key(:class="`s${k + 1}`")
            | {{ name }}

      BarChart(v-if="metric !== 'speed'" :bars="bars" :series="series" :say="say")
      SpeedPanel(
        v-else-if="points.length"
        :points="points"
        :stretches="stretches(span)"
        :size="span.size"
        :title="GROUPS[by]"
        :group="SPEED_UNDER[by]"
        :label="UNDER[by][1]"
      )
      p.dim(v-else) No answer in this range wrote anything.

    .overflow-auto(v-if="metric !== 'speed'")
      table.grid.dense(v-if="by === 'pivot'")
        thead
          tr
            th(scope="col" style="width: 24%") Model
            th.r(v-for="k in groups" :key="k.id" scope="col") {{ k.name }}
            th.r(scope="col") All keys
        tbody
          tr(v-for="m in models" :key="m.id")
            td
              ModelName(:id="m.id")
            td.r(v-for="k in groups" :key="k.id" :class="heat(cell(m.id, k.id))") {{ say(cell(m.id, k.id)) }}
            td.r {{ say(pick(m.sum)) }}
        tfoot
          tr
            td All models
            td.r(v-for="k in groups" :key="k.id") {{ say(pick(k.sum)) }}
            td.r {{ say(pick(all)) }}

      table.grid.dense(v-else)
        thead
          tr
            th(scope="col" style="width: 20%") {{ GROUPS[by] }}
            th.r(v-for="name in FIGURES" :key="name" scope="col") {{ name }}
            th(v-if="by in DRILL" scope="col" style="width: 56px" aria-label="Log")
        tbody
          tr(
            v-for="(g, i) in groups"
            :key="g.id"
            :class="{ pick: by in DRILL }"
            @click="drill(g.id)"
          )
            td
              i.key(:class="`s${Math.min(i, 5) + 1}`")
              ModelName(v-if="by === 'model'" :id="g.id")
              template(v-else) {{ g.name }}
            td.r(v-for="(v, n) in figures(g.sum)" :key="n") {{ v }}
            td.r(v-if="by in DRILL")
              q-btn.icon.small(
                flat
                :icon="symOutlinedReceiptLong"
                :to="{ path: '/log', query: { [by]: g.id } }"
                aria-label="Its requests in the log"
                @click.stop
              )
        tfoot
          tr
            td {{ groups.length }} in all
            td.r(v-for="(v, n) in figures(all)" :key="n") {{ v }}
            td(v-if="by in DRILL")

    .empty(v-if="!sums.length") Nothing came through in this range.
</template>

<script setup lang="ts">
import { computed, reactive, ref, shallowRef, watch } from 'vue'
import { exportFile } from 'quasar'
import {
  symOutlinedDownload,
  symOutlinedReceiptLong,
} from '@quasar/extras/material-symbols-outlined'
import BarChart from '@/components/BarChart.vue'
import FilterChip from '@/components/FilterChip.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import SpeedPanel from '@/components/SpeedPanel.vue'
import { count, dollars, money, rate, secs, share, short, whole } from '@/format'
import { grouped } from '@/grouped'
import { fetchSpeeds, fetchSums, split, tokens, total } from '@/stores/analytics'
import type { Point, Sum } from '@/stores/analytics'
import { config, credentialName, folderOf, keyName } from '@/stores/config'
import { DAY, RANGES, spanOf, stretches, type Range } from '@/timeline'

const SEG = { unelevated: true, toggleColor: 'white', toggleTextColor: 'dark' }

const METRICS = { requests: 'Requests', tokens: 'Tokens', cost: 'Cost', speed: 'Speed' }

const GROUPS = {
  key: 'Key',
  model: 'Model',
  pivot: 'Key × model',
  credential: 'Credential',
  folder: 'Folder',
  client: 'Client',
}

// Where a sum belongs under each grouping, and how that reads. The server groups by key,
// model, credential and client, in that order; the pivot's columns are keys.
const UNDER: Record<keyof typeof GROUPS, [(s: Sum) => string, (id: string) => string]> = {
  key: [s => s.group[0]!, keyName],
  pivot: [s => s.group[0]!, keyName],
  model: [s => s.group[1]!, id => id],
  credential: [s => s.group[2]!, credentialName],
  folder: [s => folderOf(s.group[1]!), id => id || 'no folder'],
  client: [s => s.group[3]!, id => id || 'not recorded'],
}

// The same groupings, for the speed of each answer.
const SPEED_UNDER: Record<keyof typeof GROUPS, (p: Point) => string> = {
  key: p => p.key,
  pivot: p => p.model,
  model: p => p.model,
  credential: p => p.credential,
  folder: p => folderOf(p.model),
  client: p => p.client,
}

// A row picked narrows the page to it, and the table turns to what it is made of: a key's
// models, a model's credentials, a credential's models.
const DRILL = { key: 'model', model: 'credential', credential: 'model' } as const

// what the CSV has of a group
const COUNTED = ['requests', 'errors', 'input', 'output', 'cacheRead', 'cacheWrite'] as const
const COLUMNS = [...COUNTED, 'reasoning', 'cost', 'ttft', 'duration', 'speed'] as const

const SPENT = ['Input', 'Cached %', 'Output', 'Reasoning']
const FIGURES = ['Requests', 'Errors', ...SPENT, 'Cost $', 'First byte', 'Duration', 'Tok/s']

const range = ref<Range>('7d'),
  by = ref<keyof typeof GROUPS>('model'),
  metric = ref<keyof typeof METRICS>('cost')

const today = new Date().toLocaleDateString('sv') // 2026-12-20
const custom = reactive({ from: today, to: today }),
  only = reactive({ key: '', model: '', credential: '' })

const sums = shallowRef<Sum[]>([]),
  points = shallowRef<Point[]>([])

// The range as times, and the length of a bar.
const span = computed(() => spanOf(range.value, custom))

// What each filter offers.
const choices = computed(() => ({
  key: config.keys.map(k => ({ value: k.id, label: k.name })),
  model: config.models.map(m => ({ value: m.id, label: m.id })),
  credential: config.credentials.map(c => ({ value: c.id, label: c.name })),
}))

const all = computed(() => total(sums.value))

const per = computed(() => {
  if (metric.value === 'speed')
    return 'Tokens a second, while each answer was being written. Pick a row to see its own.'

  return span.value.size < DAY ? 'per\xa0hour' : 'per\xa0day'
})

function options(labels: Record<string, string>) {
  return Object.entries(labels).map(([value, label]) => ({ value, label }))
}

function pick(s: Sum) {
  if (metric.value === 'requests') return s.requests
  if (metric.value === 'speed') return s.speed
  return metric.value === 'tokens' ? tokens(s) : s.cost
}

// A cost is in cents, or finer on a chart that ends below a dollar.
function say(n: number, top = 1) {
  if (!n) return '–'
  if (metric.value === 'requests' || metric.value === 'speed') return whole(n)
  if (metric.value === 'tokens') return short(n)

  return dollars(n, 2 - Math.min(Math.floor(Math.log10(top)), 0))
}

// ranked splits the sums by what under gives each, the group with the most of the metric
// first.
function ranked(under: (s: Sum) => string, name: (id: string) => string) {
  const list = split(sums.value, under).sort((a, b) => pick(b) - pick(a))
  return list.map(sum => ({ id: sum.group[0]!, name: name(sum.group[0]!), sum }))
}

const groups = computed(() => ranked(...UNDER[by.value]))

// The pivot has a row for every model and a column for every key.
const models = computed(() => ranked(...UNDER.model))

// A cell is the total of its sums: a speed does not add up.
const cells = computed(() => {
  const at = grouped(sums.value, s => `${s.group[1]} ${s.group[0]}`)
  return new Map([...at].map(([k, list]) => [k, pick(total(list))]))
})

function cell(model: string, key: string) {
  return cells.value.get(`${model} ${key}`) ?? 0
}

// The larger a cell against the largest, the deeper its tint.
function heat(n: number) {
  const part = n / Math.max(...cells.value.values())
  const depth = [0.02, 0.1, 0.3, 0.6].filter(edge => part > edge).length

  return depth ? `heat-${depth}` : ''
}

// The chart draws the top five and the rest as one.
const series = computed(() => {
  const top = groups.value.slice(0, 5).map(g => g.name),
    rest = groups.value.length - 5

  return rest > 0 ? [...top, count(rest, 'other')] : top
})

const bars = computed(() => {
  const byStart = grouped(sums.value, s => s.t)
  const top = groups.value.slice(0, 5).map(g => g.id)

  return stretches(span.value).map(stretch => {
    const values = series.value.map(() => 0)

    for (const s of byStart.get(stretch.t) ?? []) {
      const k = top.indexOf(UNDER[by.value][0](s))
      values[k < 0 ? 5 : k]! += pick(s)
    }

    return { ...stretch, values }
  })
})

// Input counts only what was not cached: the prompt is the three together.
function cached(s: Sum) {
  const prompt = s.input + s.cacheRead + s.cacheWrite
  return prompt ? share(s.cacheRead, prompt) : '–'
}

function figures(s: Sum) {
  const counts = [whole(s.requests), share(s.errors, s.requests)]
  const spent = [short(s.input), cached(s), short(s.output), short(s.reasoning)]
  const times = [secs(s.ttft, 2), secs(s.duration), rate(s.speed)]

  return [...counts, ...spent, dollars(s.cost, 2), ...times]
}

function drill(id: string) {
  if (!(by.value in DRILL)) return

  const was = by.value as keyof typeof DRILL
  only[was] = id
  by.value = DRILL[was]
}

function download() {
  const lines = groups.value.map(g => {
    const name = `"${g.name.replaceAll('"', '""')}"`
    const figures = COLUMNS.map(c => (c === 'cost' ? g.sum.cost.toFixed(4) : Math.round(g.sum[c])))

    return [name, ...figures].join(',')
  })

  const csv = [`group,${COLUMNS.join(',')}`, ...lines].join('\n')
  exportFile(`gyrouter-${by.value}-${range.value}.csv`, csv, 'text/csv')
}

async function load() {
  const { from, to, size } = span.value
  const by = 'key,model,credential,client'

  sums.value = await fetchSums(from, to, by, `${size / 1000}s`, only)
}

async function loadSpeeds() {
  if (metric.value !== 'speed') return
  points.value = await fetchSpeeds(span.value.from, span.value.to, only)
}

watch([span, only], () => void load(), { immediate: true })
watch([span, only, metric], () => void loadSpeeds())
</script>

<style lang="sass" scoped>
.tools
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: 8px
  min-height: 44px
  padding: 6px 20px
  border-bottom: 1px solid var(--line)

.legend
  display: flex
  flex-wrap: wrap
  gap: 4px 16px
  margin-left: auto
  font-size: 12px
  line-height: 16px
  white-space: nowrap

.grid .key
  vertical-align: -1px

@media (max-width: 760px)
  .tools > .lane
    flex-wrap: wrap
    gap: 4px

  .sec > header > .hint
    order: 0
    flex-basis: auto

  .legend
    margin-left: 0

  .grid
    min-width: 900px
</style>
