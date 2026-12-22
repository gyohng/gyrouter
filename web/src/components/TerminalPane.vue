<template lang="pug">
section.sec
  header
    h2 Terminal
    span.hint(v-if="typing") Press Enter to sign in; it closes once that went well. The shell is yours, and not sandboxed.
    span.hint(v-else)
      | A shell with this credential's home and environment, yours and not sandboxed.
      template(v-if="login") &nbsp;#[span.mono {{ login }}] signs in.
    q-btn.icon.small.push(
      flat
      :icon="symOutlinedClose"
      aria-label="Close the terminal"
      @click="emit('done')"
    )
  .box.screen(ref="screen")
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, useTemplateRef } from 'vue'
import { symOutlinedClose } from '@quasar/extras/material-symbols-outlined'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { shell } from '@/api/terminal'

// Where the operator signs a credential's CLI in, or installs one.
// login: the command that does it; typing: it is wanted now, and is typed for them.
const props = defineProps<{ credential: string; login?: string; typing?: boolean }>()
const emit = defineEmits<{ done: []; signed: [] }>()

const screen = useTemplateRef<HTMLElement>('screen')

const tokens = getComputedStyle(document.documentElement)
const token = (name: string) => tokens.getPropertyValue(name).trim()

const term = new Terminal({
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

const fit = new FitAddon(),
  typed = new TextEncoder(),
  socket = shell(props.credential),
  resized = new ResizeObserver(() => fit.fit())

function send(data: string | Uint8Array<ArrayBuffer>) {
  if (socket.readyState === WebSocket.OPEN) socket.send(data)
}

onMounted(() => {
  term.loadAddon(fit)
  term.open(screen.value!)
  resized.observe(screen.value!)

  term.onData(keys => send(typed.encode(keys)))
  term.onResize(size => send(JSON.stringify(size)))

  socket.onopen = () => {
    send(JSON.stringify({ cols: term.cols, rows: term.rows }))
    term.focus()
  }

  socket.onmessage = (e: MessageEvent<ArrayBuffer>) => term.write(new Uint8Array(e.data))

  // Once the shell has said something, it is there to be typed to.
  // It ends by itself after a login that went well.
  const type = () => send(typed.encode(`${props.login} && exit`))
  if (props.typing) socket.addEventListener('message', type, { once: true })

  socket.onclose = e => {
    if (props.typing && e.code === 1000) emit('signed')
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
