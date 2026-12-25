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
    | &nbsp;#[SaidText(:text="refused.message")]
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
  span.hint(v-if="pace?.spentAt") At this pace it is spent {{ until(pace.spentAt) }}.

p.hint(v-if="over") Reset since: {{ over }}
.lane(v-if="over && tracker.kind === 'claude'")
  q-btn.small(
    label="Send it a request"
    title="Its answer states them anew"
    @click="isAsking = true"
  )

p.hint(v-if="isSilent") No limits that can be read here.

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
import { count, short, whole } from '@/format'
import { isPast, paceOf } from '@/pace'
import { canAsk, retrying, tryAgain } from '@/retry'
import { usedAt, type Tracker } from '@/stores/config'
import { PASSING, quota, readAgain, resets, until, type Quota } from '@/stores/quota'
import { amends, cooled, coolingOf, lastAnswer, now } from '@/stores/state'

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
  const [first, ...others] = cooling.value
  const { refused: said, at = 0 } = reading.value ?? {}

  if (first) {
    const model = first.key.slice(props.tracker.credential.length + 1) // none where all share it
    const more = others.length ? `, and ${count(others.length, 'more model')}` : ''
    const text = cooled(first).text
    return { text: model ? `${model}: ${text}${more}` : text, message: first.message }
  }

  const isStill = said && lastAnswer(props.tracker.credential) < at // or it has answered since
  return isStill ? { text: 'Out of quota', message: said } : undefined
})

const isSilent = computed(() => {
  const { quotas, note, error } = reading.value ?? {}
  return !!reading.value && !quotas?.length && !note && !error && !refused.value
})

function reread() {
  void attempt(() => readAgain(props.tracker.id))
}

// What is not quite spent is not rounded up to it.
function used(q: Quota) {
  const percent = Math.round((q.amount / q.limit) * 100)
  return q.amount < q.limit ? Math.min(percent, 99) : percent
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
  const isCounted = q.limit && q.unit !== '%'

  if (isCounted) said.push(`${amount(q.amount, q.unit)} of ${amount(q.limit, q.unit)}`)
  if (q.limit && q.amount >= q.limit) said.push('spent')
  if (q.resetAt && q.resetAt > now.value) said.push(resets(q.resetAt))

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
  display: flex
  flex-wrap: wrap // a long figure goes under the name
  gap: 6px 12px
  font-size: 12px
  line-height: 16px

  b
    font-weight: 600

  // a hair too wide for its column, as Safari finds it now and then, it would wrap for a frame
  .figure
    margin-left: auto
    white-space: nowrap

  .meter
    position: relative

  .meter,
  .hint
    flex-basis: 100%

// how far the period has run: use beyond it is faster than the limit lasts
.passed
  position: absolute
  inset: -3px auto
  width: 2px
  border-radius: 1px
  background: var(--ink)
  box-shadow: 0 0 0 1px var(--paper)
</style>
