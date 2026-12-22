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
          v-model="upstream"
          :options="found"
          aria-label="Upstream model"
          placeholder="the upstream's name for a model"
          input-debounce="0"
          use-input
          fill-input
          hide-selected
          options-dense
          outlined
          dense
          @filter="suggest"
          @input-value="upstream = $event"
          @focus="opened = upstream"
        )
        q-btn(type="submit" label="Test" :disable="!upstream" :loading="isRunning")

      .lane(v-if="isRunning")
        q-spinner(size="18px")
        span.dim Sending "Say hello." the way a client's request would go.

      p(v-if="refusal") {{ refusal }}

      template(v-if="trial")
        .lane
          i.st(:class="isOK ? 'healthy' : 'failed'")
          b {{ isOK ? 'Answered' : 'Failed' }}
          span.dim {{ trial.status }} · {{ trial.ms }} ms

        TraceSteps(:steps="trial.trace")

        pre.code {{ answer }}

    footer
      q-btn(v-close-popup label="Close")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import TraceSteps from '@/components/TraceSteps.vue'
import { test, upstreamModels, type Trial } from '@/stores/state'
import { written } from '@/yaml'

// One small prompt to a model, or to a credential under an upstream model's name, and how
// it went. It is sent at once where the name is known, and again under any other.
// answered: called with each outcome, one that came after the dialog was closed included.
const props = defineProps<{ what: Parameters<typeof test>[0]; answered?: () => void }>()
const emit = defineEmits<{ done: [] }>()

const trial = ref<Trial>(),
  refusal = ref(''),
  isRunning = ref(false),
  upstream = ref('upstream' in props.what ? props.what.upstream : ''),
  opened = ref(''), // the name in the field when it was entered
  found = ref<string[]>([])

let names: string[] | undefined // what the upstream says it has, asked once

const isOK = computed(() => trial.value!.status < 400)

// An answer cut short, or an error page, is no JSON and is shown as it came.
const answer = computed(() => {
  try {
    return written(JSON.parse(trial.value!.answer))
  } catch {
    return trial.value!.answer
  }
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

async function suggest(typed: string, done: (apply: () => void) => void) {
  if (!('credential' in props.what)) return
  names ??= (await upstreamModels(props.what.credential).catch(() => [])).map(l => l.id)

  // Opened, the list is whole: what stands in the field is the choice, not a search.
  const q = typed === opened.value ? '' : typed.toLowerCase()
  done(() => (found.value = names!.filter(m => m.toLowerCase().includes(q))))
}

if ('model' in props.what || upstream.value) void run()
</script>

<style lang="sass" scoped>
.code
  max-height: 240px
  white-space: pre-wrap
  word-break: break-word
</style>
