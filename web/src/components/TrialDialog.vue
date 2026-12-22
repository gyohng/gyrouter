<template lang="pug">
q-dialog(:model-value="true" @hide="emit('done')")
  .dialog
    header
      h1 Test
      span.dim(v-if="'model' in what") {{ what.model }}
      q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

    .body
      form.lane(v-if="'credential' in what" @submit.prevent="run")
        q-select.grow(
          ref="field"
          v-model="upstream"
          :loading="isListing"
          :options="found"
          aria-label="Upstream model"
          placeholder="the upstream's name for a model"
          input-debounce="0"
          new-value-mode="add-unique"
          use-input
          fill-input
          hide-selected
          options-dense
          outlined
          dense
          @filter="suggest"
          @update:model-value="run"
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
        .lane
          i.st(:class="isOK ? 'healthy' : 'failed'")
          b {{ isOK ? 'Answered' : 'Failed' }}
          span.dim {{ trial.status }} · {{ trial.ms }} ms

        TraceSteps(:steps="trial.trace")

        template(v-if="said")
          p.said {{ said }}
          q-btn.small.whole(
            flat
            :label="isWhole ? 'Hide the whole answer' : 'Show the whole answer'"
            @click="isWhole = !isWhole"
          )
        pre.code(v-if="!said || isWhole") {{ answer }}

    footer
      q-btn(v-close-popup label="Close")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { QSelect } from 'quasar'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import TraceSteps from '@/components/TraceSteps.vue'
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
  upstream = ref('upstream' in props.what ? props.what.upstream : ''),
  opened = ref(''), // the name in the field when it was entered
  found = ref<string[]>([])

let names: string[] | undefined // what the upstream says it has, asked once

const isOK = computed(() => trial.value!.status < 400)

type Answer = {
  choices?: { message?: { content?: string } }[]
  data?: { embedding?: number[] }[]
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
  return vector ? `${vector.length} numbers` : json.value?.choices?.[0]?.message?.content
})

async function run() {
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

// list asks the upstream what it has. That it will not say is an answer of its own.
async function list(credential: string) {
  isListing.value = true

  try {
    names = (await upstreamModels(credential)).map(l => l.id)
  } catch (e) {
    names = []
    refusal.value = (e as Error).message
  } finally {
    isListing.value = false
  }
}

async function suggest(typed: string, done: (apply: () => void) => void) {
  if (!('credential' in props.what)) return
  if (!names) await list(props.what.credential)

  // Opened, the list is whole: what stands in the field is the choice, not a search.
  const q = typed === opened.value ? '' : typed.toLowerCase()
  done(() => (found.value = names!.filter(m => m.toLowerCase().includes(q))))
}

// With no name to go by, the list is what is needed first.
async function begin(credential: string) {
  await list(credential)
  if (names?.length) field.value?.showPopup()
}

if ('model' in props.what || upstream.value) void run()
else void begin(props.what.credential)
</script>

<style lang="sass" scoped>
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
