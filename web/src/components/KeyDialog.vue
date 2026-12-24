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
        h1 {{ form.id ? 'Edit key' : 'New key' }}
        q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

      .body
        .cols
          label.field
            span.label Name
            q-input(
              v-model="form.name"
              :autofocus="!at"
              outlined
              dense
              @focus="!form.id && form.name === item.name && typeOver($event)"
            )
          label.field
            span.label Note
            q-input(v-model="form.note" outlined dense)

        label.field(v-if="form.id")
          span.label Key
          q-input.mono(
            :model-value="isShown ? form.key : masked(form.key)"
            placeholder="a new one once saved"
            readonly
            outlined
            dense
          )
            template(v-if="!form.key" #append)
              q-btn.small(flat label="Undo" @click="keepKey")
            template(v-else #append)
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
                title="Regenerate"
                aria-label="Regenerate"
                @click="form.key = ''"
              )
          span.hint(v-if="!form.key") Saving cuts off every client still using the old key.

        ModelAccess(v-model="form.models")

        .cols
          label.field
            span.label Requests a minute
            NumberInput(
              v-model="form.rate"
              placeholder="no limit"
              :autofocus="at === 'rate'"
              @focus="at === 'rate' && typeOver($event)"
            )
          label.field
            span.label Tokens a day
            NumberInput(
              v-model="form.daily"
              placeholder="no limit"
              :autofocus="at === 'daily'"
              @focus="at === 'daily' && typeOver($event)"
            )
            span.hint(v-if="form.daily && spent >= form.daily")
              b {{ short(spent) }} are used today:
              |
              | with this limit it is refused until {{ due(resets) }}.
            span.hint(v-else)
              template(v-if="spent") {{ short(spent) }} are used today.
              |
              | Cached tokens count too.
              |
              template(v-if="resets") Resets daily at {{ clock(resets).slice(0, 5) }}.
        q-toggle(v-if="form.id" v-model="form.enabled" label="Enabled" dense)

      footer
        q-btn(v-if="form.id" flat text-color="negative" label="Delete" @click="drop")
        q-btn(
          v-if="form.id"
          v-close-popup
          flat
          label="Log"
          aria-label="Its requests in the log"
          :disable="isChanged"
          :to="{ path: '/log', query: { key: form.id } }"
        )
        q-btn.icon(
          v-if="form.id"
          flat
          :icon="symOutlinedFileCopy"
          title="Duplicate: a new key with the same models and limits"
          aria-label="Duplicate"
          @click="emit('copy', another())"
        )
        q-space
        q-btn(v-close-popup label="Cancel")
        q-btn(type="submit" color="dark" label="Save" :loading="isSaving")
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { Screen } from 'quasar'
import {
  symOutlinedClose,
  symOutlinedContentCopy,
  symOutlinedFileCopy,
  symOutlinedRefresh,
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import ModelAccess from '@/components/ModelAccess.vue'
import NumberInput from '@/components/NumberInput.vue'
import { attempt, copy } from '@/attempt'
import { diff } from '@/diff'
import { erase } from '@/erase'
import { clock, due, masked, short } from '@/format'
import { typeOver } from '@/selection'
import { fetchSpent, lastAsked } from '@/stores/analytics'
import { clone, config, remove, save, unused, type Key } from '@/stores/config'
import { adopt, guard } from '@/unsaved'

// The key to edit; one without an id is made. `made` tells of a new key, or a new value of one.
// at: the limit it is opened for
const props = defineProps<{ item: Key; at?: 'rate' | 'daily' }>()
const emit = defineEmits<{ done: []; made: [id: string]; copy: [Key] }>()

const form = reactive(clone(props.item))
watch(
  () => config.keys.find(k => k.id === props.item.id),
  (now, was) => now && was && !isSaving.value && adopt(form, was, now)
)

const isShown = ref(false),
  isSaving = ref(false),
  isDone = ref(false)

const isChanged = computed(() => !isDone.value && diff(props.item, form).length > 0)
guard(isChanged)

// A help with the limit, which is done without where it cannot be had.
const spent = ref(0),
  resets = ref(0)

void fetchSpent().then(
  all => {
    spent.value = all.tokens[form.id] ?? 0
    resets.value = all.resets
  },
  () => {}
)

async function store() {
  let id = ''
  form.name = form.name.trim() || unused('Key', config.keys)
  isSaving.value = true
  const isSaved = await attempt(async () => (id = await save('keys', form)))
  isSaving.value = false
  if (!isSaved) return

  isDone.value = true
  if (!form.key) emit('made', id)
  emit('done')
}

function another() {
  const name = unused(form.name, config.keys)
  return { ...clone(form), id: '', key: '', note: '', enabled: true, name }
}

function keepKey() {
  form.key = config.keys.find(k => k.id === form.id)!.key
}

async function drop() {
  const toll = async () => ` Every client using it is cut off.${await lastAsked('keys', [form.id])}`

  if (await erase(props.item.name, () => remove('keys', form.id), toll)) emit('done')
}
</script>
