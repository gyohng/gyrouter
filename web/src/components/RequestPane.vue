<template lang="pug">
header.head
  .grow
    .lane
      i.st(:class="ending(row)")
      b {{ verdict }}
      span.dim.push {{ moment(row.ts) }}
    .dim
      button.to(v-if="key" type="button" @click="editing = key") {{ key.name }}
      template(v-else) {{ keyName(row.key) }}
      |
      | ·
      |
      router-link.to(
        v-if="modelOf(row.model)"
        :to="{ path: '/models', query: { model: row.model } }"
      ) {{ row.model }}
      template(v-else) {{ row.model }}
    .dim
      | {{ row.api }}{{ row.stream ? ', streamed' : '' }}{{ row.client && `, from ${row.client}` }}
  slot
  q-btn.icon.small(flat :icon="symOutlinedClose" aria-label="Close" @click="emit('close')")

section.sec(v-if="row.trace?.length")
  header
    h2 Trace
    .lane.push
      q-btn.small(
        v-if="row.error && !isAmongLike"
        label="Others like it"
        :title="`${reason(row.error)} for ${row.model}`"
        @click="narrow"
      )
      q-btn.small(
        v-if="key && row.error === 'key_limit'"
        label="Change the limit"
        @click="editing = key"
      )
      q-btn.small(
        v-if="key && !key.enabled && row.error === 'key_off'"
        label="Switch it on"
        @click="enable(key)"
      )
      q-btn.small(
        v-if="key && isDenied"
        :label="allowed ? 'Allow this model' : 'Change the key'"
        :title="allowed && `Lets ${key.name} use ${row.model}`"
        @click="allowed ? allow(key, row.model) : (editing = key)"
      )
      q-btn.small(
        v-if="meant"
        :label="`Make it a name of ${meant}`"
        :title="`${row.model} then answers as ${meant}, for the keys that may use that`"
        @click="name(meant)"
      )
      q-btn.small(
        v-if="isUnknown"
        label="Make this model"
        :to="{ path: '/models', query: { named: row.model } }"
      )
      q-btn.small(
        v-if="isAlone"
        label="Add a fallback"
        :to="{ path: '/models', query: { model: row.model, fallback: '' } }"
      )
  TraceSteps(:steps="row.trace")

KeyDialog(
  v-if="editing"
  :key="editing.id"
  :item="editing"
  :at="limit"
  @made="offer($event)"
  @copy="editing = $event"
  @done="editing = undefined"
)

section.sec(v-if="isCounted")
  h2 Tokens and cost
  dl.facts
    .kv(v-for="[name, value] in facts" :key="name")
      dt {{ name }}
      dd {{ value }}
    .kv(v-if="!row.cost && modelOf(row.served) && isPaid(row.credential, row.served)")
      dt Cost $
      dd(v-if="hasPrice(row.served)") No price then
      dd(v-else)
        router-link(:to="{ path: '/models', query: { model: row.served, price: '' } }") Set a price

section.sec(v-if="isBare")
  p.hint(v-if="row.error === 'key_limit'") Refused for the key's limit. Its content was not kept.
  p.hint(v-else-if="/^(key_off$|model_)/.test(row.error)") It went no further, and its content was not kept.
  p.hint(v-else)
    | The content of this request is not kept.
    |
    router-link(to="/settings#keep-bodies") The settings
    |
    | {{ keeping }}.
section.bodies(v-else-if="bodies || failure")
  q-tabs(v-model="tab" align="left" :breakpoint="0" dense @update:model-value="picked = $event")
    q-tab(v-if="words" name="words" label="In words")
    q-tab(v-for="(label, name) in BODIES" :key="name" :name="name" :label="label")
  .lane(v-if="shown || tab === 'words'")
    q-btn.small(
      v-if="json"
      flat
      :label="isRaw ? 'Show YAML' : 'Show JSON'"
      @click="isRaw = !isRaw"
    )
    q-btn.small(v-if="canAsk" flat label="Ask in Chat" @click="ask")
    q-btn.small(v-if="curl" flat label="Copy as curl" @click="copy(curl, 'curl')")
    q-btn.icon.small.push(
      v-if="shown"
      flat
      :icon="symOutlinedContentCopy"
      :aria-label="tab === 'words' ? 'Copy answer' : 'Copy body'"
      @click="copy(shown, tab === 'words' ? 'Answer' : 'Body')"
    )
  template(v-if="tab === 'words' && words")
    p.asked(v-if="words.asked" dir="auto") {{ words.asked }}
    MarkdownText(v-if="words.text" :text="words.text")
    p.call(v-for="(c, i) in words.calls" :key="i")
      b {{ c.name }}
      |
      | {{ c.input }}
    p.dim(v-if="words.isShort")
      | {{ words.text ? 'It stops here' : 'It ended before it said anything' }}: the limit on output tokens was reached.
  pre.code(v-else-if="shown") {{ shown }}
  p.dim(v-else-if="bodies") Nothing was sent here.
  .lane(v-else-if="failure")
    span.dim {{ failure }}
    q-btn.small(label="Try again" @click="load")
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Screen } from 'quasar'
import { symOutlinedClose, symOutlinedContentCopy } from '@quasar/extras/material-symbols-outlined'
import KeyDialog from '@/components/KeyDialog.vue'
import TraceSteps from '@/components/TraceSteps.vue'
import { allow } from '@/allow'
import { attempt, copy } from '@/attempt'
import { undoably } from '@/erase'
import { useOffer } from '@/offer'
import { moment, dollars, rate, secs, whole } from '@/format'
import { answered, asked, CUT } from '@/said'
import { prompt } from '@/stores/analytics'
import { draftChat } from '@/stores/chat'
import { alias, allowing, allows, config, hasPrice, isPaid, isParked } from '@/stores/config'
import { keyName, modelOf, save, type Key } from '@/stores/config'
import { bodiesOf, culprit, ending, log, type Bodies, type Request } from '@/stores/log'
import { LIMITS, reason } from '@/stores/state'
import { isRaw, written } from '@/yaml'

// It brings a highlighter of code with it, which the rest of the log does without.
const MarkdownText = defineAsyncComponent(() => import('@/components/MarkdownText.vue'))

const BODIES = {
  request: 'Received',
  sent: 'Sent',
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

type Part = keyof Bodies | 'words'

// One request of the log: how it went, what it cost and what it carried.
const props = defineProps<{ row: Request }>()
const emit = defineEmits<{ close: [] }>()

const route = useRoute(),
  router = useRouter()

// The part picked by hand, for the next request to open on.
const picked = defineModel<Part>('picked')

const tab = ref<Part>('request'),
  bodies = ref<Partial<Bodies>>()

const isCounted = computed(() => {
  const { input, output, cacheRead, cacheWrite } = props.row
  return input + output + cacheRead + cacheWrite > 0
})

// The admin's own requests, and those of a key that is gone, have none to change.
const key = computed(() => config.keys.find(k => k.id === props.row.key))
const editing = ref<Key>()

// The limit of its key that it ran into.
const limit = computed(() => {
  if (props.row.error !== 'key_limit') return
  return props.row.trace?.[0]?.note?.endsWith('a minute') ? 'rate' : 'daily'
})

function enable(k: Key) {
  void attempt(() => save('keys', { ...k, enabled: true }), `${k.name} is on`)
}

const isUnknown = computed(() => props.row.error === 'model_not_found' && !modelOf(props.row.model))

// The nearest of the names the refusal suggested.
const meant = computed(() => {
  const note = props.row.trace?.[0]?.note ?? '',
    id = /did you mean (.+?)( or |\?$)/.exec(note)?.[1]

  return isUnknown.value && id && modelOf(id) ? id : ''
})

function name(of: string) {
  const { model } = props.row
  void undoably(
    () => alias(model, of),
    `${model} is ${of} by another name`,
    `${model} is gone again`
  )
}

// Its key may not use the model to this day.
const isDenied = computed(() => {
  const { error, model } = props.row
  return error === 'model_denied' && !!modelOf(model) && !allows(key.value!, model)
})
const allowed = computed(() => key.value && allowing(key.value, props.row.model))

// It failed for want of another target, which it still has not got.
const isAlone = computed(() => {
  const { model, trace } = props.row,
    error = culprit(props.row)?.class ?? props.row.error
  const isPassing = [...LIMITS, 'server', 'network', 'unasked'].includes(error)
  const isKeys = trace?.[0]?.note?.startsWith('this key') // the limit is its key's own
  const targets = modelOf(model)?.targets.filter(t => !isParked(t))

  return isPassing && !isKeys && targets?.length === 1
})

// The filters that leave the log with the same failure of the same model.
const like = computed(() => ({ model: props.row.model, error: props.row.error }))

// A step, so that Back returns from it. Over the list, the request closes.
function narrow() {
  const id = Screen.width > 1200 ? props.row.id : undefined
  void router.push({ query: { ...route.query, window: log.window, ...like.value, id } })
}

const isAmongLike = computed(() => log.model === like.value.model && log.error === like.value.error)

// What it came to, two to a line, without what there was none of.
const facts = computed(() => {
  const r = props.row
  const all: [string, number, string][] = [
    ['Input', prompt(r), whole(prompt(r))],
    ['Output', r.output, whole(r.output)],
    ['Cache read', r.cacheRead, whole(r.cacheRead)],
    ['Cache write', r.cacheWrite, whole(r.cacheWrite)],
    ['Reasoning', r.reasoning, whole(r.reasoning)],
    ['Cost $', r.cost, dollars(r.cost)],
    ['First byte', r.ttft, secs(r.ttft, 2)],
    ['Duration', r.duration, secs(r.duration, 2)],
    ['Tok/s', r.speed, rate(r.speed)],
  ]

  return all.filter(([, n]) => n).map(([name, , value]) => [name, value] as const)
})

const verdict = computed(() => {
  const { status, error, attempts, trace } = props.row,
    note = trace.findLast(s => s.class === error)?.note

  if (error === 'cancelled') return 'The client left, or it was stopped here'
  if (error) return `${reason(error, note)} · ${status}`
  return attempts > 1 ? `${status} after falling back` : `${status} answered`
})

// Nothing was kept of it, or no longer is.
const isBare = computed(() => !!bodies.value && !Object.keys(bodies.value).length)

const keeping = computed(() => {
  const { bodies, bodyRows } = config.settings.log
  if (!bodies) return 'have that turned off'
  return bodyRows ? `keep the last ${whole(bodyRows)} requests` : 'keep every request'
})

const question = computed(() => asked(bodies.value?.request))

// A client that left before it was given anything has still been answered, as far as it goes.
const words = computed(() => {
  const answer = answered(bodies.value?.response || bodies.value?.received)

  return answer.text || answer.calls.length || answer.isShort
    ? { asked: question.value, ...answer }
    : undefined
})

const body = computed(() => (tab.value === 'words' ? undefined : bodies.value?.[tab.value]))

// What the body on show holds, if it is JSON; a stream is not, and stays as it came.
const json = computed(() => {
  try {
    return JSON.parse(body.value ?? '') as unknown
  } catch {
    return undefined
  }
})

const shown = computed(() => {
  if (tab.value === 'words') return words.value?.text
  return json.value ? written(json.value) : body.value
})

const canAsk = computed(() => {
  const { model } = props.row
  return question.value && modelOf(model) && (config.kinds[model] || 'chat') === 'chat'
})

function ask() {
  draftChat(question.value, props.row.model)
  void router.push('/chat')
}

// The key stays out of it: the shell supplies it. What was not kept whole cannot be sent again.
const curl = computed(() => {
  const path = PATHS[props.row.api],
    body = bodies.value?.request
  if (!path || !body || CUT.test(body) || /<\d+ bytes of base64>/.test(body)) return ''

  const auth = `-H "Authorization: Bearer $GYROUTER_KEY"`,
    type = `-H 'Content-Type: application/json'`

  return `curl ${location.origin}${path} ${auth} ${type} -d '${body.replaceAll("'", "'\\''")}'`
})

const offer = useOffer()

const failure = ref('') // why its content did not come

async function load() {
  failure.value = ''
  const got = await bodiesOf(props.row.id).catch(e => void (failure.value = (e as Error).message))
  if (!got) return

  // Of a failure, what the upstream said comes first, or what gyrouter did in its place.
  const { error } = props.row
  if (error) tab.value = got.received ? 'received' : 'response'
  bodies.value = got
  if ((!error || error === 'cancelled') && words.value) tab.value = 'words'

  const part = picked.value
  if (part && (part === 'words' ? words.value : got[part])) tab.value = part
}

void load()
</script>

<style lang="sass" scoped>
.sec
  gap: 12px
  padding: 16px 20px 20px

  > header > .lane // some of its buttons name a model
    flex-wrap: wrap
    justify-content: flex-end

// two lines or three, where a dialog's own head has one; the buttons stay where they are
.head
  flex: none
  align-items: flex-start
  height: auto
  padding-block: 10px
  overflow-wrap: anywhere

button.to
  padding: 0
  text-align: left
  border: 0
  background: none
  font: inherit
  color: inherit
  cursor: pointer

.facts
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: 4px 24px
  margin: 0

.bodies
  flex: 1 0 auto
  display: flex
  flex-direction: column
  gap: 10px
  min-height: 280px
  padding: 4px 20px 20px

  // five of them fit the rail
  :deep(.q-tab + .q-tab)
    margin-left: 16px

.asked
  flex: none
  max-height: 180px
  padding: 8px 14px
  border-radius: var(--radius-lg)
  background: var(--well)
  font-size: 14px
  line-height: 22px
  white-space: pre-wrap
  overflow-wrap: anywhere
  overflow-y: auto

.call
  font: 12px/18px var(--mono)
  font-variant-ligatures: none
  color: var(--ink-2)
  overflow-wrap: anywhere

.code
  white-space: pre-wrap
  overflow-wrap: anywhere
  overflow-y: auto
</style>
