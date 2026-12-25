<template lang="pug">
q-dialog(
  :model-value="true"
  :maximized="Screen.width <= 760"
  :no-backdrop-dismiss="isChanged"
  :no-esc-dismiss="isChanged"
  @hide="emit('done')"
)
  .dialog
    q-form(@submit="store")
      header
        h1 {{ form.id ? 'Edit tracker' : 'Add tracker' }}
        q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

      .body
        label.field
          span.label Name
          q-input(
            v-model="form.name"
            outlined
            dense
            autofocus
            @focus="!form.id && form.name === suggested && typeOver($event)"
          )

        .cols
          label.field
            span.label Credential
            q-select(
              v-model="form.credential"
              :options="credentialsByName"
              option-value="id"
              option-label="name"
              emit-value
              map-options
              options-dense
              outlined
              dense
              @update:model-value="settle"
            )
          label.field
            span.label Kind
            q-select(
              v-model="form.kind"
              :options="kinds"
              emit-value
              map-options
              options-dense
              outlined
              dense
              @update:model-value="isChosen = true"
            )

        label.field(v-if="form.kind === 'script'")
          span.label Command
          q-input.mono(v-model="form.command" outlined dense)
          span.hint Run by sh with the credential's environment; its home is ~, as in ~/quota.sh. It has to print a reading: #[span.mono {{ READING }}]

        template(v-if="form.kind === 'url'")
          label.field
            span.label Address
            q-input(
              v-model="form.url"
              :loading="isLooking"
              :error="!!refusal"
              :error-message="refusal"
              placeholder="/v1/balance"
              hide-bottom-space
              outlined
              dense
              @keydown.enter.prevent="look"
              @blur="look"
            )
            span.hint On the credential's own host, or a whole address elsewhere. It is asked with the credential's key, and has to answer in JSON.
          .cols
            label.field(v-for="f in FIGURES" :key="f.key")
              span.label {{ f.label }}
              q-select(
                :model-value="form[f.key]"
                :options="found"
                emit-value
                map-options
                options-dense
                clearable
                outlined
                dense
                @update:model-value="form[f.key] = $event ?? ''"
              )
            label.field
              span.label Unit
              q-input(v-model="form.unit" placeholder="USD" outlined dense)

        .note(v-if="PASSING.includes(form.kind)")
          q-icon(:name="symOutlinedInfo")
          span Reads the limits off the answers that pass through anyway. It sends nothing of its own.
        .note(v-if="UNOFFICIAL.includes(form.kind)")
          q-icon(:name="symOutlinedWarning")
          span This asks an endpoint outside the vendor's documentation. It can change without notice.

        .lane(v-if="isBusy || (!form.id && others.length > 1)")
          p.hint.grow Or all at once: {{ offered() }}.
          q-btn.small(:label="`Track all ${others.length}`" :loading="isBusy" @click="startAll")

      footer
        q-btn(v-if="form.id" flat text-color="negative" label="Delete" @click="drop")
        q-space
        q-btn(v-close-popup label="Cancel")
        q-btn(
          type="submit"
          color="dark"
          label="Save"
          :disable="isBusy || isBlank"
          :loading="isSaving"
        )
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { Screen } from 'quasar'
import {
  symOutlinedClose,
  symOutlinedInfo,
  symOutlinedWarning,
} from '@quasar/extras/material-symbols-outlined'
import { attempt } from '@/attempt'
import { diff } from '@/diff'
import { erase } from '@/erase'
import { typeOver } from '@/selection'
import { clone, config, credentialName, credentialOf, credentialsByName } from '@/stores/config'
import { remove, save } from '@/stores/config'
import type { Tracker } from '@/stores/config'
import { figuresAt, kindFor, kindsFor, PASSING, readAgain } from '@/stores/quota'
import { offered, trackAll, UNOFFICIAL, untracked } from '@/stores/quota'
import { adopt, guard } from '@/unsaved'

// The tracker to edit; one without an id is made.
const props = defineProps<{ item: Tracker }>()
const emit = defineEmits<{ done: [] }>()

const READING = '{"quotas": [{"name": "5 hours", "amount": 12, "limit": 100, "unit": "%"}]}'

const form = reactive(clone(props.item))
watch(
  () => config.trackers.find(t => t.id === props.item.id),
  (now, was) => now && was && !isSaving.value && adopt(form, was, now)
)

const FIGURES = [
  { key: 'left', label: 'What is left' },
  { key: 'used', label: 'What is used' },
  { key: 'limit', label: 'Out of' },
] as const

const found = ref<{ value: string; label: string }[]>([]),
  isLooking = ref(false),
  refusal = ref('')

let looked = '' // the address the figures are of

// look asks the address, for its figures to choose among. The likely one is chosen.
async function look() {
  const { credential, url = '' } = form
  if (!url || looked === credential + url) return

  looked = credential + url
  isLooking.value = true
  refusal.value = ''
  found.value = []

  try {
    const all = await figuresAt(credential, url)
    found.value = all.map(f => ({ value: f.path, label: `${f.path}: ${f.value}` }))
    if (isBlank.value)
      form.left = all.find(f => /balance|remain|left|avail/i.test(f.path))?.path ?? ''
  } catch (e) {
    refusal.value = (e as Error).message
    looked = ''
  } finally {
    isLooking.value = false
  }
}

const isBlank = computed(() => form.kind === 'url' && !form.left && !form.used)

if (form.kind === 'url') void look()

const kinds = computed(() => kindsFor(credentialOf(form.credential)))

// What a new tracker is called until it is given a name of its own.
let suggested = ''

const isChosen = ref(!!form.id) // the kind, by the operator

// A kind nobody chose, or one that cannot read the credential, gives way to the one made for it.
function settle() {
  const c = credentialOf(form.credential)
  if (!kinds.value.some(k => k.value === form.kind)) isChosen.value = false
  if (!isChosen.value) form.kind = kindFor(c)

  if (c && !form.id && form.name === suggested) form.name = suggested = `${c.name} limits`
}

settle()

const start = clone(form),
  isSaving = ref(false)

const isChanged = computed(() => diff(start, form).length > 0)
guard(isChanged)

// What was saved is read at once: a tile with nothing on it says little.
async function store() {
  const saved = async () => {
    const id = await save('trackers', form)
    void attempt(() => readAgain(id))
  }

  form.name = form.name.trim() || `${credentialName(form.credential)} limits`
  isSaving.value = true
  const isSaved = await attempt(saved)
  isSaving.value = false
  if (isSaved) emit('done')
}

const others = computed(untracked),
  isBusy = ref(false)

async function startAll() {
  isBusy.value = true
  const isDone = await attempt(trackAll)
  isBusy.value = false
  if (isDone) emit('done')
}

async function drop() {
  if (await erase(props.item.name, () => remove('trackers', form.id), '')) emit('done')
}
</script>
