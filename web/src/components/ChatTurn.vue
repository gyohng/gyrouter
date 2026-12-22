<template lang="pug">
.asked(v-if="turn.role === 'user'") {{ turn.text }}
article.answer(v-else)
  template(v-if="turn.thinking")
    button.thinking(type="button" :aria-expanded="isOpen" @click="toggle")
      q-icon(:name="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight")
      | {{ isThinking ? 'Thinking…' : 'Thinking' }}
    MarkdownText.thought(v-if="isOpen" :text="turn.thinking")

  MarkdownText(v-if="turn.text" :text="turn.text")
  .state(v-if="turn.error")
    i.st.failed
    span.said {{ turn.error }}
    q-btn.small(v-if="fix" v-bind="fix")

  footer.hint
    i.st.busy(v-if="running")
    .takes(v-if="turn.others")
      q-btn.icon.small(
        flat
        :icon="symOutlinedChevronLeft"
        aria-label="The answer before"
        :disable="!at"
        @click="emit('flip', at - 1)"
      )
      | {{ at + 1 }} of {{ turn.others.length + 1 }}
      q-btn.icon.small(
        flat
        :icon="symOutlinedChevronRight"
        aria-label="The next answer"
        :disable="at === turn.others.length"
        @click="emit('flip', at + 1)"
      )
    ModelName(:id="turn.model!")
    span(v-if="turn.effort") {{ turn.effort }}
    template(v-if="turn.stats")
      b {{ isGuess ? '≈ ' : '' }}{{ rate(speed(turn.stats)) }} tok/s
      span first after {{ secs(turn.stats.first) }}
      span {{ secs(turn.stats.duration) }} in all
      span(v-if="!isGuess") {{ counted }}
    slot
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  symOutlinedChevronLeft,
  symOutlinedChevronRight,
  symOutlinedKeyboardArrowDown,
} from '@quasar/extras/material-symbols-outlined'
import MarkdownText from '@/components/MarkdownText.vue'
import ModelName from '@/components/ModelName.vue'
import { rate, secs, whole } from '@/format'
import { speed, type Turn } from '@/stores/chat'
import { modelOf, type Target } from '@/stores/config'
import { isRefused, mending, remedy, targetHealth } from '@/stores/state'

const props = defineProps<{ turn: Turn; running: boolean; reading: boolean }>()
// flip: another answer to the same question is to be shown.
const emit = defineEmits<{ read: []; flip: [at: number] }>()

const at = computed(() => props.turn.at ?? 0)

// What there still is to put right about the model's targets.
const fix = computed(() => {
  const targets = props.turn.error ? modelOf(props.turn.model!)?.targets : undefined
  return targets?.map(fixOf).find(Boolean)
})

function fixOf(t: Target) {
  const health = targetHealth(t)
  if (isRefused(t, health)) return mending(t.credential!)
  return health.cooling && remedy(health.cooling)
}

const picked = ref<boolean>()

// Thinking shows while it is all there is, and folds away once the answer begins, unless one
// has scrolled up to read it.
const isThinking = computed(() => props.running && !props.turn.text)
const isOpen = computed({
  get: () => picked.value ?? isThinking.value,
  set: open => (picked.value = open),
})

function toggle() {
  isOpen.value = !isOpen.value
  if (isOpen.value) emit('read')
}

watch(isThinking, isStill => {
  if (!isStill && props.reading) picked.value ??= true
})

const isGuess = computed(() => props.turn.stats?.input === undefined)

const counted = computed(() => {
  const { input = 0, cached, output, reasoning } = props.turn.stats!
  const read = cached ? ` (${whole(cached)} cached)` : ''
  const thought = reasoning ? ` (${whole(reasoning)} thinking)` : ''

  return `${whole(input)}${read} in, ${whole(output)}${thought} out`
})
</script>

<style lang="sass" scoped>
.asked
  justify-self: end
  max-width: 85%
  padding: 8px 14px
  border-radius: var(--radius-lg)
  background: var(--well)
  font-size: 14px
  line-height: 22px
  white-space: pre-wrap
  overflow-wrap: anywhere

.answer
  display: grid
  grid-template-columns: minmax(0, 1fr)
  gap: 10px

.thinking
  display: inline-flex
  align-items: center
  justify-self: start
  gap: 4px
  padding: 0
  border: 0
  background: none
  font: 500 13px/20px var(--sans)
  color: var(--ink-3)
  cursor: pointer

  &:hover
    color: var(--ink)

.thought
  padding-left: 12px
  border-left: 1px solid var(--line-strong)
  font-size: 13px
  line-height: 20px
  color: var(--ink-3)

.said
  white-space: pre-wrap
  overflow-wrap: anywhere

.takes
  display: flex
  align-items: center
  margin-left: -6px
  color: var(--ink-2)

footer
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: 4px 14px
  min-height: 24px

  b
    color: var(--ink)
</style>
