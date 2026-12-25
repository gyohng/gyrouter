<template lang="pug">
q-page.page
  PageBar(title="Settings")
    span.dim.ellipsis Saved as you change them

  q-form.split.stacked(@submit="store")
    section.pane(aria-label="Settings" @change="store")
      section.sec
        header
          h2 Access
        #password.set
          span.name Password
          q-btn(label="Change password" @click="isChanging = true")
          span.hint One operator, one password. GYROUTER_PASSWORD only sets the first one, and is not read again.
        #require-key.set
          span.name Require a key
          q-toggle(
            v-model="form.requireKey"
            aria-label="Require a key"
            dense
            @update:model-value="store"
          )
          span.hint(v-if="state.inDocker") Off: programs inside the container need none. Everyone else still does, the machine it runs on included.
          span.hint(v-else) Off: programs on this machine need none. Everyone else still does.
        #private.set
          span.name Keep the admin UI private
          q-toggle(
            v-model="form.privateAdmin"
            aria-label="Keep the admin UI private"
            dense
            @update:model-value="store"
          )
          span.hint On: this page and its API answer only {{ state.inDocker ? 'your tailnet, not even the machine the container runs on' : 'this machine and your tailnet' }}. Everyone else gets the proxy and nothing more.

      section.sec
        header
          h2 Privacy
        #opt-out.set
          span.name Opt out of telemetry and training
          q-toggle(
            v-model="form.optOut"
            aria-label="Opt out of telemetry and training"
            dense
            @update:model-value="store"
          )
          span.hint On: CLIs are started with their telemetry off, and OpenRouter is kept from providers that collect what they are sent. In an Antigravity account, Enable Telemetry is switched off too, and one where it stays on is not used. Whether any other subscription is trained on is for you to set in its account, and custom endpoints, agents and scripts do as they please.

      section.sec
        header
          h2 Address
        #public-url.set
          span.name Public URL
          q-input(
            v-model="form.publicURL"
            aria-label="Public URL"
            inputmode="url"
            placeholder="https://llm.example.net"
            :rules="[v => isAddress(completed(v)) || 'An address like https://llm.example.net']"
            lazy-rules
            hide-bottom-space
            outlined
            dense
          )
          span.hint Shown on the Endpoint page and written into the snippets.

      section.sec
        header
          h2 Log
        #keep-requests.set
          span.name Keep requests for
          NumberInput.short(
            v-model.lazy="form.log.days"
            aria-label="Days"
            placeholder="all"
            suffix="days"
          )
          span.hint One small row per call. It feeds the Log, Analytics and cost. Leave it empty to keep them for good.
        #keep-bodies.set
          span.name Keep bodies
          q-toggle(
            v-model="form.log.bodies"
            aria-label="Keep bodies"
            dense
            @update:model-value="store"
          )
          span.hint What was asked and answered, up to 64 KB of each, to read in the Log. Media and authorization headers are never kept.
        #bodies-kept.set
          span.name Bodies kept
          NumberInput.short(
            v-model.lazy="form.log.bodyRows"
            aria-label="Requests"
            placeholder="all"
            suffix="requests"
          )
          span.hint The oldest go first. Leave it empty to keep them all. With the switch off, those kept so far stay, up to this number.

      section.sec
        header
          h2 Config
        #export.set
          span.name Export
          q-btn(:icon="symOutlinedDownload" label="Download the config" href="/api/export")
          span.hint Keys and tokens included, so keep it safe. CLI logins, chats and the log are not in it: to move those too, stop gyrouter and copy its data directory.
        #import.set
          span.name Import
          q-btn(:icon="symOutlinedUpload" label="Choose a file" @click="file!.click()")
          span.hint Choose a file, or drop it on this page. A gyrouter config replaces this one, all but the password and Tailscale, and keeps the admin UI private only if you would still reach it. A 9router backup is added to it, and its keys go on working. Its Codex, Claude and Antigravity accounts stay behind: add those anew, each through its own CLI. A Grok account has to sign in again.
        input(ref="file" type="file" accept=".json,.yaml,.yml" hidden @change="picked")

    aside.pane(aria-label="This instance")
      section.sec
        header
          h2 This instance
        InstanceFacts(:here="here")

      section.sec(v-if="here")
        header
          h2 Listeners
        dl.kv
          template(v-for="l in here.listeners" :key="l.addr")
            dt {{ SERVES[l.serves] }}
            dd {{ l.addr }}
          template(v-if="state.tailscale.state === 'running'")
            dt Tailnet
            dd {{ state.tailscale.ip }}:80{{ state.tailscale.https ? ', :443' : '' }}
            template(v-if="state.tailscale.funnel")
              dt Funnel
              dd :443 on the internet

      section.sec(v-if="here?.certs.length")
        header
          h2 TLS certificates
        .cert(v-for="c in here.certs" :key="c.name")
          .lane
            i.st(:class="!c.until ? 'out' : c.until < now ? 'failed' : 'healthy'")
            span.grow {{ c.name }}
            span.dim {{ c.by }}
          p.hint {{ validity(c) }}

  q-dialog(v-model="isChanging" @hide="forget")
    .dialog
      q-form(@submit="change")
        header
          h1 Change password
          q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")
        .body
          label.field
            span.label New password
            q-input(
              v-model="password"
              :class="{ mono: isShown }"
              :type="isShown ? 'text' : 'password'"
              autocomplete="new-password"
              outlined
              dense
              autofocus
            )
              template(#append)
                q-btn.icon.small(
                  flat
                  :icon="isShown ? symOutlinedVisibilityOff : symOutlinedVisibility"
                  :aria-label="isShown ? 'Hide the password' : 'Show the password'"
                  @click="isShown = !isShown"
                )
            span.hint Every other session is signed out. This one stays.
        footer
          q-btn(v-close-popup label="Cancel")
          q-btn(type="submit" color="dark" label="Change" :disable="!password" :loading="isSaving")
</template>

<script setup lang="ts">
import { onBeforeUnmount, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Notify } from 'quasar'
import {
  symOutlinedClose,
  symOutlinedDownload,
  symOutlinedUpload,
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import InstanceFacts from '@/components/InstanceFacts.vue'
import NumberInput from '@/components/NumberInput.vue'
import PageBar from '@/components/PageBar.vue'
import { attempt, confirmed } from '@/attempt'
import { tell, type Back } from '@/erase'
import { count } from '@/format'
import { brought, useDrop } from '@/paste'
import { fromNineRouter, type Backup } from '@/ninerouter'
import { baseOf } from '@/presets'
import { clone, config, exportConfig, importConfig, saveSettings, some } from '@/stores/config'
import type { Model, Settings } from '@/stores/config'
import { instance, now, state, type Cert, type Instance } from '@/stores/state'
import { adopt } from '@/unsaved'
import { read } from '@/yaml'

const SERVES = { http: 'HTTP', https: 'HTTPS', acme: 'ACME, redirect' }

const router = useRouter()
const file = useTemplateRef('file')

const form = reactive(clone(config.settings))

const isChanging = ref(false),
  isSaving = ref(false),
  isShown = ref(false), // the new password, as it is typed
  password = ref(''),
  here = ref<Instance>()

const renews = { ACME: 'Renews by itself.', Tailscale: 'Tailscale renews it.' }

function validity({ until, by }: Cert) {
  if (!until) return 'None issued yet: the first visit over HTTPS asks for one.'

  const day = new Date(until).toLocaleDateString('en-GB', { dateStyle: 'medium' })
  return until < now.value ? `Expired on ${day}.` : `Valid until ${day}. ${renews[by]}`
}

const isSame = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

let isStoring = false,
  isDue = false

// What another page saved shows here too, and is not saved over.
watch(
  () => config.settings,
  (now, was) => isStoring || adopt(form, was, now),
  { flush: 'sync' }
)

function forget() {
  password.value = ''
  isShown.value = false
}

// The snippets put their own path after it, and want it whole.
function completed(address: string) {
  return baseOf(address).replace(/(\/v1)?\/*$/, '')
}

function isAddress(url: string) {
  return !url || /^https?:\/\/[^\s/]*[^\s/:](\/\S*)?$/.test(url)
}

// Left with the page, the reason under the field is gone too.
onBeforeUnmount(() => {
  if (isAddress(completed(form.publicURL))) return

  const message =
    'The public URL was not saved: it has to be an address like https://llm.example.net'
  Notify.create({ type: 'negative', position: 'top', message })
})

// A switch is saved at once, a field when it is left; during a save, right after it.
async function store() {
  form.publicURL = completed(form.publicURL)
  isDue = true
  if (isStoring) return
  isStoring = true

  while (isDue && !isSame(form, config.settings)) {
    isDue = false

    // an address with a slip in it stays to be mended, and keeps nothing else from being saved
    const sent = clone(form)
    if (!isAddress(sent.publicURL)) sent.publicURL = config.settings.publicURL
    if (isSame(sent, config.settings)) continue

    if (!(await isMeant(sent))) {
      takeBack(sent)
      continue
    }

    if (!(await attempt(() => saveSettings(sent), 'Saved'))) takeBack(sent)
  }

  isStoring = false
}

// Kept for less long, requests are gone within the hour, and their costs with them.
function isShorter(days: number) {
  const had = config.settings.log.days
  return days > 0 && (had <= 0 || days < had)
}

async function isMeant({ log: { days } }: Settings) {
  if (!isShorter(days)) return true

  return confirmed(`Delete the requests older than ${count(days, 'day')}?`, 'Delete')
}

// What was refused goes back as it was; what was changed since stays.
function takeBack(sent: Settings) {
  const was = clone(config.settings)

  for (const k of Object.keys(sent) as (keyof Settings)[]) {
    if (isSame(form[k], sent[k])) Object.assign(form, { [k]: was[k] })
  }
}

async function change() {
  isSaving.value = true
  const isChanged = await attempt(
    () => saveSettings(config.settings, password.value),
    'Password changed'
  )
  isSaving.value = false

  if (isChanged) isChanging.value = false
}

type Holding = Record<'credentials' | 'models' | 'keys' | 'policies', unknown[] | null>

type Theirs = Partial<Holding & Backup & { settings: Partial<Settings> }>

// What a config holds, in a few words.
function holding({ credentials, models, keys }: Partial<Holding>) {
  const n = (what: string, list?: unknown[] | null) => list?.length && count(list.length, what)
  const each = [n('credential', credentials), n('model', models), n('key', keys)]

  return each.filter(Boolean).join(', ') || 'nothing'
}

// The parser's own words would show a piece of the file, which can be a key.
function readable(text: string) {
  try {
    return read(text)
  } catch {
    return {}
  }
}

function picked(e: Event) {
  const input = e.target as HTMLInputElement,
    chosen = input.files![0]!

  input.value = '' // the same file can be chosen again
  void bring(chosen)
}

useDrop(([dropped]) => void bring(dropped!))

// The file says itself whether it is a config, to replace this one, or a backup to add to it.
async function bring(chosen: File) {
  let theirs: Theirs = {}
  const opened = async () => {
    const text = await chosen.text()
    theirs = (readable(text) ?? {}) as typeof theirs
    const { credentials, keys, policies, providerConnections } = theirs

    const isEither = credentials || keys || policies || providerConnections
    if (Array.isArray(theirs) || !isEither)
      throw new Error(
        `${chosen.name} is damaged, or neither a config of gyrouter's nor a 9router backup`
      )
  }
  if (!(await attempt(opened))) return

  // Older versions of 9router leave parts out.
  const parts = { providerNodes: [], customModels: [], combos: [], apiKeys: [] }
  if (theirs.providerConnections) await add({ ...parts, ...theirs } as Backup)
  else await replace(theirs, chosen.name)
}

// What is here and not in the file, by name: clients may be using it.
function goneBy(theirs: Theirs) {
  const missing = (what: string, ours: { id: string; name?: string }[], those: unknown) => {
    const list = Array.isArray(those) ? (those as { id?: string }[]) : [],
      ids = new Set(list.map(t => t.id))
    return ours.filter(o => !ids.has(o.id)).map(o => `${what} ${o.name ?? o.id}`)
  }

  const { keys, credentials, models } = config
  const gone = [
    ...missing('key', keys, theirs.keys),
    ...missing('credential', credentials, theirs.credentials),
    ...missing('model', models, theirs.models),
  ]
  return gone.length ? ` Gone from here: ${some(gone)}.` : ''
}

async function replace(theirs: Theirs, name: string) {
  const days = theirs.settings?.log?.days ?? 0,
    toll = isShorter(days) ? ` Requests older than ${count(days, 'day')} are deleted.` : ''

  const question = `Replace the config here (${holding(config)}) with ${name} (${holding(theirs)})?${goneBy(theirs)}${toll}`
  const isEmpty = !config.credentials.length && !config.models.length && !config.keys.length
  if (!isEmpty && !(await confirmed(question, 'Replace'))) return

  let back!: Back
  const replaced = async () => {
    back = await importConfig(theirs)
  }
  if (!(await attempt(replaced))) return

  Object.assign(form, clone(config.settings))
  tell(
    isEmpty ? `Added ${holding(theirs)}` : 'Config replaced',
    'The config is as it was',
    back,
    30_000
  )
  if (isEmpty) await router.push('/')
}

async function add(backup: Backup) {
  let news = '', // what of it was not here yet
    out = '',
    back!: Back

  const added = async () => {
    const current = await exportConfig(),
      had = clone(current)

    const left = [...new Set(fromNineRouter(backup, current))].join(', ')
    out = left && ` Left out: ${left}.`

    const brought = {
      credentials: current.credentials.slice(had.credentials.length),
      models: current.models.slice(had.models.length),
      keys: current.keys.slice(had.keys.length),
    }
    if (!Object.values(brought).flat().length) return

    const isJoined = (m: Model, i: number) => m.targets.length < current.models[i]!.targets.length,
      joined = had.models.filter(isJoined).length
    news = holding(brought) + (joined ? `, a further target of ${count(joined, 'model')}` : '')
    back = await importConfig(current)
  }

  if (!(await attempt(added))) return
  if (!news) return void Notify.create({ message: `Nothing in it is new.${out}`, timeout: 10_000 })

  tell(`Added ${news}.${out}`, 'The config is as it was', back, 30_000)
  await router.push('/credentials')
}

async function load() {
  here.value = await instance()
}

void attempt(load)

if (brought.value) void bring(brought.value)
brought.value = undefined

// Opened while the server was away, the page has none of it yet.
watch(
  () => state.live,
  isLive => {
    if (isLive && !here.value) void attempt(load)
  }
)
</script>

<style lang="sass" scoped>
.split
  grid-template-columns: minmax(0, 1fr) 400px

// the name and its line on the left, the control on the right
.set
  display: grid
  grid-template-columns: minmax(0, 1fr) 320px
  gap: 2px 32px
  align-items: center

  > .name
    font-weight: 500

    + *
      grid-row: span 2
      justify-self: start

  > .q-field:not(.short)
    justify-self: stretch

  > .hint
    grid-column: 1

.short
  width: 160px

.cert
  display: grid
  gap: 4px

// what the instance is goes below the settings, which need the width
@media (max-width: 1100px)
  .split
    display: block
    overflow: auto

  .pane + .pane
    border-left: 0

@media (max-width: 760px)
  .set
    grid-template-columns: minmax(0, 1fr)
    gap: 6px

    > .name + *
      grid-row: auto
      order: 1

  // a switch stays beside its name
  .set:has(> .q-toggle)
    grid-template-columns: minmax(0, 1fr) auto

    > .q-toggle
      order: 0

    > .hint
      grid-column: 1 / -1
</style>
