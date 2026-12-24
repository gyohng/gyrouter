<template lang="pug">
q-dialog(
  :model-value="true"
  :maximized="Screen.width <= 760"
  :no-backdrop-dismiss="diff(start, form).length > 0"
  :no-esc-dismiss="diff(start, form).length > 0"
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

        .note(v-if="PASSING.includes(form.kind)")
          q-icon(:name="symOutlinedInfo")
          span Reads the limits off the answers that pass through anyway. It sends nothing of its own.
        .note(v-if="UNOFFICIAL.includes(form.kind)")
          q-icon(:name="symOutlinedWarning")
          span This asks an endpoint outside the vendor's documentation. It can change without notice.

        .lane(v-if="isBusy || (!form.id && others.length > 1)")
          p.hint.grow
            | Or all at once: {{ some(others.map(c => c.name)) }}.
            template(v-if="unofficial.length")
              |
              | For {{ some(unofficial) }} this asks undocumented endpoints.
          q-btn.small(:label="`Track all ${others.length}`" :loading="isBusy" @click="trackAll")

      footer
        q-btn(v-if="form.id" flat text-color="negative" label="Delete" @click="drop")
        q-space
        q-btn(v-close-popup label="Cancel")
        q-btn(type="submit" color="dark" label="Save" :disable="isBusy" :loading="isSaving")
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
import { remove, save, some } from '@/stores/config'
import type { Tracker } from '@/stores/config'
import { kindFor, kindsFor, PASSING, readAgain } from '@/stores/quota'
import { track, UNOFFICIAL, untracked } from '@/stores/quota'
import { adopt } from '@/unsaved'

// The tracker to edit; one without an id is made.
const props = defineProps<{ item: Tracker }>()
const emit = defineEmits<{ done: [] }>()

const READING = '{"quotas": [{"name": "5 hours", "amount": 12, "limit": 100, "unit": "%"}]}'

const form = reactive(clone(props.item))
watch(
  () => config.trackers.find(t => t.id === props.item.id),
  (now, was) => now && was && !isSaving.value && adopt(form, was, now)
)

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

const unofficial = computed(() =>
  others.value.filter(c => UNOFFICIAL.includes(kindFor(c))).map(c => c.name)
)

async function trackAll() {
  isBusy.value = true

  const isDone = await attempt(async () => {
    for (const c of [...others.value]) {
      const id = await track(c)
      void attempt(() => readAgain(id))
    }
  })

  isBusy.value = false
  if (isDone) emit('done')
}

async function drop() {
  if (await erase(props.item.name, () => remove('trackers', form.id), '')) emit('done')
}
</script>
