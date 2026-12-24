<template lang="pug">
section.sec(ref="pane")
  header
    h2 Terminal
    span.hint(v-if="isTyping")
      | Press Enter to {{ aim }}. This closes once that is done. The shell is not sandboxed.
    span.hint(v-else)
      | A shell with this credential's home and environment. It is not sandboxed.
      | &nbsp;Shift+Tab leaves it.
    .lane.push
      q-btn.small(
        v-if="cli"
        :label="isTyping ? 'Start over' : 'Sign in'"
        title="Starts afresh, with the command that signs in typed"
        @click="emit('login')"
      )
      q-btn.small(
        v-if="cli?.install && !isTyping"
        label="Update"
        title="Types the command that installs its latest version, for every credential"
        @click="update"
      )
      q-btn.icon.small(
        flat
        :icon="symOutlinedClose"
        aria-label="Close the terminal"
        @click="emit('done')"
      )
  .box.screen(ref="screen" @touchstart="touch" @touchmove="drag")
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { shell } from '@/api/terminal'
import type { Cli } from '@/clis'

// Where the operator signs a credential's CLI in, or installs one.
// typing: signing in is wanted now. hasToken: its environment has a token, so that a CLI only
// has to be installed.
const props = defineProps<{
  credential: string
  cli?: Cli
  typing?: boolean
  hasToken?: boolean
}>()
const emit = defineEmits<{ done: []; login: []; signed: [byLogin: boolean] }>()

const pane = useTemplateRef<HTMLElement>('pane'),
  screen = useTemplateRef<HTMLElement>('screen'),
  isInstalled = ref(true)

// The command that signs in is typed for them, and the one that installs what is missing.
const isTyping = computed(() => !!props.cli && (props.typing || !isInstalled.value))
const isLogin = computed(() => isInstalled.value || !props.hasToken)

const aim = computed(() =>
  [!isInstalled.value && 'install it', isLogin.value && 'sign in'].filter(Boolean).join(' and ')
)

const tokens = getComputedStyle(document.documentElement)
const token = (name: string) => tokens.getPropertyValue(name).trim()

// Signing in begins at an address the CLI prints.
function visit(_: MouseEvent, address: string) {
  window.open(address, '_blank', 'noopener')
}

const term = new Terminal({
  linkHandler: { activate: visit },
  fontFamily: token('--mono'),
  fontSize: 12,
  lineHeight: 1.4,
  minimumContrastRatio: 4.5, // programs colour their text for a dark screen
  theme: {
    background: token('--white'),
    foreground: token('--ink-2'),
    cursor: token('--ink'),
    cursorAccent: token('--white'),
    selectionBackground: token('--accent-line'),
  },
})

term.attachCustomKeyEventHandler(e => !(e.key === 'Tab' && e.shiftKey)) // the way out by keyboard

const fit = new FitAddon(),
  typed = new TextEncoder(),
  socket = shell(props.credential),
  resized = new ResizeObserver(() => fit.fit())

function send(data: string | Uint8Array<ArrayBuffer>) {
  if (socket.readyState === WebSocket.OPEN) socket.send(data)
}

// Enter is left to them.
function update() {
  send(typed.encode(props.cli!.install))
  term.focus()
}

// xterm does not scroll by touch. At either end of what it holds the page takes over.
let touchedAt = 0

function touch(e: TouchEvent) {
  touchedAt = e.touches[0]!.clientY
}

function drag(e: TouchEvent) {
  const by = touchedAt - e.touches[0]!.clientY,
    { viewportY, baseY } = term.buffer.active
  if (by < 0 ? viewportY === 0 : viewportY === baseY) return

  e.preventDefault()

  const row = screen.value!.querySelector('.xterm-screen')!.clientHeight / term.rows,
    rows = Math.trunc(by / row)
  term.scrollLines(rows)
  touchedAt -= rows * row
}

onMounted(() => {
  term.loadAddon(fit)
  term.loadAddon(new WebLinksAddon(visit))
  term.open(screen.value!)
  resized.observe(screen.value!)

  term.onData(keys => send(typed.encode(keys)))
  term.onResize(size => send(JSON.stringify(size)))

  socket.onopen = () => {
    send(JSON.stringify({ cols: term.cols, rows: term.rows }))
    term.focus()
    pane.value!.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }

  let isTyped = false

  socket.onmessage = (e: MessageEvent<ArrayBuffer | string>) => {
    if (typeof e.data === 'string') {
      isInstalled.value = (JSON.parse(e.data) as { isInstalled: boolean }).isInstalled
      return
    }

    term.write(new Uint8Array(e.data))
    if (isTyped || !isTyping.value) return

    // Once the shell has said something, it is there to be typed to.
    // It ends by itself after a login that went well.
    const { install, login } = props.cli!
    const steps = [!isInstalled.value && install, isLogin.value && login, 'exit']
    send(typed.encode(steps.filter(Boolean).join(' && ')))
    isTyped = true
  }

  socket.onclose = e => {
    if (isTyping.value && e.code === 1000) emit('signed', isLogin.value)
    else term.write('\r\nThe shell has ended.\r\n')
  }
})

onBeforeUnmount(() => {
  resized.disconnect()
  socket.close()
  term.dispose()
})
</script>

<style lang="sass" scoped>
.screen
  height: 360px
  padding: 8px 4px 8px 12px
  overflow: hidden
</style>
