<template lang="pug">
q-page.page
  PageBar(title="Log")
    .figs(:class="{ stale: isOld }")
      span
        b {{ share(all.errors, all.requests) }}
        | errors
      span.gt-sm
        b {{ short(prompt(all)) }}
        | in
      span.gt-sm
        b {{ short(all.output) }}
        | out
      span
        b {{ money(all.cost) }}
        | cost
    q-btn-toggle.seg(
      v-model="last"
      :options="windows"
      unelevated
      toggle-color="white"
      toggle-text-color="dark"
    )

  .split(:class="isNarrow ? 'stacked' : 'wide'")
    section.pane.col(aria-label="Requests")
      .trends(:class="{ stale: isOld }")
        SparkLine(
          v-for="t in trends"
          :key="t.title"
          v-bind="t"
          :at="log.isSumming ? undefined : pointed"
          :when="when"
          :class="{ opens: canOpen }"
          @hover="pointed = $event"
          @click="$event.detail < 2 && canOpen && open()"
        )

      .tools
        q-tabs(v-model="log.outcome" align="left" :breakpoint="0" dense)
          q-tab(v-for="t in tabs" :key="t.name" :name="t.name")
            span
              | {{ t.label }}
              span.count {{ whole(t.count) }}
        .chips.push
          button.chip.big.on(v-if="span" type="button" title="Back to now" @click="log.span = ''")
            | {{ spanName(span) }}
            q-icon(:name="symOutlinedClose" size="14px")
          FilterChip(
            v-model="log.key"
            label="Key"
            :options="keys"
            :seen="sums.map(s => s.group[0]!)"
            :name-of="keyName"
          )
          FilterChip(
            v-model="log.model"
            label="Model"
            :options="models"
            :seen="sums.map(s => s.group[1]!)"
          )
          FilterChip(
            v-model="log.credential"
            label="Credential"
            :options="credentials"
            :seen="rows.map(r => r.credential)"
            :name-of="credentialName"
          )
          FilterChip(v-model="log.error" label="Error" :options="errors" :name-of="reason")
        .lane
          q-input.search(v-model="log.text" placeholder="Search" debounce="300" outlined dense)
            template(#prepend)
              q-icon(:name="symOutlinedSearch")
          q-btn.icon(
            flat
            :icon="log.isPaused ? symOutlinedPlayArrow : symOutlinedPause"
            :aria-label="log.isPaused ? 'Resume live updates' : 'Pause live updates'"
            @click="pause"
          )

      .note.q-mx-md.q-my-sm(v-if="state.unlogged" role="alert")
        q-icon(:name="symOutlinedBlock")
        | New requests are not being logged, nor counted against a key's daily limit: {{ state.unlogged }}
      .grow(
        ref="list"
        :class="{ scroll: !isPhone }"
        @scroll="measure($event.target as Element)"
        @pointermove="aim"
        @pointerleave="letGo"
      )
        q-infinite-scroll(
          :class="{ stale: log.isReading }"
          :disable="!log.hasOlder || !!log.stuck"
          :offset="300"
          :scroll-target="isPhone ? 'body' : undefined"
          @load="older"
        )
          div(v-if="isCompact" v-walk)
            .card(v-for="r in busy" :key="`running ${r.id}`")
              .lane
                i.st.busy.turning
                ModelName.grow(:id="r.model")
                span.dim {{ moment(r.ts) }}
              .lane.hint
                span.grow.ellipsis {{ keyName(r.key) }} · {{ r.credential ? r.api : WAITS }}
                span.n {{ secs(Math.max(now - r.ts, 0)) }}
                q-btn.icon.small(
                  flat
                  :icon="symOutlinedStop"
                  aria-label="Stop"
                  @click="stop(r.id)"
                )
            a.card(
              v-for="r in rows"
              :key="r.id"
              :class="{ sel: r.id === selected?.id, bad: isMarked(r), landed: r.id > log.read, seen: isSeen(r) }"
              @click="select(r.id)"
            )
              .lane
                i.st(:class="ending(r)")
                ModelName.grow(:id="r.model")
                span.dim {{ moment(r.ts) }}
              .lane.hint
                .lane.grow
                  span.ellipsis {{ told(r) }}
                  span.why(v-if="failure(r)") {{ failure(r) }}
                span.n {{ secs(r.duration) }}
                span.n(v-if="r.speed") {{ rate(r.speed) }}/s
                span.n(v-if="r.cost || !failure(r)") {{ dollars(r.cost) }}

          table.grid.dense.pick.log(v-else)
            thead
              tr
                th(scope="col" style="width: 2.9%" aria-label="Outcome")
                th(scope="col" style="width: 9.8%") Time
                th(scope="col" style="width: 8.4%") Key
                th(scope="col" style="width: 14%") Model
                th(scope="col" style="width: 15%") Credential → upstream
                th.spare(scope="col" style="width: 9%") API
                th.r(scope="col" style="width: 5.6%") In
                th.r.spare(scope="col" style="width: 5.9%") Cached
                th.r(scope="col" style="width: 5.1%") Out
                th.r(scope="col" style="width: 5%") Tok/s
                th.r.spare(scope="col" style="width: 5.9%" title="Time to first byte") TTFB
                th(scope="col" style="width: 6.6%") Duration
                th.r(scope="col" style="width: 7.3%") Cost $
            tbody(v-walk)
              tr(v-for="r in busy" :key="`running ${r.id}`")
                td
                  i.st.busy.turning
                td {{ moment(r.ts) }}
                td(:title="keyName(r.key)") {{ keyName(r.key) }}
                td
                  ModelName(:id="r.model" :title="r.model")
                td
                  .via(
                    v-if="r.credential"
                    :title="`${credentialName(r.credential)} → ${r.upstream}`"
                  )
                    b {{ credentialName(r.credential) }}
                    span {{ r.upstream }}
                  span.dim(v-else) {{ WAITS }}
                td.spare {{ r.api }}
                td
                td.spare
                td
                td
                td.spare
                td
                  .dur
                    span
                    | {{ secs(Math.max(now - r.ts, 0)) }}
                td.r
                  q-btn.icon.small(
                    flat
                    :icon="symOutlinedStop"
                    aria-label="Stop"
                    @click="stop(r.id)"
                  )
              tr(
                v-for="r in rows"
                :key="r.id"
                :class="{ sel: r.id === selected?.id, bad: isMarked(r), landed: r.id > log.read, seen: isSeen(r) }"
                @click="select(r.id)"
              )
                td
                  i.st(:class="ending(r)")
                td {{ moment(r.ts) }}
                td(:title="keyName(r.key)") {{ keyName(r.key) }}
                td
                  ModelName(:id="r.model" :title="r.model")
                td
                  .via(:title="Object.values(where(r)).filter(Boolean).join(' → ')")
                    b(v-if="where(r).credential") {{ where(r).credential }}
                    span(v-if="where(r).upstream && !failure(r)") {{ where(r).upstream }}
                    em(v-if="failure(r)") {{ failure(r) }}
                td.spare {{ r.api }}
                td.r {{ short(prompt(r)) }}
                td.r.spare {{ short(r.cacheRead) }}
                td.r {{ short(r.output) }}
                td.r {{ rate(r.speed) }}
                td.r.spare {{ secs(r.ttft, 2) }}
                td
                  .dur
                    span
                      i(:style="{ width: bar(r, r.ttft) }")
                      b(:style="{ width: bar(r, r.duration - r.ttft) }")
                    | {{ secs(r.duration) }}
                td.r.cost {{ dollars(r.cost) }}

        .empty(v-if="log.stuck")
          | {{ log.stuck }}
          q-btn(label="Try again" @click="log.stuck = ''")
        .empty.late(v-else-if="log.isReading && !rows.length") Reading…
        .empty(v-else-if="log.failure")
          | {{ log.failure }}
          q-btn(label="Try again" @click="logs.loadLog()")
        .empty(v-else-if="!rows.length && !busy.length")
          span {{ isFiltered ? `No request ${during} is like that.` : `No requests ${during}.` }}
          .lane.wrap.justify-center(v-if="meant.length || holders.length")
            | Did you mean
            q-btn.meant(
              v-for="id in meant"
              :key="id"
              no-wrap
              :aria-label="id"
              @click="log.text = id"
            )
              ModelName(:id="id")
            q-btn.meant(
              v-for="h in holders"
              :key="`${h.filter} ${h.value}`"
              no-wrap
              :label="h.label"
              @click="Object.assign(log, { [h.filter]: h.value, text: h.rest.join(' ') })"
            )
          .lane
            q-btn(v-if="!state.logged" color="dark" v-bind="nextStep")
            q-btn(v-else-if="last !== '30d'" label="Look back 30d" @click="last = '30d'")
            q-btn(v-if="isFiltered" label="Clear the filters" @click="clear")

    aside.pane.rail(
      v-if="!isNarrow"
      :class="{ stale: isOld && !selected }"
      aria-label="Selected request"
    )
      RequestPane(
        v-if="selected"
        :key="selected.id"
        v-model:picked="part"
        :row="selected"
        @close="close"
      )
      LogBreakdown(v-else)

  q-dialog.routed(
    aria-label="Request"
    :model-value="isNarrow && !!selected"
    :maximized="isPhone"
    :position="isPhone ? 'standard' : 'right'"
    :seamless="!isPhone"
    full-height
    no-route-dismiss
    @hide="comeBack"
  )
    .dialog.rail
      RequestPane(
        v-if="selected"
        :key="selected.id"
        v-model:picked="part"
        :row="selected"
        @close="select()"
      )
        template(v-if="at >= 0")
          q-btn.icon.small(
            flat
            :icon="symOutlinedKeyboardArrowUp"
            :disable="!at"
            aria-label="Newer request"
            @click="select(near(-1).id)"
          )
          q-btn.icon.small(
            flat
            :icon="symOutlinedKeyboardArrowDown"
            :disable="at === rows.length - 1"
            aria-label="Older request"
            @click="select(near(1).id)"
          )
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Screen } from 'quasar'
import {
  symOutlinedClose,
  symOutlinedKeyboardArrowDown,
  symOutlinedKeyboardArrowUp,
  symOutlinedPause,
  symOutlinedPlayArrow,
  symOutlinedSearch,
  symOutlinedBlock,
  symOutlinedStop,
} from '@quasar/extras/material-symbols-outlined'
import FilterChip from '@/components/FilterChip.vue'
import LogBreakdown from '@/components/LogBreakdown.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import RequestPane from '@/components/RequestPane.vue'
import SparkLine from '@/components/SparkLine.vue'
import { attempt } from '@/attempt'
import { clock, day, dollars, moment, money, rate, secs, share, short, whole } from '@/format'
import { grouped } from '@/grouped'
import { fits } from '@/find'
import { gone, leave } from '@/selection'
import { prompt, says, tokens, total } from '@/stores/analytics'
import type { Sum } from '@/stores/analytics'
import { credentialName, credentialsByName } from '@/stores/config'
import { keyChoices, keyName, modelsByName } from '@/stores/config'
import { follow, lapse } from '@/stores/arrivals'
import { culprit, noteOf } from '@/stores/log'
import * as logs from '@/stores/log'
import { CLASSES, nextStep, now, reason, state, WAITS } from '@/stores/state'
import type { Request } from '@/stores/log'
import type { Running } from '@/stores/state'
import { DAY, spanName } from '@/timeline'
import { vWalk } from '@/walk'

const { log, rows, sums, ending } = logs

const route = useRoute(),
  router = useRouter()

const windows = Object.keys(logs.WINDOWS).map(w => ({ label: w, value: w }))

// The window picked here last is the one the page opens on, where a link does not say otherwise.
const KEPT = 'log.window'

function kept() {
  const w = localStorage.getItem(KEPT) ?? ''
  return w in logs.WINDOWS ? (w as typeof log.window) : '1h'
}

// A window is up to now: picking one lets go of the stretch of time the log was kept to.
const span = computed(logs.fixed)
const last = computed({
  get: () => (span.value ? '' : log.window),
  set: w => {
    Object.assign(log, { window: w, span: '' })
    localStorage.setItem(KEPT, w)
  },
})
const during = computed(() =>
  span.value ? `on ${spanName(span.value)}` : `in the last ${log.window}`
)

// A phone scrolls the page, cards stand in for a table too narrow to read, and the rail
// comes once there is room beside the table.
const isPhone = computed(() => Screen.width <= 760),
  isCompact = computed(() => Screen.width <= 900),
  isNarrow = computed(() => Screen.width <= 1200)

// The request last open. It is lit once it closes, to go on from there.
const seen = ref('')
const isSeen = (r: Request) => !route.query.id && String(r.id) === seen.value

// The request the address names, kept when its row moves out of the window or was never in it.
const linked = ref<Request>()

const selected = computed(() =>
  [...rows.value, linked.value].find(r => r && String(r.id) === route.query.id)
)

// The part of a request being read, kept from one to the next until none is open.
const part = ref<InstanceType<typeof RequestPane>['picked']>()
watch(selected, r => {
  if (!r) part.value = undefined
})

// where the list has it; -1 if it is not in it
const at = computed(() => rows.value.findIndex(r => r.id === selected.value?.id))

// Beside its request, a list shows which one it is.
watch(
  () => selected.value?.id,
  async () => {
    if (!isNarrow.value || isPhone.value) return

    await nextTick()
    document.querySelector('.grow .sel')?.scrollIntoView({ block: 'nearest' })
  }
)

// With none open, on from the one last open.
function near(by: number) {
  const isLast = (r: Request) => String(r.id) === seen.value
  const from = at.value < 0 ? rows.value.findIndex(isLast) : at.value

  return rows.value[Math.min(Math.max(from + by, 0), rows.value.length - 1)]!
}

watch(
  () => route.query.id as string | undefined,
  async id => {
    if (!id) return

    seen.value = id
    linked.value = selected.value ?? (await logs.requestOf(id))
    if (linked.value || id !== route.query.id) return

    gone()
    void select()
  },
  { immediate: true }
)

const all = computed(() => total(sums.value)),
  busy = computed<Running[]>(was =>
    was && (log.isHeld || log.isAway) ? was : logs.pickedRunning()
  )

const tabs = computed(() => {
  const answered = sums.value.filter(s => !s.group[2])

  return [
    { name: '', label: 'All', count: all.value.requests },
    { name: 'ok', label: 'OK', count: total(answered).requests },
    { name: 'failed', label: 'Errors', count: all.value.errors },
    { name: 'fellback', label: 'Fell back', count: all.value.fellBack },
  ]
})

// The window stretch by stretch, each the sum of whatever fell into it.
const begun = computed(logs.begun)

const stretches = computed(() => {
  const byStart = grouped(sums.value, s => s.t)
  const at = (i: number) => total(byStart.get(log.from + i * log.size) ?? [])

  return Array.from({ length: begun.value }, (_, i) => at(i))
})

// A stretch's count, at the pace its trend is told in.
function perStretch(n: number, unit: Unit) {
  return pace(n * begun.value, unit)
}

// Until the sums of another window have come, those of the last one keep their pace.
const trends = computed<ReturnType<typeof trendsNow>>(was =>
  log.isSumming && was ? was : trendsNow()
)

function trendsNow() {
  const of = (figure: (s: Sum) => number) => stretches.value.map(figure)
  const a = all.value,
    asked = unitOf(a.requests),
    written = unitOf(tokens(a))

  return [
    {
      title: 'Requests',
      value: pace(a.requests, asked),
      unit: `/${asked}`,
      points: of(s => s.requests),
      bad: of(s => s.errors),
      format: (n: number) => perStretch(n, asked),
    },
    {
      title: 'First byte',
      value: secs(a.ttft, 2),
      unit: 'mean',
      points: of(s => s.ttft),
      format: (v: number) => secs(v, 2),
    },
    {
      title: 'Tokens',
      value: pace(tokens(a), written),
      unit: `/${written}`,
      points: of(tokens),
      format: (n: number) => perStretch(n, written),
    },
    {
      title: 'Speed',
      value: rate(a.speed),
      unit: 'tokens/s',
      points: of(s => s.speed),
      format: rate,
    },
  ]
}

// The stretch pointed at in any trend, and when it began.
const pointed = ref<number>()
const when = computed(() => {
  if (pointed.value === undefined) return ''

  const t = log.from + pointed.value * log.size
  // By its middle: after the clocks change, a day may begin the evening before.
  return isLong.value ? day(t + log.size / 2) : clock(t).slice(0, 5)
})

// By mouse alone: a finger points where it happens to press. Half a minute is as close as it gets.
const canOpen = computed(() => {
  const isFixed = log.size < 60_000 || log.isSumming
  return pointed.value !== undefined && !isFixed && matchMedia('(hover: hover)').matches
})

function open() {
  const from = log.from + pointed.value! * log.size
  const span = `${from}-${from + log.size}`
  void router.push({ query: { window: log.window, ...route.query, span } })
}

const keys = keyChoices,
  models = computed(() => modelsByName.value.map(m => ({ value: m.id, label: m.id }))),
  credentials = computed(() => credentialsByName.value.map(c => ({ value: c.id, label: c.name }))),
  errors = CLASSES.map(c => ({ value: c, label: reason(c) }))

const isLong = computed(() => logs.reach() > DAY)

const UNITS = { min: 60_000, hour: 3_600_000, day: DAY }
type Unit = keyof typeof UNITS

// Over days a minute has next to nothing, and so it has where little is asked.
function unitOf(n: number): Unit {
  if (isLong.value) return 'day'

  const each = logs.reach() / (n || Infinity)
  return each <= UNITS.min ? 'min' : each <= UNITS.hour ? 'hour' : 'day'
}

function pace(n: number, unit: Unit) {
  const units = (begun.value * log.size) / UNITS[unit]
  const each = n / units
  if (each > 0 && each < 0.5) return '<1'

  return short(Math.round(each)).replace('–', '0')
}

// Where a request ended: the credential that answered, the last one tried, or the one that
// could not be.
function where(r: Request) {
  if (!r.error && !r.credential) return { upstream: 'estimated here' } // a count of tokens

  const last = culprit(r) ?? r.trace.findLast(s => !s.skipped)

  return {
    credential: r.credential ? credentialName(r.credential) : last?.credential, // a trace has names
    upstream: r.upstream || last?.upstream,
  }
}

function failure(r: Request) {
  const kind = culprit(r)?.class ?? r.error
  return ending(r) === 'failed' ? reason(kind, noteOf(r, kind)) : ''
}

// A failure stands out by its colour, except among nothing but failures.
function isMarked(r: Request) {
  return ending(r) === 'failed' && log.outcome !== 'failed' && !log.error
}

function told(r: Request) {
  return [keyName(r.key), where(r).credential].filter(Boolean).join(' · ')
}

// A bar grows by the square root of the time, so that tenths of a second and minutes both
// show, and fills its room at a minute; its two parts share it as they shared the time.
function bar(r: Request, part: number) {
  const width = Math.min(Math.sqrt(r.duration / 60_000), 1) * 100
  return `${r.duration ? (width * part) / r.duration : 0}%`
}

// The filters live in the address as well, so a filtered log can be linked to and kept.
const FILTERS = ['key', 'model', 'credential', 'error', 'outcome', 'text'] as const
const ADDRESSED = [...FILTERS, 'span'] as const

function readAddress() {
  for (const f of ADDRESSED) Object.assign(log, { [f]: route.query[f] ?? '' })

  // What a link filters for may be days old.
  const { window: asked } = route.query
  if (String(asked) in logs.WINDOWS) log.window = asked as typeof log.window
  else log.window = ADDRESSED.some(f => log[f]) ? '7d' : kept()

  log.isFitting = !asked && !log.span
}

readAddress()

const isAsAddressed = () => ADDRESSED.every(f => log[f] === (route.query[f] ?? ''))

// The page's own addresses say what it filters for: one that differs was gone to from the menu,
// jumped to, or come back to.
watch(
  () => route.query,
  q => {
    const isOther = (q.window && q.window !== log.window) || !isAsAddressed()
    if (route.path === '/log' && isOther) readAddress()
  }
)

async function select(id?: number) {
  const set = ADDRESSED.filter(f => log[f]).map(f => [f, log[f]]),
    isPlain = !set.length && log.window === kept()

  // The window stays beside a stretch, to go back to; and first, as leave compares addresses.
  const query = { ...(!isPlain && { window: log.window }), ...Object.fromEntries(set) }

  if (!id && route.query.id) return leave(router, query)

  // Over the list, a request is a step, and Back returns from it.
  const to = { query: { ...query, ...(id && { id }) } }
  const isStep = id && isNarrow.value && !route.query.id
  if (isStep) await router.replace({ query }) // as leave will look for it
  await (isStep ? router.push(to) : router.replace(to))
}

// comeBack returns to the list at the request that covered it, some steps from where it opened.
async function comeBack() {
  await select()
  document.querySelector('.seen')?.scrollIntoView({ block: 'nearest' })
}

// Being read, or not to be had, the figures are not of what was asked for.
const isOld = computed(() => log.isSumming || !!log.failure)

const isFiltered = computed(() => FILTERS.some(f => log[f]))

// The search wants a name as it is written: "gpt5.4" is offered gpt-5.4.
const meant = computed(() => {
  const isMeant = (id: string) => fits(id, log.text) && !says(id, log.text)
  const ids = modelsByName.value.map(m => m.id)

  return log.text ? ids.filter(isMeant).slice(0, 3) : []
})

// Nor does it look at the names of keys and credentials, or the words for errors: the filters do.
// What they do not account for is still searched: "jens timeout" is the key jens and a timeout.
const holders = computed(() => {
  const all = [
    ...keys.value.map(k => ({ ...k, filter: 'key' as const })),
    ...credentials.value.map(c => ({ ...c, filter: 'credential' as const })),
    ...errors.map(e => ({ ...e, filter: 'error' as const })),
  ]

  const words = log.text.split(/\s+/).filter(Boolean)
  const some = all
    .map(h => ({ ...h, rest: words.filter(w => !fits(h.label, w)) }))
    .filter(h => !log[h.filter] && h.rest.length < words.length)

  const least = Math.min(...some.map(h => h.rest.length))
  return some.filter(h => h.rest.length === least).slice(0, 3)
})

function clear() {
  for (const f of FILTERS) Object.assign(log, { [f]: '' })
}

// Closed, a request leaves the keyboard on its row.
function close() {
  document.querySelector<HTMLElement>('.log .sel')?.focus({ preventScroll: true })
  void select()
}

// j and k, or the arrows once a request is open, step through the log; Esc closes it.
const STEPS: Record<string, number> = { j: 1, k: -1, ArrowDown: 1, ArrowUp: -1 }

function step(e: KeyboardEvent) {
  const isTyping = e.target instanceof Element && e.target.closest('input, textarea')
  if (isTyping || e.metaKey || e.ctrlKey || e.altKey) return
  if (document.querySelector('.q-dialog:not(.routed), .q-menu')) return // the keys are its own

  if (e.key === 'Escape' && selected.value) return close()

  const by = STEPS[e.key]
  if (!by || !rows.value.length || (at.value < 0 && e.key.startsWith('Arrow'))) return

  // The arrows have moved in the list already: what is open follows.
  if (e.defaultPrevented) return (document.activeElement as HTMLElement).click()

  e.preventDefault()

  const focus = () => {
    // a dialog over the list keeps the focus to itself
    if (!isNarrow.value) document.querySelector<HTMLElement>('.log .sel')?.focus()
  }

  void select(near(by).id).then(() => nextTick(focus))
}

function stop(id: number) {
  void attempt(() => logs.stop(id))
}

function pause() {
  log.isPaused = !log.isPaused
  if (!log.isPaused) logs.loadLog()
}

async function older(_: number, done: () => void) {
  await logs.loadOlder()
  done()
}

const list = useTemplateRef('list')

const summed = () => [log.window, log.span, log.key, log.model, log.credential, log.text],
  picked = () => [...summed(), log.outcome, log.error]

// Of an error and an outcome that no request has together, the one picked last is kept.
watch([() => log.error, () => log.outcome], ([error, outcome], [was]) => {
  const isFailed = outcome === 'failed' && error !== 'cancelled'
  if (!error || !outcome || isFailed) return

  if (error !== was) log.outcome = ''
  else log.error = ''
})

watch(picked, (_, was) => {
  const isOwn = log.isFitting // the window was widened, and what is open stays
  log.isFitting &&= isAsAddressed() // not once a filter is set by hand
  if (!isOwn) list.value?.scrollTo(0, 0)

  const isSummed = !log.failure && summed().every((v, i) => v === was[i])

  logs.loadLog(isSummed)
  const isSame = route.query.window === log.window
  if (isSame && isAsAddressed()) return // gone to, with what it opens
  if (isOwn) return void select(Number(route.query.id) || undefined)
  void select(isNarrow.value ? undefined : selected.value?.id) // there it hides the list
})

watch(now, logs.moveOn)
watch(lapse, () => (log.isPaused && !log.failure) || logs.loadLog())

onUnmounted(follow(logs.arrived))

// The rows stay where they are while the mouse moves over them, and for a second after.
let resting = 0

function aim(e: PointerEvent) {
  if (e.pointerType !== 'mouse') return

  clearTimeout(resting)
  resting = window.setTimeout(letGo, 1000)
  logs.hold(true)
}

function letGo() {
  clearTimeout(resting)
  logs.hold(false)
}

function measure(list: Element) {
  logs.goAway(list.scrollTop > list.clientHeight)
}

// On a phone it is the page that scrolls, and iOS takes it to its top under an open request.
function scrolled() {
  if (isPhone.value && !selected.value) measure(document.documentElement)
}

onMounted(() => {
  Object.assign(log, { isHeld: false, isAway: false, isPaused: false })
  logs.loadLog()
  window.addEventListener('keydown', step)
  window.addEventListener('scroll', scrolled)
})

onUnmounted(() => {
  clearTimeout(resting)
  window.removeEventListener('keydown', step)
  window.removeEventListener('scroll', scrolled)
})
</script>

<style lang="sass" scoped>
.page
  --width: 1760px

.split.wide
  grid-template-columns: minmax(0, 1fr) max(380px, 28%)

.col
  display: flex
  flex-direction: column
  overflow: hidden
  container-type: inline-size

.trends
  flex: none
  display: grid
  grid-template-columns: repeat(4, minmax(0, 1fr))
  border-bottom: 1px solid var(--line)

.opens
  cursor: pointer

.tools
  flex: none
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: 6px 12px
  min-height: 44px
  padding: 6px 12px 6px 20px
  border-bottom: 1px solid var(--line)

  > .lane
    flex: 1 1 170px
    max-width: 240px

.search
  flex: 1

.scroll th
  position: sticky
  top: 0
  z-index: 1

.log
  font: 12px/1 var(--sans)
  font-variant-numeric: tabular-nums
  color: var(--ink-2)

  th:first-child, td:first-child
    padding: 0 0 0 12px

  th:last-child, td:last-child
    padding-right: 12px

  .model
    font-size: inherit

  td.cost
    color: var(--ink)

  tr.bad:not(.sel) td
    background: var(--failed-wash)

.meant
  max-width: 100%

// clear of the head that stays above
.seen
  scroll-margin: 64px 0 24px

// A request that has just been logged stands out for a moment, as does one just closed.
.card:is(.landed, .seen), tr:is(.landed, .seen) td
  animation: land 1.6s ease-out

.bad:is(.landed, .seen)
  --land: #f3bdb3

@keyframes land
  from
    background: var(--land, var(--accent-line))

// a narrow table keeps what tells one request from another
@container (max-width: 960px)
  // the search gets a line of its own, and all of it
  .tools > .lane
    max-width: none

  .spare
    display: none

// credential → upstream, or how it failed there: the upstream's name is what gives way
.via
  display: flex
  align-items: baseline
  font: 12.5px/16px var(--sans)
  color: var(--ink)

  span
    flex: 1 1 0
    min-width: 0
    overflow: hidden
    text-overflow: ellipsis
    color: var(--ink-3)

    &::before
      content: '→'
      margin: 0 5px
      color: var(--ink-4)

  em
    flex: none
    font-style: normal
    color: var(--failed)

  b
    min-width: 0
    overflow: hidden
    text-overflow: ellipsis
    font-weight: inherit

  b + em
    margin-left: 10px

.dur
  display: flex
  align-items: center
  gap: 6px

  > span
    flex: 1
    min-width: 0
    display: flex
    gap: 2px

  i, b
    height: 4px
    border-radius: 2px
    background: var(--ink-4)

  b
    background: var(--series-1)

.card
  display: grid
  gap: 6px
  padding: 10px 20px
  border-bottom: 1px solid var(--line)

  &.sel
    background: var(--accent-wash)
    box-shadow: inset 2px 0 var(--accent)

  &.bad:not(.sel)
    background: var(--failed-wash)

  .n
    width: 52px
    text-align: right
    font-size: 12.5px
    line-height: 16px
    color: var(--ink-2)

  // the names give way, and what went wrong does not
  .why
    flex: none
    color: var(--failed)

.rail
  display: flex
  flex-direction: column
  background: var(--paper)

@media (max-width: 760px)
  // the bar's figures stand in for the trends; the list starts at the top
  .trends
    display: none

  .tools
    row-gap: 8px

  .tools > .lane, .chips
    flex-basis: 100%
    max-width: none

  .chips
    min-width: 0
    margin-left: 0
</style>
