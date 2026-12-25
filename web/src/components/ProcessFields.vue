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
      span.hint.risky(v-if="cli?.terms")
        | {{ cli.terms.says }} #[a(:href="cli.terms.at" target="_blank" rel="noopener") Read them]
      span.hint(v-if="cli?.training")
        | {{ cli.training.says }} #[a(v-if="cli.training.at" :href="cli.training.at" target="_blank" rel="noopener") Look there]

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
        :options="sandboxes"
        options-dense
        outlined
        dense
        @update:model-value="box"
      )
      span.hint {{ confined }}
    label.field(v-if="form.sandbox === 'docker'")
      span.label Image
      q-input(v-model="form.image" outlined dense)
      span.hint What the container is made from. node:24, say: the program is installed in the home.
    label.field
      span.label Concurrent requests
      NumberInput.short(v-model="form.limit" :autofocus="limiting" placeholder="no limit")
      span.hint A request beyond it goes to the next target, or gets a 429 unless its policy waits for a free one.
    .field.span2(v-if="hasTools")
      q-toggle(v-model="form.tools" label="Let it use its own tools" :disable="!isBoxed" dense)
      span.hint(v-if="!isBoxed") Only in a sandbox.
      span.hint.risky(v-else-if="form.tools")
        | Whoever has an API key, and any text that finds its way into a prompt, can have it run
        | commands, change its files and send its login elsewhere. The sandbox keeps it from the
        | rest of this machine, and from nothing else.
      span.hint(v-else) Off, it only answers, as a model behind an API does. It has no shell and opens no files.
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
import { cliOf } from '@/clis'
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
  tmux: 'The program the prompt is typed into. {model} is filled in. It keeps its own tools, unless an argument here takes them away.',
  script:
    "Given to sh, with a chat completions body on its stdin: jq -r '.messages[-1].content' reads the question. What it prints is the answer, as text, a chat completion or a chat stream of data: lines.",
}

const ENVIRONMENT =
  "One KEY=value per line; {dir} stands for the home. Of gyrouter's own environment only PATH, LANG and the user's name are passed on."

const INSIDE =
  'its own home, the programs of the system, the network, and nothing else of this machine'

const SANDBOXES: Record<string, string> = {
  none: 'None: it gets at whatever gyrouter does, the keys of every credential included.',
  landlock: `Landlock: ${INSIDE}.`,
  bwrap: `bubblewrap: ${INSIDE}. Other processes are out of sight too.`,
  seatbelt: `Seatbelt, macOS's own: ${INSIDE}.`,
  docker: 'A container of its own, from an image you name.',
}

// The process half of a credential: a CLI, an agent, a terminal program or a script.
const form = defineModel<Credential>({ required: true })
defineProps<{ limiting?: boolean }>() // it is the limit that is to be changed

const cli = computed(() => cliOf(form.value))

// What the closed section says.
const set = computed(() => {
  const { dir, sandbox, tools, limit, shared } = form.value
  const list: string[] = []

  if (dir) list.push('home')
  if (sandbox) list.push(`sandbox: ${sandbox}`)
  if (tools) list.push('its own tools')
  if (limit) list.push(`${limit} at once`)
  if (shared) list.push("limits are the account's")

  return list
})

// By name: a variable can hold a token.
const variables = computed(() => {
  const lines = form.value.env.split('\n').filter(l => l.trim())
  return lines.map(l => l.split('=')[0])
})

const boxes = computed(() => state.boxes ?? [])

const sandboxes = computed(() => (boxes.value.length ? ['auto', ...boxes.value, 'none'] : ['none']))

const isBoxed = computed(() => form.value.sandbox !== 'none')

const hasTools = computed(() => {
  const { method, command, sandbox } = form.value
  if (!['cli', 'acp'].includes(method)) return false

  // agy runs a command only at a terminal it opens itself, and Landlock lets it open none.
  const box = !sandbox || sandbox === 'auto' ? state.sandbox : sandbox
  return !(box === 'landlock' && /^(\S*\/)?agy\b/.test(command))
})

function box(sandbox: string) {
  form.value.sandbox = sandbox
  if (sandbox === 'none') form.value.tools = false
}

const confined = computed(() => {
  const asked = form.value.sandbox || 'auto'
  if (asked === 'none') return SANDBOXES.none

  if (asked === 'auto') {
    if (!boxes.value.length)
      return 'No sandbox works on this machine, so it does not run. Choose none to run it without.'
    return SANDBOXES[state.sandbox]
  }

  return boxes.value.includes(asked)
    ? SANDBOXES[asked]
    : `${asked} does not work on this machine, so it does not run.`
})
</script>

<style lang="sass" scoped>
.risky
  color: var(--cooling)
</style>
