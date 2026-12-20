<template lang="pug">
q-form(@submit="store")
  header.head
    h3 {{ item.name || 'New credential' }}
    span.state.dim(v-if="item.id")
      i.st(:class="health.state")
      | {{ health.text }}

    .lane.push
      q-btn(:icon="symOutlinedPlayArrow" label="Test" :disable="!item.id" @click="test")
      q-btn(
        :icon="symOutlinedDownload"
        label="Import models"
        :disable="!item.id"
        @click="isImporting = true"
      )
      q-btn(
        v-if="isProcess"
        :icon="symOutlinedTerminal"
        label="Terminal"
        :disable="!item.id"
        :aria-pressed="isAtTerminal"
        @click="isAtTerminal = !isAtTerminal"
      )
      q-btn.icon(
        flat
        :icon="symOutlinedFileCopy"
        aria-label="Duplicate"
        @click="emit('copy', { ...clone(form), id: '', name: `${form.name} copy` })"
      )
      q-btn.icon(
        v-if="item.id"
        flat
        text-color="negative"
        :icon="symOutlinedDelete"
        aria-label="Delete"
        @click="drop"
      )
    q-btn(type="submit" color="dark" label="Save")

  ProcessFields(v-if="isProcess" :model-value="form")
  section.sec(v-if="!isProcess")
    header
      h2 Connection
      span.hint(v-if="form.preset") Started from the {{ form.preset }} preset. Everything it filled stays editable.
    .cols.connection
      label.field
        span.label Name
        q-input(v-model="form.name" :autofocus="!item.id" outlined dense)
      .field
        span.label Dialects
        .lane.wide
          q-checkbox(
            v-for="api in APIS"
            :key="api"
            v-model="form.apis"
            :val="api"
            :label="api"
            dense
          )
        span.hint(v-if="form.apis.length > 1") Preferred first: {{ form.apis.join(', ') }}.

      label.field.span2
        span.label Base URL
        q-input.mono(v-model="form.baseURL" placeholder="https://" outlined dense)
        span.hint Used as typed: gyrouter adds #[span.mono {{ path }}] and nothing else.

      label.field.span2
        span.label Key
        q-input.mono(
          v-model="form.key"
          :type="isShown ? 'text' : 'password'"
          placeholder="none, for a server that asks for none"
          autocomplete="off"
          outlined
          dense
        )
          template(#append)
            q-btn.icon.small(
              flat
              :icon="isShown ? symOutlinedVisibilityOff : symOutlinedVisibility"
              aria-label="Reveal"
              @click="isShown = !isShown"
            )
            q-btn.icon.small(
              flat
              :icon="symOutlinedContentCopy"
              aria-label="Copy"
              @click="copy(form.key, 'Key')"
            )

      label.field
        span.label Outbound proxy
        q-input.mono(v-model="form.proxy" placeholder="none" outlined dense)
        span.hint Optional. A URL this credential's requests leave through.
      label.field
        span.label Concurrent requests
        NumberInput.short(v-model="form.limit")
        span.hint 0 is unlimited.

  //- What shapes an HTTP request means nothing to a process.
  template(v-if="!isProcess")
    FoldSection(title="Headers" :hint="HEADERS" :open="!!form.headers")
      q-input.mono(
        v-model="form.headers"
        type="textarea"
        aria-label="Headers"
        placeholder="X-Title: gyrouter"
        autogrow
        outlined
        dense
      )
      template(#said)
        span.chip.mono(v-for="h in headers" :key="h") {{ h }}

    FoldSection(title="Extra JSON" :hint="EXTRA" :open="extras.length > 0")
      ExtraFields(v-model="form.extra" :kinds="kindsOf(form)")
      template(#said)
        span.chip.mono(v-for="k in extras" :key="k") {{ k }}

    FoldSection(title="Quirks" :hint="`${set.length} of 10 set`")
      CompatFields(v-model="form.compat")
      template(#said)
        span.chip.mono(v-for="q in set" :key="q") {{ q }}

  TerminalPane(v-if="isAtTerminal" :credential="item.id" @done="isAtTerminal = false")

  TrialDialog(v-if="trial" :what="trial" @done="trial = null")
  ImportDialog(v-if="isImporting" :from="item.id" @done="isImporting = false")
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, reactive, ref } from 'vue'
import { Dialog, Notify } from 'quasar'
import {
  symOutlinedContentCopy,
  symOutlinedDelete,
  symOutlinedDownload,
  symOutlinedFileCopy,
  symOutlinedPlayArrow,
  symOutlinedTerminal,
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import CompatFields from '@/components/CompatFields.vue'
import ExtraFields from '@/components/ExtraFields.vue'
import FoldSection from '@/components/FoldSection.vue'
import ImportDialog from '@/components/ImportDialog.vue'
import NumberInput from '@/components/NumberInput.vue'
import ProcessFields from '@/components/ProcessFields.vue'
import TrialDialog from '@/components/TrialDialog.vue'
import { attempt, confirmed, copy } from '@/attempt'
import { clone, kindsOf, quirks, remove, save, usersOf, type Credential } from '@/stores/config'
import { credentialHealth } from '@/stores/state'

// The terminal brings its emulator along, so it is fetched when first opened.
const TerminalPane = defineAsyncComponent(() => import('@/components/TerminalPane.vue'))

const APIS = ['chat', 'responses', 'messages', 'completions']
const PATHS: Record<string, string> = { chat: '/chat/completions' }

const HEADERS = 'One Name: value per line, sent on every request. {key} stands for the key.',
  EXTRA = "Merged into the outgoing body. A value overrides the client's; null removes the field."

// The credential to edit; one without an id is made. The form is its own copy from then on.
const props = defineProps<{ item: Credential }>()
const emit = defineEmits<{ saved: [id: string]; copy: [Credential] }>()

const form = reactive(clone(props.item))

const isShown = ref(false),
  isImporting = ref(false),
  isAtTerminal = ref(false),
  trial = ref<{ credential: string; upstream: string } | null>(null)

const isProcess = computed(() => form.method !== 'http')
const health = computed(() => credentialHealth(props.item.id))
const path = computed(() => PATHS[form.apis[0] ?? 'chat'] ?? `/${form.apis[0]}`)
const headers = computed(() => form.headers.split('\n').filter(h => h.trim()))
const extras = computed(() => Object.keys(form.extra))
const set = computed(() => quirks(form.compat))

async function store() {
  let id = ''

  const done = async () => (id = await save('credentials', form))
  if (await attempt(done, `${form.name} saved`)) emit('saved', id)
}

// A credential is tried under one of its upstream's names for a model: the one a model here
// already uses, to begin with.
function test() {
  const used = usersOf(props.item.id).flatMap(m => m.targets)
  const guess = used.find(t => t.credential === props.item.id)?.model ?? ''

  const asked = Dialog.create({
    title: 'Test',
    message: "Under which of the upstream's model names?",
    prompt: { model: guess, type: 'text', outlined: true, dense: true },
    ok: { label: 'Test', color: 'dark' },
    cancel: true,
  })

  asked.onOk((upstream: string) => (trial.value = { credential: props.item.id, upstream }))
}

async function drop() {
  const users = usersOf(props.item.id).map(m => m.id)

  if (users.length) {
    Notify.create({ type: 'negative', message: `Still used by ${users.join(', ')}.` })
    return
  }

  if (!(await confirmed(`Delete ${props.item.name}?`, 'Delete'))) return

  await attempt(() => remove('credentials', props.item.id), `${props.item.name} deleted`)
}
</script>

<style lang="sass" scoped>
@media (min-width: 761px)
  .connection
    grid-template-columns: minmax(0, 280px) minmax(0, 1fr)
</style>
