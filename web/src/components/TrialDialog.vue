<template lang="pug">
q-dialog(:model-value="true" @show="begin" @hide="emit('done')")
  .dialog
    header
      h1 Test
      span.dim.model(v-if="'model' in what") {{ what.model }}
      q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

    .body
      .unseen(role="status") {{ outcome }}
      form.lane(v-if="'credential' in what" @submit.prevent="run" @focusout.capture="left")
        q-select.grow(
          ref="field"
          :model-value="picked"
          :loading="isListing"
          :readonly="isRunning"
          :options="found"
          aria-label="Upstream model"
          placeholder="the upstream's name for a model"
          input-debounce="0"
          new-value-mode="add-unique"
          use-input
          disable-tab-selection
          fill-input
          hide-selected
          options-dense
          outlined
          dense
          @filter="suggest"
          @update:model-value="pick"
          @input-value="upstream = $event"
          @focus="opened = upstream"
        )
        q-btn(type="submit" label="Test" :disable="!upstream" :loading="isRunning")

      .lane(v-if="isRunning")
        q-spinner(size="18px")
        span.dim Sending "Say hello." the way a client's request would go.

      p.dim(v-else-if="isListing") Asking it what models it has.

      p(v-if="refusal") {{ refusal }}

      template(v-if="trial")
        //- one step that went well says it all
        .lane(v-if="!isOK || trial.trace.length !== 1")
          i.st(:class="isOK ? 'healthy' : 'failed'")
          b {{ isOK ? 'Answered' : 'Failed' }}
          span.dim {{ trial.status }} · {{ trial.ms }} ms

        TraceSteps(:steps="trial.trace")

        template(v-if="said || isTold")
          p.said(v-if="said") {{ said }}
          q-btn.small.whole(
            flat
            :label="isWhole ? 'Hide the whole answer' : 'Show the whole answer'"
            @click="isWhole = !isWhole"
          )
        pre.code(v-if="isWhole || !(said || isTold)") {{ answer }}

    footer
      q-btn(v-if="'model' in what" label="Test again" :loading="isRunning" @click="run")
      q-btn(v-close-popup label="Close")
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { QSelect } from 'quasar'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import TraceSteps from '@/components/TraceSteps.vue'
import { fits } from '@/find'
import { test, upstreamModels, type Trial, type Tried } from '@/stores/state'
import { written } from '@/yaml'

// One small prompt to a model, or to a credential under an upstream model's name, and how
// it went. It is sent at once where the name is known, and again under any other.
// answered: called with each outcome, one that came after the dialog was closed included.
const props = defineProps<{ what: Tried; answered?: () => void }>()
const emit = defineEmits<{ done: [] }>()

const field = ref<QSelect>()

const trial = ref<Trial>(),
  refusal = ref(''),
  isWhole = ref(false),
  isRunning = ref(false),
  isListing = ref(false),
  picked = ref('upstream' in props.what ? props.what.upstream : ''),
  upstream = ref(picked.value), // the name to test, picked or only typed
  opened = ref(''), // the name in the field when it was entered
  found = ref<string[]>([])

let names: Promise<string[]> | undefined // what the upstream says it has, asked once

const isOK = computed(() => trial.value!.status < 400)
const outcome = computed(
  () => refusal.value || (trial.value && (isOK.value ? 'Answered' : 'Failed'))
)

type Answer = {
  choices?: { message?: { content?: string } }[]
  data?: { embedding?: number[] }[]
  error?: { message?: string }
}

// An answer cut short, or an error page, is no JSON and is shown as it came.
const json = computed(() => {
  try {
    return JSON.parse(trial.value!.answer) as Answer
  } catch {
    return undefined
  }
})

const answer = computed(() => (json.value ? written(json.value) : trial.value!.answer))

// What it comes to, which is mostly all there is to know.
const said = computed(() => {
  const vector = json.value?.data?.[0]?.embedding
  if (vector) return `${vector.length} numbers`

  const text = json.value?.choices?.[0]?.message?.content
  return text === '' ? '(an answer without text)' : text
})

// The attempts have said what went wrong.
const isTold = computed(() => {
  const message = json.value?.error?.message
  return trial.value!.trace.some(s => s.note && message?.endsWith(s.note))
})

// What is typed stands when the field is left, which would clear it. The list is a part of it.
function left(e: FocusEvent) {
  const to = e.relatedTarget as Element | null
  if (!to?.closest('.q-menu')) picked.value = upstream.value
}

function pick(name: string) {
  picked.value = upstream.value = name
  void run()
}

async function run() {
  if (isRunning.value) return

  isRunning.value = true
  trial.value = undefined
  refusal.value = ''

  const { what } = props
  try {
    trial.value = await test('model' in what ? what : { ...what, upstream: upstream.value })
  } catch (e) {
    refusal.value = (e as Error).message
  } finally {
    isRunning.value = false
    props.answered?.()
  }
}

// list asks the upstream what it has. That it will not say is an answer of its own, unless a
// test is giving a better one. A family listed as one, its effort in the name, is asked by the
// first of its levels.
async function list(credential: string) {
  isListing.value = true

  try {
    const listed = await upstreamModels(credential)
    return listed.map(l => l.id.replace('{effort}', l.efforts?.[0] ?? ''))
  } catch (e) {
    if (!isBegun()) refusal.value = (e as Error).message
    return []
  } finally {
    isListing.value = false
  }
}

function isBegun() {
  return isRunning.value || !!trial.value
}

async function suggest(typed: string, done: (apply: () => void) => void) {
  if (!('credential' in props.what)) return
  const all = await (names ??= list(props.what.credential))

  // Opened, the list is whole: what stands in the field is the choice, not a search.
  const q = typed === opened.value ? '' : typed
  done(() => (found.value = all.filter(m => fits(m, q))))
}

// With no name to go by, the list is what is needed first. It opens once the dialog has: not
// before is the field one to focus.
async function begin() {
  if (!('credential' in props.what) || upstream.value) return

  const all = await (names ??= list(props.what.credential))
  if (all.length && !isBegun()) field.value?.showPopup()
}

// An answer is the answer of the name above it.
watch(upstream, () => {
  trial.value = undefined
  refusal.value = ''
})

if ('model' in props.what || upstream.value) void run()
</script>

<style lang="sass" scoped>
.model
  padding-block: 6px
  line-height: 16px
  overflow-wrap: anywhere

.said
  font-size: 15px
  line-height: 22px
  overflow-wrap: anywhere

.whole
  justify-self: start
  margin-left: -8px

.code
  max-height: 240px
  white-space: pre-wrap
  word-break: break-word
</style>
