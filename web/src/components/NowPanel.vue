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
        .hint
          | {{ s.how }}
          |
          span.gt-sm(v-if="!next && !i") Or paste a key, a URL or a curl command here.
      q-btn(v-if="i === next" color="dark" :label="s.what" :to="s.to")
  p.hint.moving(v-if="!next")
    | Moving in? #[router-link(to="/settings#import") Bring a 9router backup or another gyrouter's config]
    span.gt-sm , or drop the file here
    | .

section.now(v-else)
  .trends(v-if="isAnswered" :class="{ stale: !isRead }")
    SparkLine(
      v-for="(t, i) in trends"
      :key="t.title"
      v-bind="t"
      :at="pointed"
      :when="when"
      :over="i ? undefined : '24h'"
      @hover="pointed = $event"
    )

  //- The button is there for the keyboard; its click is the row's.
  .row(v-if="isMany || down.length" :class="{ fold: isMany }" @click="isOpen = !isOpen")
    q-btn.icon.small(
      v-if="isMany"
      flat
      :icon="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight"
      :aria-expanded="isOpen"
      :aria-label="`${isOpen ? 'Hide' : 'Show'} what does not answer`"
    )
    .sum
      b {{ troubles }}
      LeftWithout(:models="down")
    q-btn.small(
      v-if="waiting.length > 1"
      label="Try all"
      :loading="isTryingAll"
      @click.stop="tryAgain(waiting)"
    )
  .row(v-for="c in isMany && !isOpen ? [] : cooling" :key="c.key")
    i.st(:class="cooled(c).state")
    router-link.ellipsis(:to="credential(c.key.split('/')[0]!)") {{ cooledName(c.key) }}
    .dim
      | {{ cooled(c).text }}
      .hint(v-if="c.class === 'quota'") {{ spentOf(c.key.split('/')[0]) }}
    span.hint.quoted
      SaidText(:text="c.message")
    .lane.does
      ParkButton(:id="c.key.split('/')[0]!")
      q-btn.small(v-if="remedy(c)" v-bind="remedy(c)")
      q-btn.small(
        v-else
        :label="canAsk(c.key) ? 'Try now' : 'Reset'"
        :loading="retrying.has(c.key)"
        @click="tryAgain([c.key])"
      )

  .row(v-for="c in isMany && !isOpen ? [] : signedOut" :key="c.id")
    i.st.out
    router-link.ellipsis(:to="credential(c.id)") {{ c.name }}
    span.dim Signed out
    .lane.does
      ParkButton(:id="c.id")
      q-btn.small(v-bind="mending(c.id)")
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  symOutlinedCheck,
  symOutlinedChevronRight,
  symOutlinedKeyboardArrowDown,
} from '@quasar/extras/material-symbols-outlined'
import LeftWithout from '@/components/LeftWithout.vue'
import ParkButton from '@/components/ParkButton.vue'
import SaidText from '@/components/SaidText.vue'
import SparkLine from '@/components/SparkLine.vue'
import { attempt } from '@/attempt'
import { due, money, rate, short, whole } from '@/format'
import { grouped } from '@/grouped'
import { added, fetchSums, tokens, total } from '@/stores/analytics'
import type { Cut, Sum } from '@/stores/analytics'
import { caughtUp, follow, lapse } from '@/stores/arrivals'
import { brought, useDrop, usePaste } from '@/paste'
import { canAsk, isTryingAll, retrying, tryAgain } from '@/retry'
import { config } from '@/stores/config'
import type { Request } from '@/stores/log'
import { spentOf } from '@/stores/quota'
import { cooled, cooledName, credentialHealth, mending } from '@/stores/state'
import { cooling, down, remedy, state, tally } from '@/stores/state'
import { HOUR, spanOf, stretches } from '@/timeline'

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

const router = useRouter()

usePaste(
  () => void router.push('/credentials?new'),
  () => !config.credentials.length
)

useDrop(
  ([file]) => {
    brought.value = file
    void router.push('/settings#import')
  },
  () => !config.credentials.length
)

const emit = defineEmits<{ read: [Sum[]] }>()

// Zeros would only stand between a first import and its snippet.
const isAnswered = computed(() => Object.keys(state.answered).length > 0)

// One that was refused is among the cooling already, with the same remedy.
const signedOut = computed(() => {
  const refused = state.cooling.filter(k => k.class === 'auth').map(k => k.key)
  const isOut = (id: string) => credentialHealth(id).state === 'out' && !refused.includes(id)

  return config.credentials.filter(c => !c.parked && isOut(c.id))
})

// More than one are summed up in a line, the keys below still in sight, until it is opened.
const isMany = computed(() => cooling.value.length + signedOut.value.length > 1)
const isOpen = ref(false)

const troubles = computed(() => {
  const out = signedOut.value.length
  return [tally.value, out && `${out} signed out`].filter(Boolean).join(' · ')
})

// The last day, hour by hour.
const day = computed<Cut>(() => ({ span: spanOf('24h'), by: ['key'] }))

const sums = shallowRef<Sum[]>([]),
  isRead = ref(false),
  pointed = ref<number>()

const hours = computed(() => {
  const at = grouped(sums.value, s => s.t)
  return stretches(day.value.span).map(h => ({ ...h, sum: total(at.get(h.t) ?? []) }))
})

const when = computed(() => {
  const hour = hours.value[pointed.value ?? -1]
  return hour && due(hour.t)
})

// One at a mouse alone: a finger points where it happens to press.
const pointedAt = computed(() => {
  const hour = hours.value[pointed.value ?? -1]
  return hour && matchMedia('(hover: hover)').matches ? `span=${hour.t}-${hour.t + HOUR}` : ''
})

const trends = computed(() => {
  const of = (figure: (s: Sum) => number) => hours.value.map(h => figure(h.sum))
  const all = total(sums.value)
  const { errors } = hours.value[pointed.value ?? -1]?.sum ?? all

  return [
    {
      title: 'Requests',
      value: isRead.value ? whole(all.requests) : '–',
      unit: errors ? `${whole(errors)} failed` : '',
      points: of(s => s.requests),
      bad: of(s => s.errors),
      format: whole,
      to: `/log?${pointedAt.value || 'window=24h'}`,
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

// Those a new key or another target would not put right.
const waiting = computed(() => cooling.value.filter(c => !remedy(c)).map(c => c.key))

let turn = 0,
  isMissed = false // the last reading failed

async function load() {
  const asked = ++turn
  isMissed = false

  try {
    const [got, more] = await caughtUp(until => fetchSums(day.value, {}, until))
    if (asked !== turn) return

    sums.value = added(got, more, day.value, {})
    isRead.value = true
  } catch (e) {
    isMissed = asked === turn
    throw e
  }
}

// What could not be read is read again as a request ends, rather than counted from nothing.
function arrived(rows: Request[]) {
  if (isMissed) return void load().catch(() => {})
  if (!isRead.value) return // the first reading brings them

  sums.value = added(sums.value, rows, day.value, {})
}

watch([day, lapse], () => void attempt(load), { immediate: true })
watch(sums, now => emit('read', now))
onUnmounted(follow(arrived))
</script>

<style lang="sass" scoped>
.now
  border-bottom: 1px solid var(--line)

  &:empty
    display: none

.trends
  display: grid
  grid-template-columns: repeat(4, minmax(0, 1fr))

  // the dot at the end stands where the rest of the page ends
  :deep(.trend)
    padding-right: 24px

  :deep(.when)
    right: 20px

// The same columns in every row: what, how it is, what the upstream said, what to do.
.row
  display: grid
  grid-template-columns: 14px minmax(0, 4fr) 300px minmax(0, 4fr) 150px
  align-items: center
  gap: 0 10px
  min-height: 40px
  padding: 4px 20px
  border-top: 1px solid var(--line)

  > .sum
    grid-column: 2 / 4

  > .q-btn, > .does
    grid-column: -2
    justify-self: end

// The arrow stands over the marks of the rows it opens.
.fold
  cursor: pointer

  > .q-btn.icon
    grid-column: 1
    justify-self: center

.steps
  display: grid
  gap: 8px
  max-width: 760px
  margin: 0
  padding: 0
  list-style: none

  li
    display: flex
    align-items: center
    gap: 14px
    min-height: 48px

.moving
  margin: 16px 0 0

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

@media (max-width: 1100px)
  // What is wrong goes under what it is wrong with, as wide as the page: only the name shares its
  // line with the buttons.
  .row
    grid-template-columns: 14px minmax(0, 1fr) auto
    padding-block: 7px

    > .sum
      grid-column: 2 / 3

    > .q-btn, > .does
      grid-row: 1

    > .dim, > .hint
      grid-column: 2 / 4

    // as tall as the buttons beside it, for a finger
    > a
      padding-block: 4px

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
