<template lang="pug">
//- Until there is a model to ask for, what is left to do; from then on, how it goes.
section.sec(v-if="!config.models.length")
  header
    h2 Three steps to a first answer
  ol.steps
    li(v-for="(s, i) in steps" :key="s.what")
      q-icon.done(v-if="i < next" :name="symOutlinedCheck" aria-label="Done")
      span.n(v-else) {{ i + 1 }}
      .grow
        b {{ s.what }}
        .hint {{ s.how }}
      q-btn(v-if="i === next" color="dark" :label="s.what" :to="s.to")

section.now(v-else)
  .trends(v-if="isAnswered" :class="{ stale: !isRead }")
    SparkLine(
      v-for="(t, i) in trends"
      :key="t.title"
      v-bind="t"
      :at="pointed"
      :when="when ?? (i ? undefined : '24h')"
      @hover="pointed = $event"
    )

  .row(v-for="c in state.cooling" :key="c.key")
    i.st(:class="cooled(c).state")
    router-link.ellipsis(:to="credential(c.key.split('/')[0]!)") {{ cooledName(c.key) }}
    span.dim.grow.ellipsis(:title="c.message") {{ cooled(c).text }}
    q-btn.small(v-if="remedy(c)" v-bind="remedy(c)")
    q-btn.small(v-else :label="isTriable(c.key) ? 'Try now' : 'Reset'" @click="retry(c.key)")

  .row(v-for="c in signedOut" :key="c.id")
    i.st.out
    span.grow {{ c.name }} #[span.dim is signed out]
    q-btn.small(v-bind="mending(c.id)")

  TrialDialog(v-if="trial" :what="trial" @done="trial = undefined")
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onUnmounted, ref, shallowRef, watch } from 'vue'
import { symOutlinedCheck } from '@quasar/extras/material-symbols-outlined'
import SparkLine from '@/components/SparkLine.vue'
import { attempt } from '@/attempt'
import { money, rate, short, whole } from '@/format'
import { grouped } from '@/grouped'
import { added, fetchSums, tokens, total } from '@/stores/analytics'
import type { Cut, Sum } from '@/stores/analytics'
import { caughtUp, follow, lapse } from '@/stores/arrivals'
import { canTry, config, usedAt, type Target } from '@/stores/config'
import { cooled, cooledName, credentialHealth, mending } from '@/stores/state'
import { remedy, reset, state } from '@/stores/state'
import { spanOf, stretches } from '@/timeline'

// It brings a reader of YAML with it, which the page does without until something is tried.
const TrialDialog = defineAsyncComponent(() => import('@/components/TrialDialog.vue'))

const steps = [
  {
    what: 'Add a credential',
    how: 'An endpoint and its key, or a CLI and its login.',
    to: '/credentials?new',
  },
  {
    what: 'Pick its models',
    how: 'Each becomes a name clients can ask for.',
    to: '/models?import',
  },
  {
    what: 'Paste a snippet',
    how: 'This page then has one for your client, with a key in it.',
    to: '',
  },
]

const next = computed(() => (config.credentials.length ? 1 : 0))

// Zeros would only stand between a first import and its snippet.
const isAnswered = computed(() => Object.keys(state.answered).length > 0)

const signedOut = computed(() =>
  config.credentials.filter(c => credentialHealth(c.id).state === 'out')
)

// The last day, hour by hour.
const day = computed<Cut>(() => ({ span: spanOf('24h'), by: ['key'] }))

const sums = shallowRef<Sum[]>([]),
  isRead = ref(false),
  pointed = ref<number>(),
  trial = ref<{ credential: string; upstream: string }>()

const hours = computed(() => {
  const at = grouped(sums.value, s => s.t)
  return stretches(day.value.span).map(h => ({ ...h, sum: total(at.get(h.t) ?? []) }))
})

const when = computed(() => {
  return pointed.value === undefined ? undefined : hours.value[pointed.value]?.title
})

const trends = computed(() => {
  const of = (figure: (s: Sum) => number) => hours.value.map(h => figure(h.sum))
  const all = total(sums.value)
  const { errors } = hours.value[pointed.value ?? -1]?.sum ?? all

  return [
    {
      title: 'Requests',
      value: whole(all.requests),
      unit: errors ? `${whole(errors)} failed` : '',
      points: of(s => s.requests),
      bad: of(s => s.errors),
      format: whole,
      to: '/log?window=24h',
      unitTo: errors ? '/log?window=24h&outcome=failed' : undefined,
    },
    {
      title: 'Tokens',
      value: short(tokens(all)),
      unit: '',
      points: of(tokens),
      format: short,
      to: '/analytics?range=24h&metric=tokens',
    },
    {
      title: 'Cost',
      value: money(all.cost),
      unit: '',
      points: of(s => s.cost),
      format: money,
      to: '/analytics?range=24h&metric=cost',
    },
    {
      title: 'Speed',
      value: rate(all.speed),
      unit: 'tokens/s',
      points: of(s => s.speed),
      format: rate,
      to: '/analytics?range=24h&metric=speed',
    },
  ]
})

function credential(id: string) {
  return { path: '/credentials', query: { id } }
}

function isTriable(key: string) {
  const isOf = (t: Target) => `${t.credential}/${t.model}` === key
  const user = config.models.find(m => m.targets.some(isOf))

  return !user || canTry(user)
}

// What was left alone is let go and asked something at once: it answers, or is left alone again.
async function retry(key: string) {
  const [credential, ...model] = key.split('/')
  const upstream = model.join('/') || usedAt(credential!)

  if (!(await attempt(() => reset(key))) || !isTriable(key)) return
  trial.value = { credential: credential!, upstream }
}

let turn = 0

async function load() {
  const asked = ++turn
  const [got, more] = await caughtUp(until => fetchSums(day.value, {}, until))
  if (asked !== turn) return

  sums.value = added(got, more, day.value, {})
  isRead.value = true
}

watch([day, lapse], () => void attempt(load), { immediate: true })
onUnmounted(follow(rows => (sums.value = added(sums.value, rows, day.value, {}))))
</script>

<style lang="sass" scoped>
.now
  border-bottom: 1px solid var(--line)

  &:empty
    display: none

.trends
  display: grid
  grid-template-columns: repeat(4, minmax(0, 1fr))

.row
  display: flex
  flex-wrap: nowrap // Quasar's own .row wraps
  align-items: center
  gap: 10px
  min-height: 40px
  padding: 0 20px
  border-top: 1px solid var(--line)

.steps
  display: grid
  gap: 8px
  margin: 0
  padding: 0
  list-style: none

  li
    display: flex
    align-items: center
    gap: 14px
    min-height: 48px

.n, .done
  display: grid
  flex: none
  place-items: center
  width: 28px
  height: 28px
  border: 1px solid var(--line-strong)
  border-radius: 50%
  font-weight: 600

.done
  border-color: var(--healthy)
  font-size: 18px
  color: var(--healthy)

// what is wrong, under what it is wrong with
@media (max-width: 760px)
  .row
    display: grid
    grid-template-columns: auto minmax(0, 1fr) auto
    gap: 0 10px
    padding-block: 7px

    > .dim
      grid-area: 2 / 2
      white-space: normal

    > .q-btn
      grid-area: 1 / 3 / span 2

@media (max-width: 1100px)
  .trends
    grid-template-columns: repeat(2, minmax(0, 1fr))

    // two and two: ruled between the columns and between the lines
    :deep(.trend)
      border-width: 0

      &:nth-child(even)
        border-left: 1px solid var(--line)

      &:nth-child(n + 3)
        border-top: 1px solid var(--line)
</style>
