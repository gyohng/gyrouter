<template lang="pug">
ol.trace
  li(v-for="(s, i) in steps" :key="i")
    i.st(:class="glyph(s)")
    //- no model: the request never came to an account
    p(v-if="!s.model")
      SaidText(:text="s.note!")
    .lane.skipped(v-else-if="s.skipped")
      span
        router-link.to(v-if="idOf(s)" :to="{ path: '/credentials', query: { id: idOf(s) } }")
          b {{ s.credential }}
        b(v-else) {{ s.credential }}
        |
        | {{ s.upstream }} was skipped: {{ whySkipped(s) }}
      q-btn.small.push(v-if="fix(s)" :label="fix(s)!.label" :to="fix(s)!.to")
    div(v-else)
      .lane
        router-link.to(v-if="idOf(s)" :to="{ path: '/credentials', query: { id: idOf(s) } }")
          b {{ s.credential }}
        b(v-else) {{ s.credential }}
        span.dim {{ s.upstream }}
        q-btn.small.push(v-if="fix(s)" :label="fix(s)!.label" :to="fix(s)!.to")
      .chips
        span.chip {{ s.class ? reason(s.class, s.note) : 'ok' }}
        //- an error inside an answer, whose status says it went well
        span.chip(v-if="s.status && !(s.class && s.status === 200)") {{ s.status }}
        span.chip {{ s.ms < 1000 ? `${s.ms} ms` : secs(s.ms, 2) }}
        span.chip(v-if="s.via") as {{ s.via }}
        span.chip(v-if="s.wait") back in {{ trimmed(s.wait) }}
        span.chip(v-for="l in s.learned" :key="l") learned: {{ l }}
      p(v-if="s.note")
        SaidText(:text="s.note")
</template>

<script setup lang="ts">
import SaidText from '@/components/SaidText.vue'
import { secs } from '@/format'
import { config, credentialOf, modelOf, policyOf } from '@/stores/config'
import {
  amends,
  coolingOf,
  credentialHealth,
  installing,
  isMissing,
  isOf,
  LIMITS,
  mending,
  reason,
  SILENT,
  type Step,
} from '@/stores/state'

// The attempts a request took, in order: where each went and how it ended.
defineProps<{ steps: Step[] }>()

// A step names its credential as it was called then.
function idOf({ id, credential }: Step) {
  return config.credentials.find(c => (id ? c.id === id : c.name === credential))?.id
}

// Where a failure that will not pass by itself is put right, while it still is to be.
function fix(s: Step) {
  const id = idOf(s),
    { model } = s

  if (id && isShut(id)) {
    if (isMissing(id, s.note ?? '')) return installing(id)
    if (s.class === 'auth') return mending(id)
  }

  const target = `${id}/${s.upstream}`
  if (s.class === 'not_found' && modelOf(model)?.targets.some(t => isOf(t, target))) {
    const query = { model, target }
    return { label: 'Change the target', to: { path: '/models', query } }
  }

  const cure = id && coolingOf(id).some(c => c.message === s.note) && amends(id, s.note!)
  if (cure) return cure

  // What was set here is changed here.
  if (id && isFull(s) && credentialOf(id)?.limit)
    return { label: 'Change the limit', to: { path: '/credentials', query: { id, limit: null } } }

  const m = modelOf(model),
    lacks = s.note?.split(`${model} takes no `)[1]
  if (m?.meta.input.length && lacks && !m.meta.input.includes(lacks))
    return { label: 'Change what it takes', to: { path: '/models', query: { model, takes: null } } }

  if (m && SILENT.test(s.note ?? ''))
    return {
      label: 'Change the wait',
      to: { path: '/policies', query: { id: policyOf(m).id }, hash: '#wait' },
    }
}

function isShut(id: string) {
  const { state, cooling } = credentialHealth(id)
  return state === 'out' || cooling?.class === 'auth'
}

// Passed over with nothing amiss: it had as many requests as it may.
function isFull(s: Step) {
  return s.skipped && !s.class
}

// "10m0s" → "10m"
function trimmed(wait: string) {
  return wait.replace(/(?<=[hm])0[ms]/g, '')
}

function whySkipped(s: Step) {
  const why = isFull(s) ? 'at its limit of concurrent requests' : reason(s.class!).toLowerCase()
  return s.wait ? `${why}, for another ${trimmed(s.wait)}` : why
}

function glyph(s: Step) {
  if (s.skipped) return 'untried'
  if (!s.class) return 'healthy'
  if (s.class === 'cancelled') return 'out'
  return LIMITS.includes(s.class) ? 'cooling' : 'failed'
}
</script>

<style lang="sass" scoped>
.trace
  margin: 0
  padding: 0
  list-style: none

  li
    display: grid
    grid-template-columns: 10px minmax(0, 1fr)
    gap: 6px 10px
    padding: 10px 0

    + li
      border-top: 1px solid var(--line)

    &:first-child
      padding-top: 0

    &:last-child
      padding-bottom: 0

    > div
      display: grid
      gap: 6px
      min-width: 0

  .lane
    flex-wrap: wrap
    gap: 2px 8px
    overflow-wrap: anywhere

    // on a phone the upstream's name goes under the account's, not between it and its button
    @media (max-width: 760px)
      .dim
        order: 1
        flex-basis: 100%

  .st
    margin-top: 5px

  > li > .skipped
    display: flex
    flex-wrap: nowrap
    font-size: 12px
    line-height: 16px
    color: var(--ink-3)

  p
    font-size: 12px
    line-height: 16px
    color: var(--ink-2)
    overflow-wrap: anywhere
</style>
