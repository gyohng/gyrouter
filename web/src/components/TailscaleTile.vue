<template lang="pug">
#tailscale.box.tile
  .lane
    q-icon(:name="symOutlinedVpnLock" size="20px")
    h3 Tailscale
    span.state.push
      i.st(:class="glyph")
      | {{ said }}

  template(v-if="state.tailscale.state === 'off'")
    p.hint Puts gyrouter on your tailnet as a node of its own, approved once from a link.
    p.hint(v-if="config.settings.tailscale.funnel")
      | Funnel comes back with it: the internet will reach it too.
    .lane
      q-input.grow(v-model="hostname" aria-label="Hostname" outlined dense @keydown.enter="turnOn")
      q-btn(label="Turn on" @click="turnOn")
    .lane(v-if="state.tailscale.kept")
      span.hint.grow It comes back as the node it was.
      q-btn.small(text-color="negative" label="Forget" :loading="isForgetting" @click="forget")

  .lane.dim(v-else-if="isWaiting")
    q-spinner(size="14px")
    | {{ state.tailscale.state === 'login' ? 'Asking the tailnet for a link.' : 'Connecting to the tailnet.' }}

  .pair(v-else-if="state.tailscale.state === 'login'")
    QrCode(:text="state.tailscale.url!" label="QR code of the approval link")
    .stack
      p Scan the code with a phone signed in to your tailnet, or open the link and approve the node.
      .lane
        q-btn.grow(
          :icon-right="symOutlinedOpenInNew"
          label="Open the link"
          :href="state.tailscale.url"
          target="_blank"
        )
        q-btn.icon(:icon="symOutlinedContentCopy" aria-label="Copy the link" @click="copyLink")
      q-btn.small(flat label="A new link" @click="attempt(approveAgain)")

  p.hint(v-else-if="state.tailscale.state === 'offline'") The control server is out of reach.
  p.hint(v-else-if="state.tailscale.state === 'approval'") Waiting for a tailnet admin to approve it.

  template(v-else-if="state.tailscale.state === 'running'")
    dl.kv
      dt Name
      dd {{ state.tailscale.name }}
      dt Address
      dd {{ state.tailscale.ip }}
    .lane
      q-toggle(
        :model-value="config.settings.tailscale.funnel"
        label="Funnel"
        dense
        @update:model-value="funnel"
      )
      span.hint.push {{ reach }}

  .lane(v-if="state.tailscale.error")
    span.hint.grow
      SaidText(:text="state.tailscale.error")
    q-btn.small(label="Try again" @click="startAnew")

  .lane(v-if="state.tailscale.state !== 'off'")
    span.hint.grow Forgetting logs this node out of your tailnet.
    q-btn.small(label="Turn off" @click="turnOff")
    q-btn.small(text-color="negative" label="Forget" :loading="isForgetting" @click="forget")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Notify } from 'quasar'
import {
  symOutlinedContentCopy,
  symOutlinedOpenInNew,
  symOutlinedVpnLock,
} from '@quasar/extras/material-symbols-outlined'
import QrCode from '@/components/QrCode.vue'
import SaidText from '@/components/SaidText.vue'
import { attempt, confirmed, copy } from '@/attempt'
import { config, finish } from '@/stores/config'
import { approveAgain, forgetTailscale, setTailscale, state } from '@/stores/state'

const SAID: Record<string, string> = {
  off: 'Off',
  starting: 'Starting',
  login: 'Waiting for approval',
  offline: 'Offline',
  approval: 'Waiting for an admin',
  running: 'Connected',
  error: 'Failed',
}

const UNHEARD =
  'Forgotten here, but the tailnet could not be told: remove the node in the Tailscale admin panel.'

const GLYPHS: Record<string, string> = { running: 'healthy', error: 'failed', off: 'out' }

const said = computed(() => SAID[state.tailscale.state] ?? state.tailscale.state)
const glyph = computed(() => GLYPHS[state.tailscale.state] ?? 'busy')
const isWaiting = computed(() => {
  const { state: at, url } = state.tailscale
  return at === 'starting' || (at === 'login' && !url)
})

const reach = computed(() => {
  if (!state.tailscale.funnel) return 'Off: the tailnet only'
  if (config.settings.privateAdmin) return 'On: the internet reaches it, with a key'

  return 'On: the internet reaches it with a key, and this page with the password'
})

const isForgetting = ref(false) // it can take a while where the control server is out of reach

const hostname = ref(config.settings.tailscale.hostname || 'gyrouter')

// act does what was asked and shows the settings as they now are.
async function act(change: () => Promise<unknown>) {
  await attempt(async () => {
    await change()
    await finish()
  })
}

function turnOn() {
  const set = { ...config.settings.tailscale, enabled: true, hostname: hostname.value }
  void act(() => setTailscale(set))
}

// What was refused may be allowed by now, which only a new start finds out.
function startAnew() {
  void act(() => setTailscale({ ...config.settings.tailscale }))
}

// Whether this page itself is open through the node.
function isHere() {
  const { name, ip } = state.tailscale
  return [name, name?.split('.')[0], ip].includes(location.hostname)
}

// What it costs whoever is on this page through it.
function toll() {
  if (!isHere()) return ''

  const lost = ' This page is open through it and will lose its connection.'
  if (!config.settings.privateAdmin) return lost

  return `${lost} The admin UI is private, so then only the server itself could open it: switch that off first in Settings.`
}

async function turnOff() {
  if (isHere() && !(await confirmed(`Turn Tailscale off?${toll()}`, 'Turn off'))) return

  void act(() => setTailscale({ ...config.settings.tailscale, enabled: false }))
}

function funnel(on: boolean) {
  void act(() => setTailscale({ ...config.settings.tailscale, funnel: on }))
}

async function forget() {
  if (!(await confirmed(`Log this node out of your tailnet?${toll()}`, 'Forget'))) return

  isForgetting.value = true
  await act(async () => {
    const { heard } = await forgetTailscale()
    if (!heard) Notify.create({ message: UNHEARD, timeout: 15_000, multiLine: true })
  })
  isForgetting.value = false
}

function copyLink() {
  void copy(state.tailscale.url!, 'Link')
}
</script>

<style lang="sass" scoped>
.pair
  display: flex
  flex-wrap: wrap
  align-items: flex-start
  gap: 16px

  > .stack
    flex: 1
    min-width: 200px
    gap: 10px

    > .q-btn
      justify-self: start
</style>
