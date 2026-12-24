<template lang="pug">
template(v-if="reading?.error && PASSING.includes(tracker.kind)")
  p
    SaidText(:text="reading.error")
  .lane
    q-btn.small(label="Send it a request" @click="isAsking = true")

template(v-else-if="reading?.error")
  .note
    q-icon(:name="symOutlinedBlock")
    span
      b No reading
      | : #[SaidText(:text="reading.error")]
  .lane(v-if="remedy")
    q-btn.small(v-bind="remedy")

.note.refused(v-if="refused")
  q-icon(:name="symOutlinedBlock")
  span
    b {{ refused.text }}.
    |
    | The upstream said: “#[SaidText(:text="refused.message")]”
  q-btn.small.push(
    v-if="cooling.length"
    :label="cooling.some(c => canAsk(c.key)) ? 'Try now' : 'Reset'"
    :loading="cooling.some(c => retrying.has(c.key))"
    @click="tryAgain(cooling.map(c => c.key))"
  )

.quota(v-for="{ q, pace } in quotas" :key="q.name")
  span {{ q.name }}
  span.figure
    b {{ figure(q) }}
    | {{ rest(q) }}
  .meter.big(v-if="q.limit && used(q)" :class="level(q)")
    i(:style="{ width: `${used(q)}%` }")
    span.passed(
      v-if="pace"
      :style="{ left: `${pace.passed * 100}%` }"
      :title="`${Math.round(pace.passed * 100)}% of the time has passed`"
    )
  span.hint(v-if="pace?.spentAt") At this pace it is spent in {{ span(pace.spentAt - now) }}.

p.hint(v-if="over") Reset since: {{ over }}

p.hint(v-if="reading?.note") {{ reading.note }}

TrialDialog(
  v-if="isAsking"
  :what="{ credential: tracker.credential, upstream: usedAt(tracker.credential) }"
  :answered="reread"
  @done="isAsking = false"
)
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedBlock } from '@quasar/extras/material-symbols-outlined'
import SaidText from '@/components/SaidText.vue'
import TrialDialog from '@/components/TrialDialog.vue'
import { attempt } from '@/attempt'
import { due, short, span, whole } from '@/format'
import { isPast, paceOf } from '@/pace'
import { canAsk, retrying, tryAgain } from '@/retry'
import { usedAt, type Tracker } from '@/stores/config'
import { PASSING, quota, readAgain, type Quota } from '@/stores/quota'
import { amends, cooled, coolingOf, lastAnswer, now } from '@/stores/state'
import { DAY } from '@/timeline'

// The figures one tracker last read of its account, or why there are none.
const props = defineProps<{ tracker: Tracker }>()

const isAsking = ref(false)

const reading = computed(() => quota.readings[props.tracker.id])

const remedy = computed(() => amends(props.tracker.credential, reading.value?.error ?? ''))

const quotas = computed(() => {
  const { quotas = [], at = 0 } = reading.value ?? {}
  const running = quotas.filter(q => !isPast(q, at, now.value))

  return running.map(q => ({ q, pace: paceOf(q, at, now.value) }))
})

// What was read of these has run out: only how much they allow still holds.
const over = computed(() => {
  const { quotas = [], at = 0 } = reading.value ?? {}
  const past = quotas.filter(q => isPast(q, at, now.value))

  return past.map(q => `${q.name}${allowed(q)}`).join(' · ')
})

// A limit no figure shows still shows in how the upstream answers:
// the credential is cooling for its quota, or the tracker's own check was refused for it.
const cooling = computed(() => coolingOf(props.tracker.credential).filter(c => c.class === 'quota'))
const refused = computed(() => {
  const [first] = cooling.value
  const { refused: said, at = 0 } = reading.value ?? {}

  if (first) return { text: cooled(first).text, message: first.message }
  const isStill = said && lastAnswer(props.tracker.credential) < at // or it has answered since
  return isStill ? { text: 'Out of quota', message: said } : undefined
})

function reread() {
  void attempt(() => readAgain(props.tracker.id))
}

function used(q: Quota) {
  return Math.round((q.amount / q.limit) * 100)
}

// A script's readings can be of any unit: three capitals are a currency.
const isMoney = (unit: string) => /^[A-Z]{3}$/.test(unit)

function amount(n: number, unit: string) {
  if (unit === 'tokens' || unit === 'requests') return n < 10_000 ? whole(n) : short(n)
  if (isMoney(unit)) return n.toLocaleString('en', { style: 'currency', currency: unit })
  return n.toFixed(2)
}

function figure(q: Quota) {
  const isBare = q.unit === '%' && q.amount < q.limit // with nothing after it to tell of what
  if (q.limit) return `${used(q)}%${isBare ? ' used' : ''}`

  return isMoney(q.unit) ? amount(q.amount, q.unit) : `${amount(q.amount, q.unit)} ${q.unit}`
}

function allowed(q: Quota) {
  return q.limit && q.unit !== '%' ? `\u00a0${amount(q.limit, q.unit)}` : ''
}

// What follows the figure: the count behind a share, and when it starts over.
function rest(q: Quota) {
  const said: string[] = []
  const left = (q.resetAt ?? 0) - now.value
  const isCounted = q.limit && q.unit !== '%'

  if (isCounted) said.push(`${amount(q.amount, q.unit)} of ${amount(q.limit, q.unit)}`)
  if (q.limit && q.amount >= q.limit) said.push('spent')
  if (left > DAY) said.push(`resets ${due(q.resetAt!)}`)
  else if (left > 0) said.push(`resets in ${span(left)}`)

  return said.map(s => ` · ${s}`).join('')
}

function level(q: Quota) {
  if (used(q) >= 100) return 'full'
  return used(q) >= 80 ? 'warn' : ''
}
</script>

<style lang="sass" scoped>
.refused
  background: var(--cooling-wash)

  .q-icon
    color: var(--cooling)

  .q-btn
    align-self: center

.quota
  display: grid
  grid-template-columns: minmax(0, 1fr) auto
  gap: 6px 12px
  font-size: 12px
  line-height: 16px

  b
    font-weight: 600

  // a hair too wide for its column, as Safari finds it now and then, it would wrap for a frame
  .figure
    white-space: nowrap

  .meter
    position: relative

  .hint
    grid-column: 1 / -1

// how far the period has run: use beyond it is faster than the limit lasts
.passed
  position: absolute
  inset: -3px auto
  width: 2px
  border-radius: 1px
  background: var(--ink)
  box-shadow: 0 0 0 1px var(--paper)
</style>
