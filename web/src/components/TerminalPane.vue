<template lang="pug">
section.sec
  header
    h2 Terminal
    span.hint A shell with this credential's home and environment. It is yours, and it is not sandboxed.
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
const props = defineProps<{ credential: string }>()
const emit = defineEmits<{ done: [] }>()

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
  socket.onclose = () => term.write('\r\nThe shell has ended.\r\n')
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
