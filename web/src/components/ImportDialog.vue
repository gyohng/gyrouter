<template lang="pug">
q-dialog(:model-value="true" :maximized="Screen.width <= 760" @hide="emit('done')")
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
              :options="config.credentials"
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
            q-input.mono(v-model="folder" placeholder="the top level" outlined dense)

        p.hint(v-if="refusal") {{ refusal }}
        .lane(v-else-if="!listed")
          q-spinner(size="18px")
          span.dim Asking the upstream what it has.

        template(v-else)
          q-input(v-model="find" :placeholder="`Find among ${listed.length}`" outlined dense)
            template(#prepend)
              q-icon(:name="symOutlinedSearch")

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
        span.hint.grow Each one ticked becomes a model with this one target.
        q-btn(v-close-popup label="Cancel")
        q-btn(
          type="submit"
          color="dark"
          :label="ticked.length ? `Import ${ticked.length}` : 'Import'"
          :disable="!ticked.length"
        )
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Screen } from 'quasar'
import { symOutlinedClose, symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { attempt } from '@/attempt'
import { short } from '@/format'
import { addModels, config, credentialOf, newModel, newTarget, type Model } from '@/stores/config'
import { upstreamModels, type Listed } from '@/stores/state'

// The credential to list first; the first one otherwise.
const props = defineProps<{ from?: string }>()
const emit = defineEmits<{ done: [] }>()

const credential = ref(props.from ?? config.credentials[0]?.id ?? ''),
  folder = ref(''),
  find = ref('')

const listed = ref<Listed[]>(),
  ticked = ref<string[]>([]),
  refusal = ref('')

const shown = computed(() => {
  const q = find.value.toLowerCase()
  return listed.value!.filter(l => l.id.toLowerCase().includes(q))
})

async function list() {
  listed.value = undefined
  ticked.value = []
  refusal.value = ''

  // An answer that comes after another credential was picked is not for this list.
  const asked = credential.value
  const name = credentialOf(asked)?.name ?? ''
  folder.value = name.toLowerCase().replace(/[^a-z0-9]+/g, '-')

  try {
    const models = await upstreamModels(asked)
    if (asked === credential.value) listed.value = models
  } catch (e) {
    if (asked === credential.value) refusal.value = (e as Error).message
  }
}

// A family of models, one for each level, is one model named without the level.
function idOf(upstream: string) {
  const name = upstream.replace('-{effort}', '').replace(/[\s*!]+/g, '-')
  const parts = folder.value.split('/').filter(Boolean)
  return [...parts, name].join('/')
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
  const levels = l.efforts ?? []

  const m = newModel()

  m.id = idOf(l.id)
  m.targets = [{ ...newTarget(), credential: credential.value, model: l.id }]
  m.efforts = Object.fromEntries(levels.map(e => [e, e]))

  m.meta.name = l.name ?? ''
  m.meta.kind = l.kind ?? ''
  m.meta.context = l.context ?? 0
  m.meta.maxOutput = l.maxOutput ?? 0
  m.meta.reasoning = levels.length > 0

  return m
}

async function store() {
  const models = listed.value!.filter(l => ticked.value.includes(l.id)).map(imported)
  const said = `${models.length} imported into ${folder.value || 'the top level'}`

  if (await attempt(() => addModels(models), said)) emit('done')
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
