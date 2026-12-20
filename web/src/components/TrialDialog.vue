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

        ol.trace
          li(v-for="(s, i) in trial.trace" :key="i")
            i.st(:class="s.class ? 'failed' : 'healthy'")
            div
              .lane
                span {{ credentialOf(s.credential)?.name ?? s.credential }}
                span.mono.dim → {{ s.upstream }}
                span.chip(v-if="s.via") as {{ s.via }}
                span.mono.dim.push {{ s.ms }} ms
              p.hint(v-if="s.class") {{ s.class.replace('_', ' ') }} · {{ s.status || 'no answer' }}{{ s.wait ? ` · back ${s.wait}` : '' }}
              p.hint(v-if="s.note") {{ s.note }}
              .chips(v-if="s.learned")
                span.dim learned
                span.chip.mono(v-for="l in s.learned" :key="l") {{ l }}

        pre.code {{ trial.answer }}

    footer
      q-btn(v-close-popup label="Close")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import { credentialOf } from '@/stores/config'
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

  .st
    margin-top: 5px

  li > div
    display: grid
    gap: 6px
    min-width: 0

.code
  max-height: 240px
  white-space: pre-wrap
  word-break: break-word
</style>
