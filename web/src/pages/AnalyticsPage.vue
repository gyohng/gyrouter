<template lang="pug">
q-page.page
  PageBar(title="Analytics")
    .figs(:class="{ stale: isReading || failure }")
      span
        b {{ whole(all.requests) }}
        | {{ all.requests === 1 ? 'request' : 'requests' }}
        em(v-if="was" :title="since") {{ against(all.requests, was.requests) }}
      span
        b {{ share(all.errors, all.requests) }}
        router-link.to(v-if="all.errors" :to="failed()" title="The failed requests in the log") errors
        template(v-else) errors
      span.gt-sm(title="The share of the prompt read from a cache")
        b {{ cached(all) }}
        | cached
      span(title="At list prices")
        b {{ money(all.cost) }}
        | cost
        em(v-if="was?.cost" :title="since") {{ against(all.cost, was.cost) }}
    q-btn-toggle.seg(
      :model-value="range"
      :options="options(RANGES)"
      v-bind="SEG"
      @update:model-value="pickRange"
    )

  .pane
    .tools
      span.hint.gt-xs By
      q-btn-toggle.seg(
        :model-value="shownBy"
        :options="groupings"
        aria-label="Group by"
        v-bind="SEG"
        @update:model-value="keep('by', (by = $event))"
      )
      .lane(v-if="range === 'custom'")
        q-input(v-model="custom.from" type="date" aria-label="From" outlined dense)
        span.dim to
        q-input(v-model="custom.to" type="date" aria-label="To" outlined dense)
      .lane.push
        FilterChip(
          v-model="only.key"
          label="Any key"
          :options="choices.key"
          :seen="sums.map(s => s.group[0]!)"
          :name-of="keyName"
        )
        q-btn.icon.small(
          v-if="key"
          flat
          :icon="symOutlinedEdit"
          :title="`Edit ${key.name}: its models and limits`"
          aria-label="Edit the key"
          @click="editing = key"
        )
        FilterChip(
          v-model="only.model"
          label="Any model"
          :options="choices.model"
          :seen="sums.map(s => s.group[1]!)"
        )
        q-btn.icon.small(
          v-if="modelOf(only.model)"
          flat
          :icon="symOutlinedEdit"
          title="Edit the model"
          aria-label="Edit the model"
          :to="{ path: '/models', query: { model: only.model } }"
        )
        FilterChip(
          v-model="only.credential"
          label="Any credential"
          :options="choices.credential"
          :seen="sums.map(s => s.group[2]!)"
          :name-of="credentialName"
        )
        q-btn.icon.small(
          v-if="credentialOf(only.credential)"
          flat
          :icon="symOutlinedEdit"
          title="Edit the credential"
          aria-label="Edit the credential"
          :to="{ path: '/credentials', query: { id: only.credential } }"
        )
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
          @update:model-value="keep('metric', $event)"
        )
        span.hint(:class="{ 'text-no-wrap': metric !== 'speed' }") {{ per }}
        .legend(v-if="metric !== 'speed'")
          component.ellipsis(
            v-for="(name, k) in series"
            :key="name"
            :is="isPickable(k) ? 'button' : 'span'"
            :type="isPickable(k) ? 'button' : undefined"
            :title="name"
            @click="$event.detail < 2 && isPickable(k) && single(groups[k]!.id)"
          )
            i.key(:class="`s${k + 1}`")
            | {{ name }}

      BarChart(
        v-if="metric !== 'speed'"
        :class="{ stale: isReading || failure }"
        :bars="bars"
        :series="series"
        :say="say"
        :opens="opens"
        @open="open"
      )
      div(v-else-if="speeds.points.length" :class="{ stale: isReading || failure }")
        SpeedPanel(
          v-bind="speeds"
          :stretches="stretches(drawn)"
          :size="drawn.size"
          :title="GROUPS[speedBy]"
          :group="SPEED_UNDER[speedBy]"
          :label="UNDER[speedBy][1]"
          :opens="opens"
          @open="open"
        )
      p.dim.late(v-else-if="sums.length && isReading") Reading…
      p.dim(v-else-if="sums.length") No answer in this range wrote anything.

      p.hint.row.items-center.q-gutter-x-sm(v-if="metric === 'cost' && nowPriced.length")
        span {{ nowPriced.length > 3 ? count(nowPriced.length, 'model') : nowPriced.join(', ') }} had no price at the time of some requests.
        q-btn.small(label="Count them at today's price" @click="countNow")
      p.hint(v-if="metric === 'cost' && unpriced.length")
        | The cost is incomplete. These have no price:
        template(v-for="(id, i) in unpriced.slice(0, 4)" :key="id")
          | {{ i ? ', ' : ' ' }}
          router-link(:to="{ path: '/models', query: { model: id, price: '' } }") {{ id }}
        | {{ unpriced.length > 4 ? ` and ${count(unpriced.length - 4, 'other')}` : '' }}
      p.hint(v-if="metric === 'cost' && covered")
        | {{ money(covered) }} of this is at list prices only: subscriptions, local servers and free models are not billed by the token.
      p.hint(v-if="metric !== 'speed' && members.length > 1")
        | Answered by {{ members.join(', ') }}.
      p.hint(v-if="metric !== 'speed' && by !== 'model' && askers.length > 1")
        | Asked for as {{ askers.join(', ') }}.
      p.hint(v-if="metric !== 'speed' && by === 'credential' && all.fellBack")
        router-link(:to="{ path: '/log', query: logged({ outcome: 'fellback' }) }")
          | {{ count(all.fellBack, 'request') }}
        |
        | got an answer only from a later target. Those before it had failed or were cooling down, which is not among the errors here.
      p.hint(v-if="isCut")
        | Requests are kept for
        |
        router-link(to="/settings#keep-requests") {{ count(config.settings.log.days, 'day') }}
        | : what came before that is not counted here.

    .overflow-auto(v-if="metric !== 'speed'" :class="{ stale: isReading || failure }")
      KeyUsage(
        v-if="by === 'keys' && sums.length"
        v-model:order="order"
        :sums="sums"
        :times="bars.map(b => b.t)"
        :figures="figures"
        :pick="pick"
        :say="say"
        :colour="colour"
        :log-of="logOf"
        @edit="editing = $event"
      )

      FlowMap(
        v-else-if="by === 'flow' && sums.length"
        :sums="sums"
        :pick="pick"
        :say="say"
        :names="SIDES.map(side => UNDER[side][1])"
        :colour="colour"
        @pick="narrow"
      )

      table.grid.dense.pivot(
        v-else-if="by === 'pivot'"
        :style="{ minWidth: `${breadth.table}px` }"
      )
        thead
          tr
            th(scope="col" :style="{ width: `${breadth.name}px` }") Model
            th.r(v-for="k in groups" :key="k.id" scope="col") {{ k.name }}
            th.r(scope="col" :style="{ width: `${breadth.all}px` }") All keys
        tbody
          tr(v-for="m in models" :key="m.id")
            td
              ModelName(:id="m.id" :title="m.id")
            td.r(v-for="k in groups" :key="k.id" :class="heat(cell(m.id, k.id))")
              router-link.to(
                v-if="cells.has(`${m.id} ${k.id}`)"
                :to="logOf(k.id, m.id)"
                :title="detail(m.id, k)"
              ) {{ say(cell(m.id, k.id)) }}
              template(v-else) –
            td.r {{ say(pick(m.sum)) }}
        tfoot
          tr
            td All models
            td.r(v-for="k in groups" :key="k.id") {{ say(pick(k.sum)) }}
            td.r {{ say(pick(all)) }}

      table.grid.dense(
        v-else-if="by !== 'keys' && by !== 'flow'"
        :class="{ models: by === 'model' }"
      )
        thead
          tr
            SortHead(v-model="order" name="" :title="GROUPS[by]")
            SortHead(v-for="f in figures" :key="f.name" v-model="order" :name="f.name")
            th(v-if="by in DRILL" scope="col" style="width: 52px" aria-label="Log")
        tbody(v-walk)
          tr(
            v-for="g in lines"
            :key="g.id"
            :class="{ pick: g.id && by in DRILL }"
            @click="$event.detail > 1 || drill(g.id)"
          )
            td
              i.key(:class="colour(g.id)")
              ModelName(v-if="by === 'model'" :id="g.id" :title="g.id")
              span(v-else :title="g.name") {{ g.name }}
            td.r(v-for="f in figures" :key="f.name")
              router-link.to(
                v-if="f.name === 'Errors' && g.sum.errors && g.id && by in DRILL"
                :to="failed(g.id)"
                title="The failed requests in the log"
                @click.stop
              ) {{ f.say(g.sum) }}
              template(v-else) {{ f.say(g.sum) }}
            td.r(v-if="by in DRILL")
              q-btn.icon.small(
                v-if="g.id"
                flat
                :icon="symOutlinedReceiptLong"
                :to="{ path: '/log', query: narrowed(g.id) }"
                aria-label="Its requests in the log"
                @click.stop
              )
        tfoot(v-if="groups.length")
          tr
            td {{ groups.length }} in all
            td.r(v-for="f in figures" :key="f.name") {{ f.say(all) }}
            td(v-if="by in DRILL")

    .empty.late(v-if="isReading && !sums.length") Reading…
    .empty(v-else-if="failure")
      | {{ failure }}
      q-btn(label="Try again" @click="load")
    .empty(v-else-if="!sums.length")
      span Nothing {{ isFiltered ? 'like that ' : '' }}came through in this range.
      .lane
        q-btn(v-if="!state.logged" color="dark" v-bind="nextStep")
        q-btn(v-else-if="range !== '30d'" label="Look back 30d" @click="range = '30d'")
        q-btn(v-if="isFiltered" label="Clear the filters" @click="clear")

  KeyDialog(
    v-if="editing"
    :key="editing.id"
    :item="editing"
    @made="offer($event)"
    @copy="editing = $event"
    @done="editing = undefined"
  )
</template>

<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter, type LocationQuery } from 'vue-router'
import { exportFile, Screen } from 'quasar'
import {
  symOutlinedDownload,
  symOutlinedEdit,
  symOutlinedReceiptLong,
} from '@quasar/extras/material-symbols-outlined'
import { attempt } from '@/attempt'
import BarChart from '@/components/BarChart.vue'
import FlowMap from '@/components/FlowMap.vue'
import FilterChip from '@/components/FilterChip.vue'
import KeyDialog from '@/components/KeyDialog.vue'
import KeyUsage, { type Figure } from '@/components/KeyUsage.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import SortHead from '@/components/SortHead.vue'
import SpeedPanel from '@/components/SpeedPanel.vue'
import { against, ago, count, dollars, moment, money, rate } from '@/format'
import { secs, share, short, whole } from '@/format'
import { grouped } from '@/grouped'
import { useOffer } from '@/offer'
import { arranged, type Order } from '@/order'
import { added, addedSpeeds, fetchSpeeds, fetchSums, priceNow } from '@/stores/analytics'
import { amounts, prompt, split, tokens, total } from '@/stores/analytics'
import type { Cut, Only, Point, Speeds, Sum } from '@/stores/analytics'
import { caughtUp, follow, lapse } from '@/stores/arrivals'
import {
  config,
  credentialName,
  credentialOf,
  credentialsByName,
  folderOf,
  isPaid,
  keyChoices,
  keyName,
  modelOf,
  modelsByName,
  type Key,
} from '@/stores/config'
import { WINDOWS, type Request } from '@/stores/log'
import { nextStep, now, state } from '@/stores/state'
import { before, DAY, HOUR, middle, RANGES, spanOf, stretches } from '@/timeline'
import type { Range, Span } from '@/timeline'
import { vWalk } from '@/walk'

const SEG = { unelevated: true, toggleColor: 'white', toggleTextColor: 'dark' }

const NONE: Speeds = { each: 1, points: [] }

const METRICS = { requests: 'Requests', tokens: 'Tokens', cost: 'Cost', speed: 'Speed' }

const GROUPS = {
  keys: 'Key + models',
  flow: 'Flow',
  key: 'Key',
  model: 'Model',
  pivot: 'Key × model',
  credential: 'Credential',
  folder: 'Folder',
  client: 'Client',
}

// Where a sum belongs under each grouping, and how that reads. The server groups by key,
// model, credential and client, in that order; the pivot's columns are keys, and the parts of
// each key are models.
const UNDER: Record<keyof typeof GROUPS, [(s: Sum) => string, (id: string) => string]> = {
  key: [s => s.group[0]!, keyName],
  pivot: [s => s.group[0]!, keyName],
  keys: [s => s.group[1]!, id => id],
  flow: [s => s.group[0]!, keyName],
  model: [s => s.group[1]!, id => id],
  credential: [s => s.group[2]!, id => (id ? credentialName(id) : 'none reached')],
  folder: [s => folderOf(s.group[1]!), id => id || 'no folder'],
  client: [s => s.group[3]!, id => id || 'not recorded'],
}

// The same groupings, for the speed of each answer.
const SPEED_UNDER = {
  key: (p: Point) => p.key,
  model: (p: Point) => p.model,
  credential: (p: Point) => p.credential,
  folder: (p: Point) => folderOf(p.model),
  client: (p: Point) => p.client,
}

// A row picked narrows the page to it, and the table turns to what it is made of: a key's
// models, a model's credentials, a credential's models.
const DRILL = { key: 'model', model: 'credential', credential: 'model' } as const

// what the CSV has of a group
const COUNTED = ['requests', 'errors', 'input', 'output', 'cacheRead', 'cacheWrite'] as const
const COLUMNS = [...COUNTED, 'reasoning', 'cost', 'ttft', 'duration', 'speed'] as const

// The table's columns: what each is ordered by, and says.
const cached = (s: Sum) => (prompt(s) ? share(s.cacheRead, prompt(s)) : '–')

const FIGURES: Figure[] = [
  { name: 'Requests', of: s => s.requests, say: s => whole(s.requests) },
  { name: 'Errors', of: s => s.errors / s.requests, say: s => share(s.errors, s.requests) },
  { name: 'Tokens', of: tokens, say: s => short(tokens(s)) },
  { name: 'Input', of: prompt, say: s => short(prompt(s)) },
  { name: 'Cached %', of: s => (prompt(s) ? s.cacheRead / prompt(s) : undefined), say: cached },
  { name: 'Output', of: s => s.output, say: s => short(s.output) },
  { name: 'Reasoning', of: s => s.reasoning, say: s => short(s.reasoning) },
  { name: 'Cost $', of: s => s.cost, say: s => dollars(s.cost, 2) },
  { name: 'First byte', of: s => s.ttft || undefined, say: s => secs(s.ttft, 2) },
  { name: 'Duration', of: s => s.duration || undefined, say: s => secs(s.duration) },
  { name: 'Tok/s', of: s => s.speed || undefined, say: s => rate(s.speed) },
  { name: 'Last used', of: s => s.last, say: s => ago(now.value - s.last), note: 'In this range' },
]

const USED = ['Requests', 'Errors', 'Input', 'Cached %', 'Output', 'Tokens', 'Cost $', 'Last used']

const CHARTED = { requests: 'Requests', tokens: 'Tokens', cost: 'Cost $', speed: 'Tok/s' }

// There is room for ten: a chart of tokens has their total here in place of the first byte. A
// phone shows three without scrolling, what the chart is of before the others. On an upright
// tablet the tokens of a key are not told apart.
const figures = computed(() => {
  const spared = ['Last used', metric.value === 'tokens' ? 'First byte' : 'Tokens']
  if (!all.value.reasoning) spared.push('Reasoning')

  const isUpright = Screen.width > 760 && Screen.width <= 940,
    used = USED.filter(name => !(isUpright && ['Input', 'Output'].includes(name)))

  const isShown = (name: string) =>
    by.value === 'keys' ? used.includes(name) : !spared.includes(name)

  const shown = FIGURES.filter(f => isShown(f.name))
  if (Screen.width > 760) return shown

  const first = new Set([CHARTED[metric.value], 'Cost $', 'Requests', 'Errors'])
  const named = [...first].map(name => FIGURES.find(f => f.name === name)!)
  return [...named, ...shown.filter(f => !first.has(f.name))]
})

const route = useRoute(),
  router = useRouter()

const range = ref<Range>('7d'),
  by = ref<keyof typeof GROUPS>('model'),
  metric = ref<keyof typeof METRICS>('cost')

const dated = (t: number) => new Date(t).toLocaleDateString('sv') // 2026-12-20

const today = dated(Date.now())
const custom = reactive({ from: today, to: today }),
  only = reactive({ key: '', model: '', credential: '' })

const isFiltered = computed(() => Object.values(only).some(Boolean))

function clear() {
  Object.assign(only, { key: '', model: '', credential: '' })
}

// What is on show is in the address, for Back and a reload to find it again.
const view = computed(() => {
  const dates = range.value === 'custom' ? custom : {}
  const all = { range: range.value, by: by.value, metric: metric.value, ...only, ...dates }

  return Object.fromEntries(Object.entries(all).filter(([k, v]) => v || k in dates))
})

// among is what was asked for, if it is one of these.
function among<T extends object>(choices: T, asked: unknown, otherwise: keyof T) {
  return String(asked) in choices ? (asked as keyof T) : otherwise
}

// What was picked here last is what the page opens on, where a link does not say otherwise.
type Kept = 'range' | 'by' | 'metric'

function keep(what: Kept, picked: string) {
  if (picked !== 'custom') localStorage.setItem(`analytics.${what}`, picked) // its dates pass
}

function kept(what: Kept) {
  return localStorage.getItem(`analytics.${what}`)
}

function show(asked: LocationQuery) {
  const { key = '', model = '', credential = '', from = today, to = today } = asked

  range.value = among(RANGES, asked.range ?? kept('range'), '7d')
  by.value = among(GROUPS, asked.by ?? kept('by'), 'model')
  metric.value = among(METRICS, asked.metric ?? kept('metric'), 'cost')

  Object.assign(custom, { from, to })
  Object.assign(only, { key, model, credential })
}

show(route.query)

const sums = shallowRef<Sum[]>([]),
  speeds = shallowRef<Speeds>(NONE),
  isReading = ref(false),
  failure = ref('') // why it could not be read

// The range as times, and the length of a bar.
const span = computed(() => spanOf(range.value, custom))

// Dates of one's own begin with those on show.
function pickRange(to: Range) {
  if (to === 'custom') {
    const { from, to: end } = span.value
    Object.assign(custom, { from: dated(middle(from, span.value)), to: dated(end - 1) })
  }

  range.value = to
  keep('range', to)
}

const cut = computed<Cut>(() => ({
  span: span.value,
  by: ['key', 'model', 'credential', 'client', 'served'],
}))

// What each filter offers.
const choices = computed(() => ({
  key: keyChoices.value,
  model: modelsByName.value.map(m => ({ value: m.id, label: m.id })),
  credential: credentialsByName.value.map(c => ({ value: c.id, label: c.name })),
}))

const key = computed(() => config.keys.find(k => k.id === only.key)),
  editing = ref<Key>()

const offer = useOffer()

const all = computed(() => total(sums.value))

// The same stretch of time before this one, or nothing where the log may not go back to its
// start: that would make any traffic look like growth.
const was = shallowRef<Sum>()

function earlier() {
  return before(span.value, range.value === 'month')
}

const since = computed(() => {
  const { from, to } = earlier()
  return `Against ${moment(from)} to ${moment(to)}: ${amounts(was.value!)}`
})

// The sums on show are of the span before until those of a new one have come, and while a date is
// being typed.
const drawn = computed<Span>(was => {
  const isHeld = isReading.value || Number.isNaN(span.value.from)
  return was && isHeld ? was : span.value
})

const per = computed(() => {
  if (metric.value === 'speed')
    return 'Tokens a second, while each answer was being written. Pick a row to see its own.'

  return drawn.value.size < DAY ? 'per\xa0hour' : 'per\xa0day'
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
  if (metric.value === 'requests') return n % 1 ? '' : whole(n) // of a scale, between two
  if (metric.value === 'speed') return whole(n)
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

// Which models answered for the one shown, as those of a combo do, and by which names it was
// asked for, as one in a combo is.
const members = computed(() => named(4)),
  askers = computed(() => named(1))

function named(column: number) {
  const own = only.model ? sums.value.filter(s => s.group[column]) : []
  const list = split(own, s => s.group[column]!).sort((a, b) => pick(b) - pick(a))
  return list.map(sum => `${sum.group[0]} (${figure(sum)})`)
}

// Beside a name, a cost has to look like one.
function figure(s: Sum) {
  return metric.value === 'cost' ? money(s.cost) : say(pick(s))
}

const isCut = computed(() => {
  const { days } = config.settings.log
  return days > 0 && span.value.from < now.value - days * DAY
})

// A speed is not of a key and a model at once.
const groupings = computed(() =>
  options(GROUPS).filter(o => metric.value !== 'speed' || o.value in SPEED_UNDER)
)
const speedBy = computed(() => {
  if (by.value === 'keys') return 'model'
  return by.value === 'pivot' || by.value === 'flow' ? 'key' : by.value
})
const shownBy = computed(() => (metric.value === 'speed' ? speedBy.value : by.value))

// The pivot has a row for every model and a column for every key.
const models = computed(() => ranked(...UNDER.model))

// A phone or a small tablet shows a name and three keys beside it. The last column has the page's margin too.
const breadth = computed(() => {
  const isNarrow = Screen.width < 1024,
    name = isNarrow ? 150 : Screen.width < 1200 ? 220 : 320,
    each = isNarrow ? 68 : 76,
    all = each + 14,
    least = name + each * groups.value.length + all

  return { name, all, table: Math.max(isNarrow ? 0 : 950, least) }
})

// The models whose use the costs leave out, the most used first. A price counts from when it is
// set, unless it is told to count before, and is that of the model that answered.
const uncounted = computed(() => {
  const isPriceless = ({ uncosted, group: [, , account, , served] }: Sum) =>
    uncosted && modelOf(served) && isPaid(account!, served!)
  const free = sums.value.filter(s => isPriceless(s))
  const list = split(free, s => s.group[4]!)

  return list.sort((a, b) => tokens(b) - tokens(a)).map(s => s.group[0]!)
})

const hasPrice = (id: string) => {
  const { input, output } = modelOf(id)!.meta.price
  return input + output > 0
}
const unpriced = computed(() => uncounted.value.filter(id => !hasPrice(id))),
  nowPriced = computed(() => uncounted.value.filter(hasPrice))

async function countNow() {
  if (await attempt(() => priceNow(nowPriced.value))) await load()
}

// What the plans have answered, which no bill will show.
const covered = computed(() => {
  const isPlan = ([, , account, , served]: string[]) =>
    !!credentialOf(account) && !isPaid(account!, served!)
  const plans = sums.value.filter(s => isPlan(s.group))
  return total(plans).cost
})

// A cell is the total of its sums: a speed does not add up.
const cells = computed(() => {
  const at = grouped(sums.value, s => `${s.group[1]} ${s.group[0]}`)
  return new Map([...at].map(([k, list]) => [k, total(list)]))
})

function cell(model: string, key: string) {
  const sum = cells.value.get(`${model} ${key}`)
  return sum ? pick(sum) : 0
}

// All there is to a cell, whichever of it the table is showing.
function detail(model: string, { id, name }: { id: string; name: string }) {
  return `${name}, ${model}\n${amounts(cells.value.get(`${model} ${id}`)!)}`
}

const hottest = computed(() => Math.max(...[...cells.value.values()].map(pick)))

// The larger a cell against the largest, the deeper its tint.
function heat(n: number) {
  const part = n / hottest.value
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

  return stretches(drawn.value).map(stretch => {
    const values = series.value.map(() => 0)

    for (const s of byStart.get(stretch.t) ?? []) {
      const k = top.indexOf(UNDER[by.value][0](s))
      values[k < 0 ? 5 : k]! += pick(s)
    }

    return { ...stretch, values }
  })
})

// The colour the chart has for one of its groups.
function colour(id: string) {
  const k = groups.value.findIndex(g => g.id === id)
  return `s${Math.min(k, 5) + 1}`
}

// The table goes by the metric on the chart until a column is picked.
const order = ref<Order>(byMetric())

function byMetric(): Order {
  return { by: CHARTED[metric.value], isUp: false }
}

// Each key with each of its models, for two columns of the CSV.
const pairs = computed(() =>
  ranked(
    s => `${s.group[0]}\n${s.group[1]}`,
    id => id.replace(/.*(?=\n)/, key => keyName(key))
  )
)

const lines = computed(() => {
  if (['keys', 'pivot', 'flow'].includes(shownBy.value)) return pairs.value

  const figure = FIGURES.find(f => f.name === order.value.by)
  return arranged(
    groups.value,
    order.value,
    g => g.name,
    g => figure!.of(g.sum)
  )
})

// What the flow runs between. One picked narrows the page to it, and picked again no longer does.
const SIDES = ['key', 'model', 'credential'] as const

function narrow(side: number, id: string) {
  const name = SIDES[side]!,
    picked = only[name] === id ? '' : id

  void router.push({ query: filled({ ...view.value, [name]: picked }) })
}

// A name in the legend leads where its row does, or, where the rows are of something else, narrows
// the page to it. The rest have no one id, and neither folders nor clients can be narrowed to.
const LEGEND: Partial<Record<keyof typeof GROUPS, number>> = { keys: 1, flow: 0, pivot: 0 }

function isPickable(k: number) {
  return k < 5 && !!groups.value[k]?.id && (by.value in LEGEND || by.value in DRILL)
}

function single(id: string) {
  const side = LEGEND[by.value]
  if (side === undefined) drill(id)
  else narrow(side, id)
}

function drill(id: string) {
  if (!id || !(by.value in DRILL)) return

  const was = by.value as keyof typeof DRILL
  void router.push({ query: { ...view.value, [was]: id, by: DRILL[was] } })
}

const opens = computed(() =>
  drawn.value.size === DAY ? 'Click for its hours' : 'Click for its requests'
)

// A day on the chart opens as the range, hour by hour, and an hour in the log, on the row the
// speeds are narrowed to.
function open(t: number, row = '') {
  const { size } = drawn.value,
    date = dated(middle(t, drawn.value)),
    days = { from: date, to: date }

  if (size === DAY) void router.push({ query: { ...view.value, range: 'custom', ...days } })
  else {
    const picked = row && speedBy.value in DRILL ? { [speedBy.value]: row } : {}
    const query = filled({ ...only, ...picked, span: `${t}-${t + size}` })
    void router.push({ path: '/log', query })
  }
}

function filled(query: Record<string, string>) {
  return Object.fromEntries(Object.entries(query).filter(([, v]) => v))
}

// The log is opened on the row, within what the page is narrowed to and the days it shows.
function narrowed(id: string) {
  return logged(id ? { [by.value]: id } : {})
}

function logOf(key: string, model = '', outcome = '') {
  return { path: '/log', query: logged({ key, model: model || only.model, outcome }) }
}

function logged(more: Record<string, string>) {
  const { from, to } = span.value,
    picked = { ...only, ...more }

  if (range.value in WINDOWS) return filled({ ...picked, window: range.value })
  return filled({ ...picked, span: `${from}-${to}` })
}

// Those of a row that failed, or of the whole page.
function failed(id = '') {
  return { path: '/log', query: { ...narrowed(id), outcome: 'failed' } }
}

function download() {
  const rows = lines.value.map(g => {
    const names = g.name.split('\n').map(n => `"${n.replaceAll('"', '""')}"`)
    const sum = { ...g.sum, input: prompt(g.sum) }
    const figures = COLUMNS.map(c => (c === 'cost' ? sum.cost.toFixed(4) : Math.round(sum[c])))

    return [...names, ...figures].join(',')
  })

  const head = lines.value === pairs.value ? 'key,model' : shownBy.value,
    csv = [`${head},${COLUMNS.join(',')}`, ...rows].join('\n'),
    { from, to } = span.value,
    name = `gyrouter-${shownBy.value}-${dated(from)}-${dated(to - 1)}.csv`

  // Excel reads accents only behind the mark.
  exportFile(name, csv, { mimeType: 'text/csv', byteOrderMark: '\uFEFF' })
}

// An answer to what was asked before is not shown.
let turn = 0

// The sums stay as they are when it is only the speeds that are missing.
async function load(isSummed = false) {
  const { from, to } = span.value,
    asked = ++turn

  // a date is being typed
  if (Number.isNaN(to - from)) return

  isReading.value = true
  failure.value = ''
  const past = isSummed ? undefined : compare()

  try {
    const [[got, fast], more] = await caughtUp(until =>
      Promise.all([
        isSummed ? undefined : fetchSums(cut.value, only, until),
        metric.value === 'speed' ? fetchSpeeds(span.value, only, until) : NONE,
      ])
    )
    if (asked !== turn) return

    if (got) sums.value = added(got, more, cut.value, only)
    void past?.then(sum => {
      if (asked === turn) was.value = sum
    })
    speeds.value = addedSpeeds(fast, more, span.value, only)
  } catch (e) {
    if (asked !== turn) return

    sums.value = []
    speeds.value = NONE
    failure.value = (e as Error).message
  } finally {
    if (asked === turn) isReading.value = false
  }
}

async function compare() {
  const past = earlier(),
    week = { from: past.from - 7 * DAY, to: past.from, size: 7 * DAY }

  // Just after midnight a few minutes say nothing, and today's go on growing.
  if (past.to - past.from < HOUR) return undefined

  const sumOf = (s: Span, whose: Only) => fetchSums({ span: s, by: [] }, whose, 0).catch(() => [])
  const [got, older] = await Promise.all([sumOf(past, only), sumOf(week, {})])
  return got.length && older.length ? total(got) : undefined
}

// What is on show is counted on, request by request, and read again as the hour or day turns.
function keepUp(rows: Request[]) {
  if (failure.value) return void load()

  sums.value = added(sums.value, rows, cut.value, only)
  if (metric.value === 'speed') speeds.value = addedSpeeds(speeds.value, rows, span.value, only)
}

onUnmounted(follow(keepUp))

watch([span, only, lapse], () => void load(), { immediate: true })
watch([range, custom, only], () => (was.value = undefined))
watch(metric, now => {
  if (now === 'speed') void load(!isReading.value && !failure.value)
})
watch([metric, by], () => (order.value = byMetric()))
watch(figures, shown => {
  const { by: name } = order.value
  if (name && !shown.some(f => f.name === name)) order.value = byMetric()
})

// What was picked last may change, so an address that leaves it open is filled in.
watch(view, query => void router.replace({ query }), { immediate: true })
watch(
  () => route.query,
  asked => {
    if (route.path !== '/analytics') return

    show(asked)
    if (!asked.by) void router.replace({ query: view.value })
  }
)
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
  min-width: 0
  margin-left: auto
  font-size: 12px
  line-height: 16px

  button
    padding: 0
    border: 0
    background: none
    font: inherit
    color: inherit
    cursor: pointer

    &:hover
      text-decoration: underline

// lines far enough apart for a finger
@media (pointer: coarse)
  .legend
    row-gap: 0

    button, span
      padding-block: 8px

.grid .key
  vertical-align: -1px

.grid
  min-width: 690px

  &:not(.pivot) th:first-child
    width: 19%

// a key's name is read whole over its narrow column
.pivot th
  padding-block: 6px
  line-height: 16px
  white-space: normal
  overflow-wrap: anywhere
  vertical-align: bottom

@media (min-width: 1200px)
  .grid.models th:first-child
    width: 30%

// a name takes a second line where its column is narrow
@media (max-width: 1199px)
  .grid:not(.pivot) th:first-child
    width: 17%

  .grid tbody td:first-child
    padding-block: 5px
    line-height: 16px
    white-space: normal
    overflow-wrap: anywhere

    .model, .key + span
      display: inline-block
      vertical-align: middle

    .key + span
      max-width: calc(100% - 20px)

// beside the ranges there is no room for all of them
@media (max-width: 1199px)
  .figs em, .figs .gt-sm
    display: none

// nor for any beside them on a small tablet: they get a line of their own, as on a phone
@media (min-width: 761px) and (max-width: 940px)
  // every figure is in view when its column is no wider than its heading
  .grid:not(.pivot)
    :deep(th:not(:first-child, :last-child)), td:not(:first-child, :last-child)
      padding-inline: 3px

    :deep(th)
      overflow: visible

  .bar
    flex-wrap: wrap
    row-gap: 4px
    height: auto
    padding-block: 6px

  .figs
    order: 1
    flex-basis: 100%

@media (max-width: 760px)
  .bar > .seg
    margin-left: 12px

  .tools > .lane
    flex-wrap: wrap
    gap: 4px
    margin-left: 0

  .sec > header > .hint
    order: 0
    flex-basis: auto

  .legend
    margin-left: 0

  // three figures beside it are in view, and an arrow at the last of them
  .grid
    min-width: 950px
</style>
