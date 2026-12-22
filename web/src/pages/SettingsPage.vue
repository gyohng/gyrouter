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
          span.hint One operator, one password. Changing it signs every other session out.
        #require-key.set
          span.name Require a key
          q-toggle(
            v-model="form.requireKey"
            aria-label="Require a key"
            dense
            @update:model-value="store"
          )
          span.hint Off lets anyone who can reach the endpoint use every model.
        #private.set
          span.name Keep the admin UI private
          q-toggle(
            v-model="form.privateAdmin"
            aria-label="Keep the admin UI private"
            dense
            @update:model-value="store"
          )
          span.hint On: this page and its API answer only this machine and your tailnet. Everyone else gets the proxy and nothing more.

      section.sec
        header
          h2 Address
        #public-url.set
          span.name Public URL
          q-input(
            v-model="form.publicURL"
            aria-label="Public URL"
            placeholder="https://llm.example.net"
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
            v-model="form.log.days"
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
          span.hint The four payloads of a request, as the Log shows them. Authorization headers never reach them.
        #bodies-kept.set
          span.name Bodies kept
          NumberInput.short(
            v-model="form.log.bodyRows"
            aria-label="Requests"
            placeholder="all"
            suffix="requests"
            :disable="!form.log.bodies"
          )
          span.hint The newest requests keep theirs; older ones lose them first. Leave it empty to keep them all.

      section.sec
        header
          h2 Config
        #export.set
          span.name Export
          q-btn(:icon="symOutlinedDownload" label="Download the config" href="/api/export")
          span.hint The file as it is, keys and tokens included. Keep it like a backup.
        #import.set
          span.name Import
          q-btn(:icon="symOutlinedUpload" label="Choose a file" @click="file!.click()")
          span.hint Replaces the whole config and keeps this instance's password.
        #from-9router.set
          span.name From 9router
          q-btn(:icon="symOutlinedUpload" label="Choose a backup" @click="backup!.click()")
          span.hint Adds its API connections, models, combos and keys. A Grok account comes signed out; Codex and Claude accounts are reached through their CLI instead.
        input(ref="file" type="file" accept=".json,.yaml,.yml" hidden @change="replace")
        input(ref="backup" type="file" accept=".json,.yaml,.yml" hidden @change="add")

    aside.pane(aria-label="This instance")
      section.sec
        header
          h2 This instance
        dl.kv
          dt Version
          dd {{ state.version }}
          dt Started
          dd {{ started }} · up {{ span(now - state.started) }}
          template(v-if="here")
            dt Built with
            dd {{ here.go }}
            dt Data directory
            dd(:title="here.dir") {{ here.dir }}
            dt config.json
            dd {{ bytes(here.config) }}
            dt gyrouter.db
            dd {{ bytes(here.log) }} · {{ count(here.rows, 'row') }}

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

  q-dialog(v-model="isChanging")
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
              type="password"
              autocomplete="new-password"
              outlined
              dense
              autofocus
            )
            span.hint Every other session is signed out. This one stays.
        footer
          q-btn(v-close-popup label="Cancel")
          q-btn(type="submit" color="dark" label="Change" :disable="!password")
</template>

<script setup lang="ts">
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import {
  symOutlinedClose,
  symOutlinedDownload,
  symOutlinedUpload,
} from '@quasar/extras/material-symbols-outlined'
import { Notify } from 'quasar'
import NumberInput from '@/components/NumberInput.vue'
import PageBar from '@/components/PageBar.vue'
import { attempt, confirmed } from '@/attempt'
import { bytes, count, span } from '@/format'
import { fromNineRouter, type Backup } from '@/ninerouter'
import { clone, config, exportConfig, importConfig, saveSettings } from '@/stores/config'
import type { Settings } from '@/stores/config'
import { instance, now, state, type Cert, type Instance } from '@/stores/state'
import { adopt } from '@/unsaved'
import { read } from '@/yaml'

const SERVES = { http: 'HTTP', https: 'HTTPS', acme: 'ACME, redirect' }

const file = useTemplateRef('file'),
  backup = useTemplateRef('backup')

const form = reactive(clone(config.settings))

const isChanging = ref(false),
  password = ref(''),
  here = ref<Instance>()

const started = computed(() => {
  const at = { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' } as const
  return new Date(state.started).toLocaleString('en-GB', at)
})

const renews = { ACME: 'Renews by itself 30 days before.', Tailscale: 'Tailscale renews it.' }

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

// The snippets put their own path after it, and want it whole.
function completed(address: string) {
  const said = address.trim()
  const whole = !said || /^https?:/.test(said) ? said : `https://${said}`

  return whole.replace(/(\/v1)?\/*$/, '')
}

async function keep(settings: Settings) {
  const { publicURL } = settings
  if (publicURL && !/^https?:\/\/[^\s/]+(\/\S*)?$/.test(publicURL))
    throw new Error('The public URL has to be an address like https://llm.example.net')

  await saveSettings(settings)
}

// A switch is saved at once, a field when it is left; during a save, right after it.
async function store() {
  form.publicURL = completed(form.publicURL)
  isDue = true
  if (isStoring) return
  isStoring = true

  while (isDue && !isSame(form, config.settings)) {
    isDue = false

    const sent = clone(form)
    if (!(await attempt(() => keep(sent), 'Saved'))) takeBack(sent)
  }

  isStoring = false
}

// What was refused goes back as it was; what was changed since stays.
function takeBack(sent: Settings) {
  const was = clone(config.settings)

  for (const k of Object.keys(sent) as (keyof Settings)[]) {
    if (isSame(form[k], sent[k])) Object.assign(form, { [k]: was[k] })
  }
}

async function change() {
  const changed = () => saveSettings(config.settings, password.value)
  if (!(await attempt(changed, 'Password changed'))) return

  isChanging.value = false
  password.value = ''
}

type Holding = Record<'credentials' | 'models' | 'keys' | 'policies', unknown[] | null>

// What a config holds, in a few words.
function holding({ credentials, models, keys }: Partial<Holding>) {
  const n = (list?: unknown[] | null) => list?.length ?? 0
  return `${count(n(credentials), 'credential')}, ${count(n(models), 'model')}, ${count(n(keys), 'key')}`
}

async function replace(e: Event) {
  const input = e.target as HTMLInputElement
  const chosen = input.files![0]!

  input.value = '' // the same file can be chosen again

  let theirs: Partial<Holding> = {}
  const opened = async () => {
    theirs = (read(await chosen.text()) ?? {}) as Partial<Holding>
    if (!theirs.credentials && !theirs.models && !theirs.keys && !theirs.policies)
      throw new Error(`${chosen.name} is not a config of gyrouter's`)
  }
  if (!(await attempt(opened))) return

  const question = `Replace the config here (${holding(config)}) with ${chosen.name} (${holding(theirs)})?`
  if (!(await confirmed(question, 'Replace'))) return

  const imported = () => importConfig(theirs)
  if (await attempt(imported, 'Config replaced')) Object.assign(form, clone(config.settings))
}

async function add(e: Event) {
  const input = e.target as HTMLInputElement
  const chosen = input.files![0]!

  input.value = ''

  if (!(await confirmed(`Add what ${chosen.name} holds to this config?`, 'Add'))) return

  let left: string[] = []

  const added = async () => {
    const current = await exportConfig()
    left = fromNineRouter(read(await chosen.text()) as Backup, current)
    await importConfig(current)
  }

  if (!(await attempt(added))) return

  const out = [...new Set(left)].join(', ')
  Notify.create({ message: out ? `Added. Left out: ${out}.` : 'Added', multiLine: !!out })
}

async function load() {
  here.value = await instance()
}

void load()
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
