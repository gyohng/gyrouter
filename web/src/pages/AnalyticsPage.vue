<template lang="pug">
q-page.page.narrow
  PageBar(title="Analytics")
    .figs.gt-xs
      span
        b {{ whole(all.requests) }}
        | requests
      span
        b {{ share(all.errors, all.requests) }}
        | errors
      span
        b ${{ all.cost.toFixed(2) }}
        | at list prices
    q-btn(:icon="symOutlinedDownload" label="CSV" @click="download")

  .pane
    .tools
      .lane
        span.hint Range
        q-btn-toggle.seg(v-model="range" :options="options(RANGES)" v-bind="SEG")
        template(v-if="range === 'custom'")
          q-input(v-model="custom.from" type="date" aria-label="From" outlined dense)
          q-input(v-model="custom.to" type="date" aria-label="To" outlined dense)
      .lane
        span.hint Group by
        q-btn-toggle.seg(v-model="by" :options="options(GROUPS)" v-bind="SEG")
      .lane
        span.hint Metric
        q-btn-toggle.seg(v-model="metric" :options="options(METRICS)" v-bind="SEG")

    section.sec
      header
        h2 {{ METRICS[metric] }} per {{ span.size < DAY ? 'hour' : 'day' }}
        .legend
          span(v-for="(name, k) in series" :key="name")
            i.key(:class="`s${k + 1}`")
            | {{ name }}
      BarChart(:bars="bars" :series="series" :say="say")

    .overflow-auto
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
        tbody
          tr(v-for="(g, i) in groups" :key="g.id")
            td
              i.key(:class="`s${Math.min(i, 5) + 1}`")
              ModelName(v-if="by === 'model'" :id="g.id")
              template(v-else) {{ g.name }}
            td.r(v-for="(v, n) in figures(g.sum)" :key="n") {{ v }}
        tfoot
          tr
            td {{ groups.length }} in all
            td.r(v-for="(v, n) in figures(all)" :key="n") {{ v }}

    .empty(v-if="!sums.length") Nothing came through in this range.
</template>

<script setup lang="ts">
import { computed, reactive, ref, shallowRef, watch } from 'vue'
import { exportFile } from 'quasar'
import { symOutlinedDownload } from '@quasar/extras/material-symbols-outlined'
import BarChart from '@/components/BarChart.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import { count, dollars, secs, share, short, whole } from '@/format'
import { fetchSums, split, tokens, total, type Sum } from '@/stores/analytics'
import { credentialName, folderOf, keyName } from '@/stores/config'

const HOUR = 3_600_000,
  DAY = 24 * HOUR

const SEG = { unelevated: true, toggleColor: 'white', toggleTextColor: 'dark' }

const RANGES = { today: 'Today', '24h': '24h', '7d': '7d', '30d': '30d', custom: 'Custom' }
const METRICS = { requests: 'Requests', tokens: 'Tokens', cost: 'Cost' }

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

// what the CSV has of a group
const COUNTED = ['requests', 'errors', 'input', 'output', 'cacheRead', 'cacheWrite'] as const
const COLUMNS = [...COUNTED, 'reasoning', 'cost', 'ttft', 'duration'] as const

const SPENT = ['Input', 'Cached', 'Output', 'Reasoning']
const FIGURES = ['Requests', 'Errors', ...SPENT, 'Cost $', 'First byte', 'Duration']

const day = new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric' }),
  weekday = new Intl.DateTimeFormat('en', { weekday: 'short', month: 'short', day: 'numeric' })

const range = ref<keyof typeof RANGES>('7d'),
  by = ref<keyof typeof GROUPS>('model'),
  metric = ref<keyof typeof METRICS>('cost')

const today = new Date().toLocaleDateString('sv') // 2026-12-20
const custom = reactive({ from: today, to: today })

const sums = shallowRef<Sum[]>([])

// The range as times, and the length of a bar. A day begins at this browser's midnight.
const span = computed(() => {
  const now = Date.now(),
    midnight = new Date().setHours(0, 0, 0, 0)

  if (range.value === 'today') return { from: midnight, to: now, size: HOUR }
  if (range.value === '24h') return { from: now - (now % HOUR) - 23 * HOUR, to: now, size: HOUR }
  if (range.value === '7d') return { from: midnight - 6 * DAY, to: now, size: DAY }
  if (range.value === '30d') return { from: midnight - 29 * DAY, to: now, size: DAY }

  const from = new Date(`${custom.from}T00:00`).getTime(),
    to = new Date(`${custom.to}T00:00`).getTime() + DAY

  return { from, to, size: to - from > 2 * DAY ? DAY : HOUR }
})

const all = computed(() => total(sums.value))

function options(labels: Record<string, string>) {
  return Object.entries(labels).map(([value, label]) => ({ value, label }))
}

function pick(s: Sum) {
  if (metric.value === 'requests') return s.requests
  return metric.value === 'tokens' ? tokens(s) : s.cost
}

function say(n: number) {
  if (!n) return '–'
  if (metric.value === 'requests') return whole(n)
  return metric.value === 'tokens' ? short(n) : n.toFixed(2)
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

const cells = computed(() => {
  const at = new Map<string, number>()

  for (const s of sums.value) {
    const k = `${s.group[1]} ${s.group[0]}`
    at.set(k, (at.get(k) ?? 0) + pick(s))
  }

  return at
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
  const { from, to, size } = span.value
  const byStart = Map.groupBy(sums.value, s => s.t)
  const top = groups.value.slice(0, 5).map(g => g.id)

  return Array.from({ length: Math.ceil((to - from) / size) }, (_, i) => {
    const t = from + i * size
    const values = series.value.map(() => 0)

    for (const s of byStart.get(t) ?? []) {
      const k = top.indexOf(UNDER[by.value][0](s))
      values[k < 0 ? 5 : k]! += pick(s)
    }

    return { t, values, title: title(t), tick: tick(t, i) }
  })
})

function title(t: number) {
  const hour = `${String(new Date(t).getHours()).padStart(2, '0')}:00`
  return span.value.size < DAY ? `${weekday.format(t)}, ${hour}` : weekday.format(t)
}

// A label under some of the bars: every fourth hour, every fifth day, and each new month.
function tick(t: number, i: number) {
  const d = new Date(t)
  const isLong = span.value.to - span.value.from > 10 * DAY

  if (span.value.size < DAY) return d.getHours() % 4 ? '' : `${d.getHours()}:00`
  if (i === 0 || d.getDate() === 1) return day.format(t)
  return isLong && i % 5 ? '' : String(d.getDate())
}

function figures(s: Sum) {
  const counts = [whole(s.requests), share(s.errors, s.requests)]
  const spent = [s.input, s.cacheRead, s.output, s.reasoning].map(short)

  return [...counts, ...spent, dollars(s.cost, 2), secs(s.ttft, 2), secs(s.duration)]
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
  sums.value = await fetchSums(from, to, 'key,model,credential,client', `${size / 1000}s`)
}

watch(span, () => void load(), { immediate: true })
</script>

<style lang="sass" scoped>
.tools
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: 8px 24px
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
  .sec > header
    flex-wrap: wrap

  .legend
    margin-left: 0

  .grid
    min-width: 720px
</style>
