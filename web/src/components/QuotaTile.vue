<template lang="pug">
article.box.tile(:id="tracker.id" :style="{ gridRow: `span ${height + 16}` }")
  q-resize-observer(:debounce="0" @resize="height = $event.height")
  header.lane
    q-icon.grip(
      :name="symOutlinedDragIndicator"
      tabindex="0"
      role="button"
      aria-label="Move: drag it, or use the arrow keys"
    )
    h3.ellipsis {{ tracker.name }}
    span.chip(v-if="reading?.plan") {{ reading.plan }}
    q-btn.icon.small.push(flat :icon="symOutlinedEdit" aria-label="Edit" @click="emit('edit')")
    q-btn.icon.small(
      flat
      :icon="symOutlinedRefresh"
      :loading="quota.reading[tracker.id]"
      aria-label="Read again"
      @click="reread"
    )

  p.hint
    router-link.to(:to="{ path: '/credentials', query: { id: tracker.credential } }")
      | {{ credentialName(tracker.credential) }}
    |
    | ·
    | {{ read }}
    template(v-if="UNOFFICIAL.includes(tracker.kind)")
      |
      | ·
      |
      span(title="Read from an endpoint its vendor does not document")
        q-icon(:name="symOutlinedWarning" size="14px")
        |
        | undocumented

  p(v-if="reading?.error")
    SaidText(:text="reading.error")
  .lane(v-if="reading?.error && PASSING.includes(tracker.kind)")
    q-btn.small(label="Send it a request" @click="isAsking = true")

  .note.refused(v-if="refused")
    q-icon(:name="symOutlinedBlock")
    span
      b {{ refused.text }}.
      |
      | The upstream said: “#[SaidText(:text="refused.message")]”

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
import {
  symOutlinedBlock,
  symOutlinedDragIndicator,
  symOutlinedEdit,
  symOutlinedRefresh,
  symOutlinedWarning,
} from '@quasar/extras/material-symbols-outlined'
import SaidText from '@/components/SaidText.vue'
import TrialDialog from '@/components/TrialDialog.vue'
import { attempt } from '@/attempt'
import { ago, clock, short, span, whole } from '@/format'
import { isPast, paceOf } from '@/pace'
import { credentialName, usedAt, type Tracker } from '@/stores/config'
import { PASSING, quota, readAgain, UNOFFICIAL, type Quota } from '@/stores/quota'
import { cooled, now, state } from '@/stores/state'
import { DAY } from '@/timeline'

// What one tracker last read of its account.
const props = defineProps<{ tracker: Tracker }>()
const emit = defineEmits<{ edit: [] }>()

const isAsking = ref(false),
  height = ref(200)

const reading = computed(() => quota.readings[props.tracker.id])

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

// A limit no figure shows, as Kimi's monthly total, still shows in how the upstream answers:
// the credential is cooling for its quota, or the tracker's own check was refused for it.
const refused = computed(() => {
  const id = props.tracker.credential
  const isOurs = (key: string) => key === id || key.startsWith(`${id}/`)
  const cooling = state.cooling.find(c => c.class === 'quota' && isOurs(c.key))
  const said = reading.value?.refused

  if (cooling) return { text: cooled(cooling).text, message: cooling.message }
  return said ? { text: 'Out of quota', message: said } : undefined
})

const read = computed(() => {
  if (!reading.value) return quota.reading[props.tracker.id] ? 'reading…' : 'not read yet'
  if (!PASSING.includes(props.tracker.kind)) return `read at ${clock(reading.value.at)}`

  if (reading.value.error) return 'nothing read'

  const age = now.value - reading.value.at
  return age < DAY ? `from the answer at ${clock(reading.value.at)}` : `from ${ago(age)} ago`
})

function reread() {
  void attempt(() => readAgain(props.tracker.id))
}

function used(q: Quota) {
  return Math.round((q.amount / q.limit) * 100)
}

function amount(n: number, unit: string) {
  if (unit === 'tokens' || unit === 'requests') return n < 10_000 ? whole(n) : short(n)
  return n.toFixed(2)
}

function figure(q: Quota) {
  return q.limit ? `${used(q)}%` : `${amount(q.amount, q.unit)} ${q.unit}`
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
  if (left > 0) said.push(`resets in ${span(left)}`)

  return said.map(s => ` · ${s}`).join('')
}

function level(q: Quota) {
  if (used(q) >= 100) return 'full'
  return used(q) >= 80 ? 'warn' : ''
}
</script>

<style lang="sass" scoped>
.tile
  position: relative // for what measures it
  align-self: start

.refused
  background: var(--cooling-wash)

  .q-icon
    color: var(--cooling)

.grip
  margin-left: -4px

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

.hint .q-icon
  vertical-align: -2px
</style>
