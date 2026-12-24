<template lang="pug">
q-dialog(:model-value="true" @hide="emit('done')")
  .dialog
    header
      h1 Sign in
      span.dim {{ name }}
      q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

    .body
      .lane(v-if="!signing.device && !refusal")
        q-spinner(size="18px")
        span.dim Asking for a code.

      p(v-if="refusal") {{ refusal }}

      .pair(v-if="signing.device && !signing.isOver")
        QrCode(:text="page" label="QR code of the page")

        .stack
          p Open the page, sign in to the account and enter the code. A phone can scan its way there.
          .lane
            span.usercode.mono {{ signing.device.code }}
            q-btn.icon(
              flat
              :icon="symOutlinedContentCopy"
              aria-label="Copy the code"
              @click="copyCode"
            )
          q-btn(
            :icon-right="symOutlinedOpenInNew"
            label="Open the page"
            :href="page"
            target="_blank"
          )
          dl.kv
            dt Page
            dd {{ signing.device.url }}
            dt Code expires in
            dd {{ span(signing.device.expires - now) }}
          .lane.dim
            q-spinner(size="14px")
            | Waiting for the sign-in.

      .lane(v-if="signing.isOver")
        i.st(:class="signing.failure ? 'failed' : 'healthy'")
        b {{ signing.failure ? 'Not signed in' : 'Signed in' }}
        span.dim {{ signing.failure || 'The token renews itself from here on.' }}

    footer
      q-btn(v-if="refusal || signing.failure" color="dark" label="Try again" @click="begin")
      q-btn(v-close-popup :label="signing.isOver ? 'Done' : 'Close'")
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  symOutlinedClose,
  symOutlinedContentCopy,
  symOutlinedOpenInNew,
} from '@quasar/extras/material-symbols-outlined'
import QrCode from '@/components/QrCode.vue'
import { copy } from '@/attempt'
import { span } from '@/format'
import { credentialOf } from '@/stores/config'
import { rereadOf } from '@/stores/quota'
import { beginSignIn, signing } from '@/stores/signin'
import { now } from '@/stores/state'

// Signs a credential in: a code to take to the account's page, until the server hears that
// it went through. Closing it leaves the server waiting, so a sign-in finished later lands.
const props = defineProps<{ credential: string; name: string }>()
const emit = defineEmits<{ done: [] }>()

const refusal = ref('')

const page = computed(() => signing.device!.link ?? signing.device!.url)

function copyCode() {
  void copy(signing.device!.code, 'Code')
}

// A phone may drop the connection while the account's page is in front, and miss the word that
// it went through. The credential, loaded again since, has it. One that was signed in all along
// may only have had its token renewed.
watch(
  () => credentialOf(props.credential)?.oauth?.expires,
  (until, was) => {
    if (was || !until || !signing.device || signing.isOver) return

    signing.isOver = true
    rereadOf(props.credential)
  }
)

async function begin() {
  refusal.value = ''
  try {
    await beginSignIn(props.credential)
  } catch (e) {
    refusal.value = (e as Error).message
  }
}

void begin()
</script>

<style lang="sass" scoped>
.pair
  display: flex
  flex-wrap: wrap
  align-items: flex-start
  gap: 20px

  > .stack
    flex: 1
    min-width: 240px
    gap: 12px

.usercode
  font-size: 22px
  font-weight: 600
  letter-spacing: 0.08em
</style>
