<template lang="pug">
.asked(v-if="turn.role === 'user'" ref="question")
  div(dir="auto" :class="{ folded: isLong && !isWhole }") {{ turn.text }}
  button.thinking(v-if="isLong" type="button" :aria-expanded="isWhole" @click="unfold")
    | {{ isWhole ? 'Show less' : 'Show all' }}
article.answer(v-else)
  template(v-if="turn.thinking")
    button.thinking(type="button" :aria-expanded="isOpen" @click="toggle")
      q-icon(:name="isOpen ? symOutlinedKeyboardArrowDown : symOutlinedChevronRight")
      | {{ isThinking ? 'Thinking…' : 'Thinking' }}
    MarkdownText.thought(v-if="isOpen" :text="turn.thinking")

  MarkdownText(v-if="turn.text" :text="turn.text")
  .state(v-if="turn.error && !running")
    i.st.failed
    span.said
      SaidText(:text="turn.error")
    q-btn.small(v-if="fix" v-bind="fix")

  //- every answer to the question, by its model and speed
  .chips(v-if="turn.others")
    button.chip.big(
      v-for="(t, i) in takes(turn)"
      :key="i"
      type="button"
      :class="i === at ? 'on' : 'off'"
      :aria-pressed="i === at"
      @click="i === at || emit('flip', i)"
    )
      span.ellipsis(:title="t.model") {{ t.model }}
      span.fast(v-if="t.stats") {{ pace(t.stats) }}

  footer.hint
    i.st.busy(v-if="running")
    ModelName(:id="turn.model!")
    span(v-if="turn.effort") {{ turn.effort }}
    template(v-if="turn.stats")
      b {{ pace(turn.stats) }}
      span first after {{ secs(turn.stats.first) }}
      span {{ secs(turn.stats.duration) }} in all
      span(v-if="!isGuess") {{ counted }}
    slot
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import {
  symOutlinedChevronRight,
  symOutlinedKeyboardArrowDown,
} from '@quasar/extras/material-symbols-outlined'
import MarkdownText from '@/components/MarkdownText.vue'
import ModelName from '@/components/ModelName.vue'
import SaidText from '@/components/SaidText.vue'
import { rate, secs, whole } from '@/format'
import { speed, takes, type Stats, type Turn } from '@/stores/chat'
import { modelOf } from '@/stores/config'
import { cure, modelHealth, targetHealth } from '@/stores/state'

// sought: a search found something in it
const props = defineProps<{ turn: Turn; running: boolean; reading: boolean; sought: boolean }>()
// flip: another answer to the same question is to be shown.
const emit = defineEmits<{ read: []; flip: [at: number] }>()

const at = computed(() => props.turn.at ?? 0)

// A question with a file in it is not to be scrolled past, every time, line by line.
const isLong = computed(() => /^(.*\n){16}|^[^]{1500}/.test(props.turn.text)),
  isWhole = ref(false),
  question = ref<HTMLElement>()

watch(
  () => props.sought,
  is => is && (isWhole.value = true),
  { immediate: true }
)

async function unfold() {
  emit('read')
  isWhole.value = !isWhole.value

  await nextTick()
  if (!isWhole.value) question.value!.scrollIntoView({ block: 'nearest' })
}

// What there still is to put right about the model's targets.
const fix = computed(() => {
  const m = props.turn.error ? modelOf(props.turn.model!) : undefined
  const found = m?.targets.map(t => cure(t, targetHealth(t))).find(Boolean)
  if (found || !m || modelHealth(m).state !== 'out') return found

  return { label: 'Open the targets', to: { path: '/models', query: { model: m.id } } }
})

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

function pace(stats: Stats) {
  return `${stats.input === undefined ? '≈ ' : ''}${rate(speed(stats))} tok/s`
}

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

  .thinking
    margin-top: 6px

.folded
  max-height: 220px
  overflow: hidden
  mask-image: linear-gradient(#000 70%, transparent)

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

.chip
  max-width: 100%

.fast
  margin-left: 6px
  font-weight: 400
  color: var(--ink-3)

footer
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: 4px 14px
  min-height: 24px

  b
    color: var(--ink)
</style>
