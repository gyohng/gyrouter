<template lang="pug">
q-dialog(:model-value="true" @hide="emit('done')")
  .dialog
    header
      h1 Test
      span.mono.dim {{ 'model' in what ? what.model : what.upstream }}
      q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

    .body
      .lane(v-if="!trial && !refusal")
        q-spinner(size="18px")
        span.dim Sending "Say hello." the way a client's request would go.

      p(v-if="refusal") {{ refusal }}

      template(v-if="trial")
        .lane
          i.st(:class="isOK ? 'healthy' : 'failed'")
          b {{ isOK ? 'Answered' : 'Failed' }}
          span.mono.dim {{ trial.status }} · {{ trial.ms }} ms

        TraceSteps(:steps="trial.trace")

        pre.code {{ trial.answer }}

    footer
      q-btn(v-close-popup label="Close")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import TraceSteps from '@/components/TraceSteps.vue'
import { test, type Trial } from '@/stores/state'

// One small prompt to a model, or to a credential under an upstream model's name, and how
// it went.
const props = defineProps<{ what: Parameters<typeof test>[0] }>()
const emit = defineEmits<{ done: [] }>()

const trial = ref<Trial>(),
  refusal = ref('')

const isOK = computed(() => trial.value!.status < 400)

async function run() {
  try {
    trial.value = await test(props.what)
  } catch (e) {
    refusal.value = (e as Error).message
  }
}

void run()
</script>

<style lang="sass" scoped>
.code
  max-height: 240px
  white-space: pre-wrap
  word-break: break-word
</style>
