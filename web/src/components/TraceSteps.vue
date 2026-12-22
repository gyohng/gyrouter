<template lang="pug">
ol.trace
  li(v-for="(s, i) in steps" :key="i")
    i.st(:class="glyph(s)")
    //- no model: the request never came to an account
    p(v-if="!s.model")
      SaidText(:text="s.note!")
    div(v-else)
      .lane
        router-link.to(:to="{ path: '/credentials', query: { id: idOf(s.credential) } }")
          b {{ s.credential }}
        span.dim {{ s.upstream }}
        q-btn.small.push(v-close-popup v-if="fix(s)" :label="fix(s)!.label" :to="fix(s)!.to")
      .chips
        span.chip {{ s.class ? reason(s.class) : 'ok' }}
        span.chip(v-if="s.status") {{ s.status }}
        span.chip {{ s.ms < 1000 ? `${s.ms} ms` : secs(s.ms, 2) }}
        span.chip(v-if="s.via") as {{ s.via }}
        span.chip(v-if="s.wait") back in {{ s.wait }}
        span.chip(v-for="l in s.learned" :key="l") learned: {{ l }}
      p(v-if="s.note")
        SaidText(:text="s.note")
</template>

<script setup lang="ts">
import SaidText from '@/components/SaidText.vue'
import { secs } from '@/format'
import { config, modelOf } from '@/stores/config'
import { LIMITS, reason, type Step } from '@/stores/state'

// The attempts a request took, in order: where each went and how it ended.
defineProps<{ steps: Step[] }>()

// A step names its credential, as it was called then.
function idOf(name: string) {
  return config.credentials.find(c => c.name === name)?.id
}

// Where a failure that will not pass by itself is put right.
function fix(s: Step) {
  const id = idOf(s.credential),
    { model } = s

  if (s.class === 'auth' && id) {
    return { label: 'Change the key', to: { path: '/credentials', query: { id } } }
  }

  if (s.class === 'not_found' && modelOf(model)) {
    return { label: 'Change the target', to: { path: '/models', query: { model } } }
  }
}

function glyph(s: Step) {
  if (!s.class) return 'healthy'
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

  .st
    margin-top: 5px

  p
    font-size: 12px
    line-height: 16px
    color: var(--ink-2)
    overflow-wrap: anywhere
</style>
