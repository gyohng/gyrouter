<template lang="pug">
q-page.page
  PageBar(title="Endpoint")
    span.dim.ellipsis(v-if="state.started") {{ state.version }} · up {{ span(now - state.started) }}

  .scroll.grow(ref="page")
    NowPanel(@read="day = $event")
    section.sec.top
      .stack
        h2 Base URLs
        .scroll
          table.grid.flush.urls
            thead
              tr
                th(scope="col" style="width: 16%") Listener
                th(scope="col" style="width: 44%") URL
                th.gt-xs(scope="col" style="width: 34%") Reach
                th(scope="col" style="width: 6%" aria-label="Copy")
            tbody
              tr(v-for="u in urls" :key="u.url")
                td {{ u.name }}
                td {{ u.url }}
                td.dim.gt-xs {{ u.reach }}
                td.r
                  q-btn.icon.small(
                    flat
                    :icon="symOutlinedContentCopy"
                    :aria-label="`Copy the ${u.name} URL`"
                    @click="copy(u.url, 'URL')"
                  )
        p.hint Each works with any kind of client, with or without #[span.mono /v1] at the end.
      TailscaleTile(v-if="isWide")

    FoldSection(
      v-if="config.models.length"
      ref="usage"
      :key="asks"
      title="Use it"
      hint="How to set up Claude Code, Codex and other clients."
      :open="asks > 0 || !config.keys.length"
    )
      .cols.use
        label.field(v-if="keys.length")
          span.label Key
          q-select(
            v-model="keyID"
            :options="keys"
            option-value="id"
            option-label="name"
            emit-value
            map-options
            options-dense
            outlined
            dense
          )
        label.field
          span.label Model
          q-select(
            v-model="model"
            :options="found"
            input-debounce="0"
            use-input
            fill-input
            hide-selected
            options-dense
            outlined
            dense
            @filter="search"
          )
      .lane.clients
        q-tabs.grow(v-model="client" align="left" outside-arrows :breakpoint="0" dense)
          q-tab(v-for="c in clients" :key="c.name" :name="c.name" :label="c.name")
        q-btn.small(
          :icon="symOutlinedContentCopy"
          :disable="!model"
          :loading="isMaking"
          :color="key ? undefined : 'dark'"
          :label="key ? 'Copy' : 'Make a key and copy'"
          @click="copySnippet"
        )
      pre.code {{ snippet(masked(secret)) }}
      p.hint(v-if="!model")
        | {{ key ? `${key.name} may use no chat model that is here.` : 'There is no chat model here yet.' }}
      p.hint(v-else-if="!copied")
        | Copy fills in the whole key.
      p.hint.lane(v-else role="status")
        i.st(:class="heard ? ending(heard) : 'busy'")
        span {{ heard ? outcome(heard) : 'Copied. Waiting for a request with this key…' }}
        q-btn.small(
          v-if="heard"
          flat
          :icon="symOutlinedReceiptLong"
          label="Log"
          title="This request in the log"
          :to="`/log?id=${heard.id}`"
        )
      p.hint(v-if="bound && !(copied && heard)")
        | The address works {{ bound }}.
        |
        router-link(to="/settings#public-url") Set a public one
      p.hint(v-if="model && chosen.note") {{ chosen.note }}
      p.hint(v-if="isGuessed")
        | The context window of {{ model }} is not known here, so {{ client }} guesses it and may
        | let a conversation grow too long.
        |
        router-link(:to="{ path: '/models', query: { model, window: null } }") Look it up

    section.sec
      header
        h2 API keys
        q-input.find(
          v-if="config.keys.length > MANY"
          v-model="sought"
          placeholder="Find a key"
          outlined
          dense
          @keydown.enter="listed[0] && edit(listed[0])"
        )
          template(#prepend)
            q-icon(:name="symOutlinedSearch")
        q-btn.push(
          v-if="state.logged && config.keys.length"
          flat
          label="Usage"
          title="What each key used, model by model"
          to="/analytics?by=keys&metric=tokens"
        )
        q-btn(
          :class="{ push: !state.logged || !config.keys.length }"
          :icon="symOutlinedAdd"
          label="New key"
          @click="edit()"
        )
      p.hint(v-if="!config.keys.length") {{ keyless }}
      .scroll(v-else)
        table.grid.flush.pick.keys
          thead
            tr
              th(scope="col" style="width: 14%") Name
              th.secret(scope="col") Key
              th.gt-xs(scope="col") May use
              th.gt-sm(v-if="hasNotes" scope="col" style="width: 12%") Note
              th.lately(scope="col" style="width: 200px") Last 24h
              th(scope="col" style="width: 68px") Enabled
              th.gt-xs(scope="col" style="width: 40px" aria-label="Edit")
          tbody
            tr(v-for="k in listed" :key="k.id" @click="edit(k)")
              td
                b(:title="k.name") {{ k.name }}
                .spent.lt-sm(v-if="isSpent(k)") {{ used(k) }}
              td.own(@click.stop)
                .lane
                  span.mono {{ shown.has(k.id) ? k.key : masked(k.key) }}
                  q-btn.icon.small(
                    :class="{ 'gt-xs': !shown.has(k.id) }"
                    flat
                    :icon="shown.has(k.id) ? symOutlinedVisibilityOff : symOutlinedVisibility"
                    :aria-label="`Reveal the key of ${k.name}`"
                    @click="reveal(k.id)"
                  )
                  q-btn.icon.small(
                    flat
                    :icon="symOutlinedContentCopy"
                    :aria-label="`Copy the key of ${k.name}`"
                    @click="copy(k.key, 'Key')"
                  )
              td.gt-xs
                .chips
                  | {{ access(k) }}
                  span.chip(
                    v-for="p in k.models.slice(0, 3)"
                    :key="p"
                    :class="{ gone: isGone(p) }"
                    :title="isGone(p) ? 'Not here any more' : undefined"
                  ) {{ p }}
                  span.dim(v-if="k.models.length > 3") and {{ k.models.length - 3 }} more
                  span.chip.off(v-if="k.rate") {{ whole(k.rate) }}/min
                  span.chip.off(
                    v-if="k.daily"
                    :class="{ spent: isSpent(k) }"
                    :title="spent && `Tokens, until ${due(spent.resets)}`"
                  ) {{ used(k) }}
              td.dim.gt-sm(v-if="hasNotes" :title="k.note") {{ k.note }}
              td.own.lately(@click.stop)
                router-link(
                  v-if="uses.has(k.id)"
                  :to="`/log?window=24h&key=${k.id}`"
                  :title="uses.get(k.id)?.whole"
                ) {{ uses.get(k.id)?.said }}
                span.dim(v-else-if="day && lastUsed") {{ lastUse(k) }}
              td.own(@click.stop)
                q-toggle(
                  :model-value="k.enabled"
                  :aria-label="`${k.name} enabled`"
                  dense
                  @update:model-value="enable(k, $event)"
                )
              td.r.gt-xs
                q-btn.icon.small(
                  flat
                  :icon="symOutlinedEdit"
                  :aria-label="`Edit ${k.name}`"
                  @click.stop="edit(k)"
                )
        .empty(v-if="!listed.length") Nothing by that name.

    section.sec(v-if="!isWide")
      TailscaleTile

  //- a key just made is the one the snippet is for: Copy is all that is left
  KeyDialog(
    v-if="editing"
    :key="editing.id"
    :item="editing"
    @made="offer"
    @copy="edit"
    @done="editing = null"
  )
</template>

<script lang="ts">
let left = 0 // how far down the page was when it was last left
</script>

<script setup lang="ts">
import {
  computed,
  nextTick,
  onUnmounted,
  reactive,
  ref,
  shallowRef,
  onBeforeUnmount,
  onMounted,
  useTemplateRef,
  watch,
  watchEffect,
} from 'vue'
import { Screen } from 'quasar'
import {
  symOutlinedAdd,
  symOutlinedContentCopy,
  symOutlinedEdit,
  symOutlinedReceiptLong,
  symOutlinedSearch,
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import FoldSection from '@/components/FoldSection.vue'
import KeyDialog from '@/components/KeyDialog.vue'
import NowPanel from '@/components/NowPanel.vue'
import TailscaleTile from '@/components/TailscaleTile.vue'
import PageBar from '@/components/PageBar.vue'
import { attempt, copy } from '@/attempt'
import { undoably } from '@/erase'
import { fits } from '@/find'
import { count, due, masked, money, secs, short, span, whole } from '@/format'
import { gone, useAsked } from '@/selection'
import { clients } from '@/snippets'
import { useOffer } from '@/offer'
import { amounts, fetchSpent, fetchUsed, prompt, split, tokens } from '@/stores/analytics'
import type { Spent, Sum, Used } from '@/stores/analytics'
import { follow, lapse } from '@/stores/arrivals'
import {
  allows,
  byName,
  config,
  LEVELS,
  modelOf,
  keysByName,
  newKey,
  newModel,
  save,
  told,
  unused,
  type Key,
} from '@/stores/config'
import { ending, noteOf, type Request } from '@/stores/log'
import { now, reason, state, when } from '@/stores/state'
import { quarter } from '@/timeline'

const keyID = ref(localStorage.getItem('keyID') ?? ''),
  model = ref(localStorage.getItem('model') ?? ''),
  find = ref(''), // among the models
  client = ref(clients.find(c => c.name === localStorage.getItem('client'))?.name ?? 'Claude Code')

const shown = reactive(new Set<string>())
const spent = ref<Spent>() // today, of the keys with a daily limit
const editing = ref<Key | null>(null),
  isMaking = ref(false)

useAsked(() => edit())
useAsked(id => {
  const key = config.keys.find(k => k.id === id)
  if (key) edit(key)
  else gone()
}, 'key')

// The setup is folded away once there is a key, until something leads to it.
// Back returns to the key whose requests were looked at.
const page = useTemplateRef('page')
onMounted(() => {
  if (!history.state.forward) return

  const to = left
  requestAnimationFrame(() => page.value?.scrollTo(0, to)) // once it has its height
})
onBeforeUnmount(() => {
  left = page.value!.scrollTop
})

const usage = useTemplateRef<InstanceType<typeof FoldSection>>('usage'),
  asks = ref(0)

function unfold() {
  asks.value++
  void nextTick(() => (usage.value?.$el as HTMLElement).scrollIntoView({ block: 'nearest' }))
}

useAsked(name => {
  if (name && !clients.some(c => c.name === name)) return gone()

  if (name) client.value = name
  unfold()
}, 'client')

// Tailscale sits beside the URLs where there is room, and after what is needed more often
// where there is not.
const isWide = computed(() => Screen.width > 1100)

// No other machine gets anywhere with an address like this.
function isLocal(url: string) {
  return /^https?:\/\/(localhost|127\.|\[::1\])/.test(url)
}

// The public URL the settings name, or else the domains built-in TLS serves.
const publics = computed(() => {
  const said = config.settings.publicURL.replace(/\/+$/, '')
  return said ? [said] : state.domains.map(d => `https://${d}`)
})

const urls = computed(() => {
  const here = isLocal(location.origin) ? 'This machine only' : 'How this browser got here'
  const rows = [{ name: 'This page', url: location.origin, reach: here }]

  const reach = config.settings.publicURL
    ? 'The public URL in the settings'
    : 'Built-in TLS, certificate by ACME'

  for (const url of publics.value) {
    if (url !== location.origin) rows.push({ name: 'Public', url, reach })
  }

  const ts = state.tailscale
  if (ts.state === 'running') {
    const url = `${ts.https ? 'https' : 'http'}://${ts.name}`
    const through = ts.funnel ? 'Your tailnet and, by Funnel, the internet' : 'Your tailnet only'
    const same = rows.find(r => r.url === url)
    if (same) same.reach = through
    else rows.push({ name: 'Tailnet', url, reach: through })
  }

  return rows
})

const hasNotes = computed(() => config.keys.some(k => k.note))

// A snippet is for a key that is answered, and a chat model it may use: it asks for chat.
const keys = computed(() => keysByName.value.filter(k => k.enabled))

// Keys enough to be looked for: by name, by note, or by a piece of the key that a log showed.
const MANY = 12
const sought = ref('')
const listed = computed(() => {
  const isSought = (k: Key) =>
    fits(`${k.name} ${k.note}`, sought.value) || k.key.includes(sought.value.trim())
  return config.keys.length > MANY ? keysByName.value.filter(isSought) : keysByName.value
})
const key = computed(() => keys.value.find(k => k.id === keyID.value))
const models = computed(() =>
  config.models
    .filter(m => (config.kinds[m.id] ?? 'chat') === 'chat')
    .map(m => m.id)
    .filter(id => !key.value || allows(key.value, id))
)
const found = computed(() => models.value.toSorted(byName).filter(id => fits(id, find.value)))

function search(typed: string, done: (change: () => void) => void) {
  // Opened, the list is whole: what stands in the field is the choice, not a search.
  done(() => (find.value = typed === model.value ? '' : typed))
}

// The snippet is for another machine: the public URL, or this page's where a proxy gave it a
// certificate, or else any but this page's.
const isSecure = location.protocol === 'https:'
const base = computed(
  () => publics.value[0] ?? (isSecure ? location.origin : (urls.value[1] ?? urls.value[0]!).url)
)
// where alone that URL is of use, if it is not everywhere
const bound = computed(() => {
  if (isLocal(base.value)) return 'on this machine only'

  const { name, https, funnel } = state.tailscale
  const isTailnet = base.value === `${https ? 'https' : 'http'}://${name}`
  return isTailnet && !funnel ? 'on your tailnet only' : ''
})
const secret = computed(() => key.value?.key ?? 'YOUR_KEY')

// the snippet is written for a key and a model that exist: the first, until one is picked
watchEffect(() => {
  if (!key.value) keyID.value = keys.value[0]?.id ?? ''
  if (!models.value.includes(model.value)) model.value = models.value[0] ?? ''
})

// Most people have one client: the page opens on what was last picked.
watch([client, keyID, model], ([client, keyID, model]) => {
  copied.value = ''
  for (const [name, v] of Object.entries({ client, keyID, model })) localStorage.setItem(name, v)
})

const near = () => (state.inDocker ? 'what runs in the container' : 'this machine')

const keyless = computed(() => {
  const answered = config.settings.requireKey ? 'no request is' : `only ${near()} is`
  return `No keys yet. Without one, ${answered} answered.`
})

const chosen = computed(() => clients.find(c => c.name === client.value)!),
  about = computed(() => aboutOf(model.value))

function aboutOf(id: string) {
  const said = told(modelOf(id) ?? newModel())
  return { ...said, id: id || 'MODEL', levels: LEVELS.filter(l => l in said.efforts) }
}

// A client that lists its models is given all that a key names; one for everything has too many.
const rest = computed(() => {
  const isNaming = key.value?.models.some(p => !p.startsWith('!'))
  return isNaming ? models.value.filter(id => id !== model.value).map(aboutOf) : []
})

const isGuessed = computed(() => !!model.value && chosen.value.minds && !about.value.context)

function snippet(key: string) {
  return chosen.value.snippet(base.value, key, [about.value, ...rest.value])
}

// A key keeps the name of a model that was deleted: with none it could use them all.
function isGone(pattern: string) {
  return !/[!*]/.test(pattern) && config.models.length > 0 && !modelOf(pattern)
}

function access(k: Key) {
  if (config.models.length && !config.models.some(m => allows(k, m.id))) return 'No model left of'

  const allowed = k.models.filter(p => !p.startsWith('!') && !isGone(p))
  if (!allowed.length) return k.models.length ? 'All models, but' : 'All models'

  const folders = allowed.filter(p => p.endsWith('/*')).length
  const patterns = allowed.filter(p => p.includes('*')).length - folders
  const models = allowed.length - folders - patterns

  const parts = [
    folders && count(folders, 'folder'),
    patterns && count(patterns, 'pattern'),
    models && count(models, 'model'),
  ]
  return parts.filter(Boolean).join(', ')
}

function isSpent(k: Key) {
  return k.daily > 0 && (spent.value?.tokens[k.id] ?? 0) >= k.daily
}

function used(k: Key) {
  const n = spent.value?.tokens[k.id]
  if (n === undefined) return `${short(k.daily)}/day`

  return `${n ? short(n) : 0} of ${short(k.daily)} today`
}

// What each key was used for in the last day, and when it last was.
const day = shallowRef<Sum[]>(),
  lastUsed = shallowRef<Used>()

const uses = computed(() => {
  const list = split(day.value ?? [], s => s.group[0]!)
  return new Map(list.map(s => [s.group[0]!, { said: use(s), whole: amounts(s) }]))
})

// A subscription has no cost to tell: its tokens say how much it was.
function use(s: Sum) {
  const amount = s.cost ? money(s.cost) : tokens(s) && `${short(tokens(s))} tokens`
  return [count(s.requests, 'request'), amount].filter(Boolean).join(' · ')
}

async function readSpent() {
  if (config.keys.some(k => k.daily)) spent.value = await fetchSpent()
}

function lastUse(k: Key) {
  const at = lastUsed.value?.[k.id]
  return at ? when(at) : 'Not used'
}

async function readUsed() {
  lastUsed.value = await fetchUsed('keys')
}

// Read again when the keys change, when one of these was used, and as a day may begin.
const reread = () => void readSpent().catch(() => {})
watch([() => config.keys, quarter, lapse], reread, { immediate: true })

watch([quarter, lapse], () => void readUsed().catch(() => {}), { immediate: true })

const isMetered = (id: string) => config.keys.some(k => k.id === id && k.daily > 0)
onUnmounted(
  follow(rows => {
    const today = spent.value?.tokens
    if (!today) return

    for (const r of rows.filter(r => isMetered(r.key)))
      today[r.key] = (today[r.key] ?? 0) + prompt(r) + r.output
  })
)

const tellOf = useOffer()

async function offer(id: string) {
  sought.value = '' // or the new one may be out of sight
  // Another may have been picked since. The model follows the key a tick later.
  const choose = async () => {
    keyID.value = id
    await nextTick()
    return keyID.value === id && !!model.value
  }

  const withSetup = async () => {
    if (!(await choose())) return

    unfold() // where it tells whether the client got through
    await copySnippet()
  }

  if (await choose()) tellOf(id, { label: 'With its setup', color: 'white', handler: withSetup })
  else tellOf(id)
}

function reveal(id: string) {
  if (!shown.delete(id)) shown.add(id)
}

// With no key yet, one is made for the client that the snippet is for.
async function copySnippet() {
  if (!key.value) {
    const made = { ...newKey(), name: unused(client.value, config.keys) }

    isMaking.value = true
    const isMade = await attempt(() => save('keys', made))
    isMaking.value = false
    if (!isMade) return
  }

  if (!(await copy(snippet(secret.value), `Setup for ${client.value}`))) return

  copied.value = keyID.value
  heard.value = undefined
}

// Whether the client got through shows where the snippet was copied. One that failed is
// followed by the next, and counting tokens may have asked nobody.
const copied = ref(''), // the key it was copied with
  heard = ref<Request>()

const isAnswer = (r: Request) => r.key === copied.value && r.api !== 'count_tokens'

const listening = follow(rows => {
  if (!heard.value || heard.value.error) heard.value = rows.findLast(isAnswer) ?? heard.value
})

onUnmounted(listening)

function outcome(r: Request) {
  if (r.error === 'cancelled') return 'It got through, but the client left before the answer ended.'
  if (r.error) return `It got through, but the answer failed: ${reason(r.error, noteOf(r))}.`

  return `It works: ${r.served} answered in ${secs(r.duration)}.`
}

function edit(item: Key = { ...newKey(), name: unused('Key', config.keys) }) {
  editing.value = item
}

// Its clients are refused from then on, so that switching off can be taken back.
async function enable(k: Key, enabled: boolean) {
  const swap = async () => {
    await save('keys', { ...k, enabled })
    return async () => void (await save('keys', k))
  }

  if (enabled) await attempt(swap)
  else await undoably(swap, `${k.name} is off`, `${k.name} is on`)
}
</script>

<style lang="sass" scoped>
@media (min-width: 761px)
  .find
    flex: 0 1 240px
    margin-left: auto

    ~ .push
      margin-left: 0

// a line of its own, under the buttons
@media (max-width: 760px)
  .find
    order: 1
    flex: 1 0 100%

.gone
  text-decoration: line-through

// a key to a whole folder names every model in it
.code
  max-height: 360px

.top
  grid-template-columns: minmax(0, 1fr) minmax(0, 440px)
  gap: 16px 32px
  align-items: start

@media (max-width: 1100px)
  .top
    grid-template-columns: minmax(0, 1fr)

.use
  grid-template-columns: 200px minmax(0, 440px)

  > :only-child
    grid-column: 1 / -1
    max-width: 440px

.spent
  color: var(--failed)

// an address too long for a phone is read over two lines
.urls td
  white-space: normal
  overflow-wrap: anywhere

.keys
  // a masked key and its two buttons
  .secret
    width: 220px

  // the key and the switch are not for opening the row
  .own
    cursor: auto

  .chips
    padding-block: 6px

  .chip
    display: block
    max-width: 100%
    line-height: 20px
    overflow: hidden
    text-overflow: ellipsis

  // A key shown whole takes another line before it takes the buttons' place.
  .mono
    white-space: normal
    overflow-wrap: anywhere

  .q-btn
    flex: none

@media (max-width: 760px)
  // each client's name in sight, and Copy beneath them
  .clients
    flex-wrap: wrap

    > .q-tabs
      flex-basis: 100%

    > .q-btn
      flex: 1
      min-height: var(--control)

  .use
    grid-template-columns: minmax(0, 1fr)

// its buttons are larger for a finger
@media (max-width: 760px), (pointer: coarse)
  .keys .secret
    width: 250px

// what a key did gives way to what it may use
@media (max-width: 880px)
  .keys .lately
    display: none

// a name is what tells one key from another: it takes a second line
@media (min-width: 600px)
  .keys td:first-child
    padding-block: 5px
    line-height: 16px
    white-space: normal
    overflow-wrap: anywhere

@media (max-width: 599px)
  .keys
    table-layout: auto

    th, td
      padding-inline: 4px

    .secret
      width: auto

    .mono
      white-space: nowrap

    td:first-child
      max-width: 22vw
      padding-block: 4px
      line-height: 16px
      white-space: normal
      overflow-wrap: break-word // anywhere would let a wide key squeeze it to a letter

      .spent
        font-size: 12px
</style>
