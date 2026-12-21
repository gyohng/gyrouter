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
        svg.qr(:viewBox="`0 0 ${qr.size} ${qr.size}`" role="img" aria-label="QR code of the page")
          path(:d="qr.path")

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
      q-btn(v-close-popup :label="signing.isOver ? 'Done' : 'Close'")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { encode } from 'uqr'
import {
  symOutlinedClose,
  symOutlinedContentCopy,
  symOutlinedOpenInNew,
} from '@quasar/extras/material-symbols-outlined'
import { copy } from '@/attempt'
import { span } from '@/format'
import { beginSignIn, signing } from '@/stores/signin'
import { now } from '@/stores/state'

// Signs a credential in: a code to take to the account's page, until the server hears that
// it went through. Closing it leaves the server waiting, so a sign-in finished later lands.
const props = defineProps<{ credential: string; name: string }>()
const emit = defineEmits<{ done: [] }>()

const refusal = ref('')

const page = computed(() => signing.device!.link ?? signing.device!.url)

// One square per dark module, inside a quiet border of two.
const qr = computed(() => {
  const { data, size } = encode(page.value, { border: 2 })
  const dark = data.flatMap((row, y) => row.map((on, x) => (on ? `M${x} ${y}h1v1h-1z` : '')))

  return { size, path: dark.join('') }
})

function copyCode() {
  void copy(signing.device!.code, 'Code')
}

async function begin() {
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

.qr
  flex: none
  width: 168px
  height: 168px
  border-radius: var(--radius)
  box-shadow: 0 0 0 1px var(--line)
  shape-rendering: crispEdges

  path
    fill: var(--ink)

.usercode
  font-size: 22px
  font-weight: 600
  letter-spacing: 0.08em
</style>
