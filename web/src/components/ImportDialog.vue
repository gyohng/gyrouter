<template lang="pug">
q-dialog(
  :model-value="true"
  :maximized="Screen.width <= 760"
  @before-hide="isGone = true"
  @hide="emit('done', from === credential ? refusal : '')"
)
  .dialog
    q-form(@submit="store")
      header
        h1 Import models
        q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

      .body
        .cols
          label.field
            span.label From
            q-select(
              v-model="credential"
              :options="credentialsByName"
              option-value="id"
              option-label="name"
              emit-value
              map-options
              options-dense
              outlined
              dense
              @update:model-value="list"
            )
          label.field
            span.label Into the folder
            q-input(v-model="folder" placeholder="the top level" outlined dense)

        .note(v-if="refusal")
          q-icon(:name="symOutlinedBlock")
          span
            SaidText(:text="refusal")
        .lane(v-else-if="!listed")
          q-spinner(size="18px")
          span.dim Asking the upstream what it has.

        template(v-else)
          .lane
            q-input.grow(
              v-model="find"
              :placeholder="`Find among ${listed.length}`"
              :autofocus="Screen.width > 760"
              outlined
              dense
              @keydown.enter="tickFirst"
            )
              template(#prepend)
                q-icon(:name="symOutlinedSearch")
            q-btn(
              :label="isAll ? 'None' : `All ${fresh.length}`"
              :disable="!fresh.length"
              @click="tick"
            )

          q-virtual-scroll.box.found(
            v-slot="{ item }"
            :items="shown"
            :virtual-scroll-item-size="28"
          )
            q-checkbox(
              :key="item.id"
              v-model="ticked"
              :val="item.id"
              :disable="has(item.id)"
              dense
            )
              span {{ item.id }}
              span.hint {{ has(item.id) ? 'here already' : about(item) }}

      footer
        span.hint.grow
          template(v-if="!refusal") Each one ticked becomes a model with this one target.
        q-btn(v-close-popup label="Cancel")
        q-btn(
          v-if="refusal && !isKeyRefused(refusal)"
          color="dark"
          label="Try again"
          @click="list"
        )
        q-btn(
          v-else-if="refusal"
          v-close-popup
          color="dark"
          label="Change the key"
          :to="from === credential ? undefined : `/credentials?id=${credential}`"
        )
        q-btn(
          v-else
          type="submit"
          color="dark"
          :label="ticked.length ? `Import ${ticked.length}` : 'Import'"
          :disable="!ticked.length"
          :loading="isBusy"
        )
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Screen } from 'quasar'
import {
  symOutlinedBlock,
  symOutlinedClose,
  symOutlinedSearch,
} from '@quasar/extras/material-symbols-outlined'
import SaidText from '@/components/SaidText.vue'
import { attempt } from '@/attempt'
import { short } from '@/format'
import {
  addModels,
  config,
  credentialsByName,
  filed,
  folderFor,
  newModel,
  newTarget,
  usersOf,
} from '@/stores/config'
import { type Model } from '@/stores/config'
import { describe, isKeyRefused, upstreamModels, type Listed } from '@/stores/state'

// The credential to list first; otherwise the newest that no model uses yet.
const props = defineProps<{ from?: string }>()
const emit = defineEmits<{ done: [refusal: string] }>()

const router = useRouter()

const unused = config.credentials.findLast(c => !usersOf(c.id).length)

const credential = ref(props.from ?? (unused ?? config.credentials[0])?.id ?? ''),
  folder = ref(''),
  find = ref('')

const listed = ref<Listed[]>(),
  ticked = ref<string[]>([]),
  refusal = ref(''),
  isBusy = ref(false)

// What is not here yet comes first.
const shown = computed(() => {
  const q = find.value.toLowerCase()
  const found = listed.value!.filter(l => l.id.toLowerCase().includes(q))

  return [...found.filter(l => !has(l.id)), ...found.filter(l => has(l.id))]
})

const fresh = computed(() => shown.value.filter(l => !has(l.id)).map(l => l.id))
const isAll = computed(
  () => fresh.value.length > 0 && fresh.value.every(id => ticked.value.includes(id))
)

let asked = 0 // how many times

async function list() {
  listed.value = undefined
  ticked.value = []
  refusal.value = ''

  // An answer that comes after another credential was picked is not for this list.
  const mine = ++asked
  folder.value = folderFor(credential.value)

  try {
    const models = await upstreamModels(credential.value)
    if (mine !== asked) return

    listed.value = models
    if (fresh.value.length === 1) tick()
  } catch (e) {
    if (mine === asked) refusal.value = (e as Error).message
  }
}

// All of what the search shows, or none of it; what it hides stays as it was.
function tick() {
  const others = ticked.value.filter(id => !fresh.value.includes(id))
  ticked.value = isAll.value ? others : [...others, ...fresh.value]
}

// Enter ticks the first found and makes way for the next search; with none it imports.
function tickFirst(e: KeyboardEvent) {
  if (!find.value) return

  e.preventDefault()
  const [first] = fresh.value
  if (!first) return

  if (!ticked.value.includes(first)) ticked.value.push(first)
  find.value = ''
}

function idOf(upstream: string) {
  return filed(folder.value, upstream)
}

function has(upstream: string) {
  const reaches = (m: Model) =>
    m.targets.some(t => t.credential === credential.value && t.model === upstream)

  return config.models.some(reaches)
}

function about(l: Listed) {
  const said = [l.kind, l.context && `${short(l.context)} context`, l.efforts?.join(' ')]
  return said.filter(Boolean).join(' · ')
}

function imported(l: Listed): Model {
  const m = newModel()

  m.id = idOf(l.id)
  m.targets = [{ ...newTarget(), credential: credential.value, model: l.id }]
  describe(m, l)

  return m
}

// Whoever closed the dialog and went on is not called back.
const isGone = ref(false)
onUnmounted(() => (isGone.value = true))

async function store() {
  const models = listed.value!.filter(l => ticked.value.includes(l.id)).map(imported)
  const said = `${models.length} imported into ${folder.value || 'the top level'}`

  const isFirst = !config.models.length

  isBusy.value = true
  const isStored = await attempt(() => addModels(models), said)
  isBusy.value = false
  if (!isStored) return

  if (isFirst && !isGone.value) void router.push('/') // where the snippet to paste is
  emit('done', '')
}

void list()
</script>

<style lang="sass" scoped>
.found
  height: 308px
  padding: 6px 10px

  .q-checkbox
    display: flex
    height: 28px

  .hint
    margin-left: 10px
</style>
