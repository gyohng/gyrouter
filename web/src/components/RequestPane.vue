<template lang="pug">
header.head
  .grow
    .lane
      i.st(:class="ending(row)")
      b {{ verdict }}
      span.dim.push {{ clock(row.ts) }}
    .dim.ellipsis
      | {{ keyName(row.key) }} ·
      |
      router-link.to(:to="{ path: '/models', query: { model: row.model } }") {{ row.model }}
      |
      | · {{ row.api }}{{ row.stream ? ' · stream' : '' }}
    .dim.ellipsis(v-if="row.client") from {{ row.client }}
  q-btn.icon.small(flat :icon="symOutlinedClose" aria-label="Close" @click="emit('close')")

section.sec(v-if="row.trace?.length")
  h2 Trace
  TraceSteps(:steps="row.trace")

section.sec(v-if="isCounted")
  h2 Tokens and cost
  .cols
    dl.kv
      dt Input
      dd {{ whole(row.input) }}
      dt Cache read
      dd {{ whole(row.cacheRead) }}
      dt Cache write
      dd {{ whole(row.cacheWrite) }}
      dt First byte
      dd {{ secs(row.ttft, 2) }}
    dl.kv
      dt Output
      dd {{ whole(row.output) }}
      dt Reasoning
      dd {{ whole(row.reasoning) }}
      dt Cost $
      dd {{ dollars(row.cost) }}
      dt Duration
      dd {{ secs(row.duration, 2) }}
      dt Speed
      dd {{ row.speed ? `${rate(row.speed)} tok/s` : '–' }}

section.bodies
  q-tabs(v-model="tab" align="left" :breakpoint="0" dense)
    q-tab(v-for="(label, name) in BODIES" :key="name" :name="name" :label="label")
  .lane(v-if="shown")
    q-btn.small(
      v-if="json"
      flat
      :label="isRaw ? 'Show YAML' : 'Show JSON'"
      @click="isRaw = !isRaw"
    )
    q-btn.small(v-if="curl" flat label="Copy as curl" @click="copy(curl, 'curl')")
    q-btn.icon.small.push(
      flat
      :icon="symOutlinedContentCopy"
      aria-label="Copy body"
      @click="copy(shown, 'Body')"
    )
  pre.code.grow(v-if="shown") {{ shown }}
  p.dim(v-else-if="bodies") {{ tab in bodies ? 'Nothing went this way.' : 'No bodies are kept of this request.' }}
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedClose, symOutlinedContentCopy } from '@quasar/extras/material-symbols-outlined'
import TraceSteps from '@/components/TraceSteps.vue'
import { copy } from '@/attempt'
import { clock, dollars, rate, secs, whole } from '@/format'
import { keyName } from '@/stores/config'
import { bodiesOf, ending, type Bodies, type Request } from '@/stores/log'
import { reason } from '@/stores/state'
import { isRaw, written } from '@/yaml'

const BODIES = {
  request: 'Received',
  sent: 'Sent upstream',
  received: 'Answered',
  response: 'Returned',
}

// Where each kind of request is sent, for a curl that sends it again. Images and audio go as
// forms, which a log does not keep whole.
const PATHS: Record<string, string> = {
  chat: '/v1/chat/completions',
  responses: '/v1/responses',
  compact: '/v1/responses/compact',
  messages: '/v1/messages',
  count_tokens: '/v1/messages/count_tokens',
  completions: '/v1/completions',
  embeddings: '/v1/embeddings',
}

// One request of the log: how it went, what it cost and what it carried.
const props = defineProps<{ row: Request }>()
const emit = defineEmits<{ close: [] }>()

const tab = ref<keyof Bodies>('request'),
  bodies = ref<Partial<Bodies>>()

const isCounted = computed(() => {
  const { input, output, cacheRead, cacheWrite } = props.row
  return input + output + cacheRead + cacheWrite > 0
})

const verdict = computed(() => {
  const { status, error, attempts } = props.row

  if (error === 'cancelled') return 'The client left'
  if (error) return `${reason(error)} · ${status}`
  return attempts > 1 ? `${status} after falling back` : `${status} answered`
})

// What the body on show holds, if it is JSON; a stream is not, and stays as it came.
const json = computed(() => {
  try {
    return JSON.parse(bodies.value?.[tab.value] ?? '') as unknown
  } catch {
    return undefined
  }
})

const shown = computed(() => (json.value ? written(json.value) : bodies.value?.[tab.value]))

// The key stays out of it: the shell supplies it.
const curl = computed(() => {
  const path = PATHS[props.row.api],
    body = bodies.value?.request
  if (!path || !body) return ''

  const auth = `-H "Authorization: Bearer $GYROUTER_KEY"`,
    type = `-H 'Content-Type: application/json'`

  return `curl ${location.origin}${path} ${auth} ${type} -d '${body.replaceAll("'", "'\\''")}'`
})

async function load() {
  const got = await bodiesOf(props.row.id)

  // Of a failure, what the upstream said comes first, or what gyrouter did in its place.
  if (props.row.error) tab.value = got.received ? 'received' : 'response'
  bodies.value = got
}

void load()
</script>

<style lang="sass" scoped>
.sec
  gap: 12px
  padding: 16px 20px 20px

.cols
  gap: 24px

.bodies
  flex: 1
  display: flex
  flex-direction: column
  gap: 10px
  min-height: 280px
  padding: 4px 20px 20px

.code
  white-space: pre-wrap
  overflow-wrap: anywhere
  overflow-y: auto
</style>
