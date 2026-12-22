<template lang="pug">
q-dialog(:model-value="true" :maximized="Screen.width <= 760" @hide="emit('done')")
  .dialog
    q-form(@submit="store")
      header
        h1 {{ form.id ? 'Edit key' : 'New key' }}
        q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

      .body
        .cols
          label.field
            span.label Name
            q-input(v-model="form.name" outlined dense autofocus)
          label.field
            span.label Note
            q-input(v-model="form.note" outlined dense)

        label.field(v-if="form.id")
          span.label Key
          q-input.mono(
            :model-value="isShown ? form.key : masked(form.key)"
            placeholder="a new one is made when you save"
            readonly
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
              q-btn.icon.small(
                flat
                :icon="symOutlinedRefresh"
                aria-label="Regenerate"
                @click="form.key = ''"
              )
          span.hint Regenerating cuts off every client still using the old key.

        ModelAccess(v-model="form.models")

        .cols
          label.field
            span.label Requests a minute
            NumberInput(v-model="form.rate" placeholder="no limit")
          label.field
            span.label Tokens a day
            NumberInput(v-model="form.daily" placeholder="no limit")
            span.hint Cached ones count too. It starts over at the server's midnight.
        q-toggle(v-if="form.id" v-model="form.enabled" label="Enabled" dense)

      footer
        q-btn(v-if="form.id" flat text-color="negative" label="Delete" @click="drop")
        q-space
        q-btn(v-close-popup label="Cancel")
        q-btn(type="submit" color="dark" label="Save")
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { Notify, Screen } from 'quasar'
import {
  symOutlinedClose,
  symOutlinedContentCopy,
  symOutlinedRefresh,
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import ModelAccess from '@/components/ModelAccess.vue'
import NumberInput from '@/components/NumberInput.vue'
import { attempt, copy } from '@/attempt'
import { masked } from '@/format'
import { clone, config, remove, save, type Key } from '@/stores/config'

// The key to edit; one without an id is made.
const props = defineProps<{ item: Key }>()
const emit = defineEmits<{ done: []; made: [id: string] }>()

const form = reactive(clone(props.item))
const isShown = ref(false)

async function store() {
  let id = ''
  if (!(await attempt(async () => (id = await save('keys', form))))) return

  if (!props.item.id) emit('made', id)
  if (!form.key) offer(config.keys.find(k => k.id === id)!)
  emit('done')
}

// A new key is made to be given to somebody.
function offer({ name, key }: Key) {
  Notify.create({
    message: `${name || 'The key'} is ready`,
    timeout: 15_000,
    actions: [{ label: 'Copy the key', color: 'white', handler: () => void copy(key, 'Key') }],
  })
}

async function drop() {
  if (await attempt(() => remove('keys', form.id), `${form.name} deleted`)) emit('done')
}
</script>
