<template lang="pug">
section.sec
  header
    h2 Process
    span.hint {{ RUNS[form.method] }}
  .cols
    label.field
      span.label Name
      q-input(v-model="form.name" :autofocus="!form.id" outlined dense)
    label.field(v-if="form.method === 'cli'")
      span.label Driver
      q-select(v-model="form.driver" :options="DRIVERS" options-dense outlined dense)
      span.hint Which CLI it is. This decides how it is started and how its output is read.
    label.field(v-if="form.method === 'acp'")
      span.label Speaks
      q-select(
        v-model="form.driver"
        :options="PROTOCOLS"
        emit-value
        map-options
        options-dense
        outlined
        dense
      )
      span.hint Codex's app-server has a protocol of its own.
    label.field(v-if="form.method === 'tmux'")
      span.label Idle prompt
      q-input.mono(v-model="form.ready" outlined dense)
      span.hint A pattern the last line on the screen matches when the program waits for input, such as ^>+$ for > or >>>. Trailing spaces are ignored.

    label.field.span2
      span.label Command
      q-input.mono(v-model="form.command" outlined dense)
      span.hint {{ COMMAND[form.method] }}

FoldSection(title="Home, sandbox and limits" :open="limiting")
  .cols
    label.field
      span.label Home directory
      q-input(v-model="form.dir" placeholder="its own, in the data directory" outlined dense)
      span.hint The process's HOME. Its login and settings are kept there.

    label.field
      span.label Sandbox
      q-select(
        :model-value="form.sandbox || 'auto'"
        :options="['auto', ...Object.keys(SANDBOXES)]"
        :option-disable="isMissing"
        options-dense
        outlined
        dense
        @update:model-value="form.sandbox = $event"
      )
      span.hint {{ confined }}
    label.field(v-if="form.sandbox === 'docker'")
      span.label Image
      q-input(v-model="form.image" outlined dense)
      span.hint What the container is made from. It has to hold the program.
    label.field
      span.label Concurrent requests
      NumberInput.short(v-model="form.limit" :autofocus="limiting" placeholder="no limit")
      span.hint A request beyond it goes to the next target, or gets a 429 unless its policy waits for a free one.
    .field
      q-toggle(v-model="form.shared" label="Limits are the account's" dense)
      span.hint For an account whose models share one quota: a refusal of one cools them all.
  template(#said)
    span.chip(v-for="s in set" :key="s") {{ s }}

FoldSection(title="Environment" :hint="ENVIRONMENT")
  q-input.mono(
    v-model="form.env"
    type="textarea"
    aria-label="Environment"
    placeholder="KEY=value"
    autogrow
    outlined
    dense
  )
  template(#said)
    span.chip(v-for="v in variables" :key="v") {{ v }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import FoldSection from '@/components/FoldSection.vue'
import NumberInput from '@/components/NumberInput.vue'
import type { Credential } from '@/stores/config'
import { state } from '@/stores/state'

const DRIVERS = ['claude', 'codex', 'agy', 'grok'],
  PROTOCOLS = [
    { label: 'ACP', value: '' },
    { label: 'Codex app-server', value: 'codex' },
  ]

const RUNS: Record<string, string> = {
  cli: "One process per request, in this credential's own home.",
  acp: 'One agent kept running, a session of it per request.',
  tmux: 'A program at a terminal, started anew for each request. Nothing streams.',
  script: 'Run anew for each request.',
}

const COMMAND: Record<string, string> = {
  cli: 'Fixed arguments included. The driver adds the rest.',
  acp: 'What starts the agent speaking the Agent Client Protocol on its stdio.',
  tmux: 'The program the prompt is typed into. {model} is filled in.',
  script:
    "Given to sh, with a chat completions body on its stdin: jq -r '.messages[-1].content' reads the question. What it prints is the answer, as text, a chat completion or a chat stream of data: lines.",
}

const ENVIRONMENT =
  "One KEY=value per line; {dir} stands for the home. Of gyrouter's own environment only PATH, LANG and the user's name are passed on."

const HIDDEN = 'the system read-only, no data directory, no other home'

const SANDBOXES: Record<string, string> = {
  none: 'Nothing more: its own home and environment already keep accounts apart.',
  landlock: `Landlock: ${HIDDEN}. Linux 6.2 or newer, no privileges.`,
  bwrap: `bubblewrap: ${HIDDEN}. Needs user namespaces.`,
  docker: 'A container of its own. The Docker daemon has to see the home at the same path.',
}

// The process half of a credential: a CLI, an agent, a terminal program or a script.
const form = defineModel<Credential>({ required: true })
defineProps<{ limiting?: boolean }>() // it is the limit that is to be changed

// auto is the first of bwrap and landlock that works here: what comes before it does not.
function isMissing(sandbox: string) {
  if (sandbox === 'bwrap') return state.sandbox !== 'bwrap'
  return sandbox === 'landlock' && state.sandbox === 'none'
}

// What the closed section says.
const set = computed(() => {
  const { dir, sandbox, limit, shared } = form.value
  const list: string[] = []

  if (dir) list.push('home')
  if (sandbox) list.push(`sandbox: ${sandbox}`)
  if (limit) list.push(`${limit} at once`)
  if (shared) list.push("limits are the account's")

  return list
})

// By name: a variable can hold a token.
const variables = computed(() => {
  const lines = form.value.env.split('\n').filter(l => l.trim())
  return lines.map(l => l.split('=')[0])
})

const confined = computed(() => {
  const asked = form.value.sandbox || 'auto'
  if (isMissing(asked)) return `${asked} does not work on this machine: every request would fail.`
  if (asked !== 'auto') return SANDBOXES[asked]

  return `On this machine auto is ${state.sandbox}. ${SANDBOXES[state.sandbox] ?? ''}`
})
</script>
