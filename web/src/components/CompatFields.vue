<template lang="pug">
.stack
  .cols.c3
    label.field(v-for="c in CHOICES" :key="c.key")
      span.label {{ c.label }}
      q-select(
        :model-value="compat[c.key] ?? ''"
        :options="optionsOf(c)"
        emit-value
        map-options
        options-dense
        outlined
        dense
        @update:model-value="compat[c.key] = $event"
      )
      span.hint {{ c.hint }}

  .cols
    .flag(v-for="f in FLAGS" :key="f.key")
      q-toggle(
        :model-value="compat[f.key] || under?.[f.key]"
        :label="f.label"
        :disable="under?.[f.key]"
        dense
        @update:model-value="compat[f.key] = $event"
      )
      span.hint {{ under?.[f.key] ? 'On for the whole credential.' : f.hint }}
</template>

<script setup lang="ts">
import type { Compat } from '@/stores/config'

// The quirks of an endpoint. Unset, each is the ordinary behaviour.
const compat = defineModel<Compat>({ required: true })

// A target's are laid over those of its credential, and cannot take one away.
const { under } = defineProps<{ under?: Compat }>()

const SPELLINGS = [
  'effort',
  'reasoning',
  'adaptive',
  'budget',
  'toggle',
  'string',
  'qwen',
  'template',
  'off',
]

const unset = { label: 'unset', value: '' }
const named = (names: string[]) => [unset, ...names.map(n => ({ label: n, value: n }))]

const CHOICES = [
  {
    key: 'thinking',
    label: 'Effort is spelled',
    hint: 'Unset keeps the spelling the client used, or the default of the dialect.',
    options: named(SPELLINGS),
  },
  {
    key: 'maxTokens',
    label: 'The output cap is named',
    hint: 'On chat. Unset keeps the name the client used.',
    options: named(['max_tokens', 'max_completion_tokens']),
  },
  {
    key: 'cacheTTL',
    label: 'Cache lifetime',
    hint: 'For the breakpoints gyrouter adds when it translates to messages. Those a client sets keep their own.',
    options: [
      { label: '5m', value: '' },
      { label: '1h', value: '1h' },
    ],
  },
] as const

const FLAGS = [
  {
    key: 'noDeveloper',
    label: 'No developer role',
    hint: 'The endpoint only knows system: developer messages are sent as that.',
  },
  {
    key: 'noStreamUsage',
    label: 'No stream usage',
    hint: 'The endpoint rejects stream_options, so streams are not asked for usage.',
  },
  {
    key: 'replayReasoning',
    label: 'Replay reasoning',
    hint: 'The model reads its own earlier reasoning: translated requests carry it.',
  },
  {
    key: 'noAutoCache',
    label: 'No cache breakpoints',
    hint: 'The endpoint rejects cache_control: none are added to translated requests.',
  },
  {
    key: 'cacheControl',
    label: 'Breakpoints on chat',
    hint: 'The endpoint honours cache_control inside chat content.',
  },
  {
    key: 'promptCacheKey',
    label: 'Derive a cache key',
    hint: 'Send prompt_cache_key from the session when the client sent none.',
  },
  {
    key: 'noPipe',
    label: 'Never pipe',
    hint: 'Its stream is not quite its dialect: every answer is rebuilt.',
  },
] as const

// Left alone, a target's choice is that of its credential.
function optionsOf({ key, options }: (typeof CHOICES)[number]) {
  const set = under?.[key]
  if (!set) return [...options]

  return [{ label: set, value: '' }, ...options.filter(o => o.value && o.value !== set)]
}
</script>

<style lang="sass" scoped>
.flag
  display: grid
  gap: 4px
  align-content: start

  .hint
    padding-left: 34px
</style>
