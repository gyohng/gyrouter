<template lang="pug">
q-dialog(:model-value="true" :maximized="Screen.width <= 760" @hide="emit('done')")
  .dialog
    q-form(@submit="store")
      header
        h1 {{ form.id ? 'Edit tracker' : 'Add tracker' }}
        q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

      .body
        label.field
          span.label Name
          q-input(v-model="form.name" outlined dense autofocus)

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
          span.hint Given to sh in the credential's home, with its environment. It prints a reading: #[span.mono {{ READING }}]

        .note(v-if="PASSING.includes(form.kind)")
          q-icon(:name="symOutlinedInfo")
          span Reads the limits stated in the answers that pass through this credential anyway. It sends nothing of its own.
        .note(v-if="UNOFFICIAL.includes(form.kind)")
          q-icon(:name="symOutlinedWarning")
          span This asks an endpoint outside the vendor's documentation. It can change without notice.

      footer
        q-btn(v-if="form.id" flat text-color="negative" label="Delete" @click="drop")
        q-space
        q-btn(v-close-popup label="Cancel")
        q-btn(type="submit" color="dark" label="Save")
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { Screen } from 'quasar'
import {
  symOutlinedClose,
  symOutlinedInfo,
  symOutlinedWarning,
} from '@quasar/extras/material-symbols-outlined'
import { attempt } from '@/attempt'
import { clone, credentialOf, credentialsByName, remove, save, type Tracker } from '@/stores/config'
import { kindFor, kindsFor, PASSING, readAgain, UNOFFICIAL } from '@/stores/quota'

// The tracker to edit; one without an id is made.
const props = defineProps<{ item: Tracker }>()
const emit = defineEmits<{ done: [] }>()

const READING = '{"quotas": [{"name": "5 hours", "amount": 12, "limit": 100, "unit": "%"}]}'

const form = reactive(clone(props.item))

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

// What was saved is read at once: a tile with nothing on it says little.
async function store() {
  const saved = async () => readAgain(await save('trackers', form))
  if (await attempt(saved)) emit('done')
}

async function drop() {
  if (await attempt(() => remove('trackers', form.id), `${form.name} deleted`)) emit('done')
}
</script>
