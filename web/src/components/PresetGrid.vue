<template lang="pug">
//- no-refocus: the form it opens takes the focus; left without one, the button that opened this
q-dialog(:model-value="true" :maximized="Screen.width <= 760" no-refocus @hide="leave")
  .dialog.wide
    header
      h1 New credential
      q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

    template(v-if="several.length")
      .body
        p New in what was pasted: {{ count(several.length, 'account') }}.
        .keys.box
          .lane(v-for="(s, i) in several" :key="i")
            b.grow(v-if="s.preset && !s.isAsked") {{ s.baseURL ? hostOf(s.baseURL) : s.preset.name }}
            .grow(v-else)
              q-select(
                v-model="s.preset"
                :options="KEYED"
                option-label="name"
                :display-value="s.preset?.name ?? 'Whose is it?'"
                aria-label="Whose key it is"
                options-dense
                outlined
                dense
              )
            span.mono.dim {{ masked(s.key) }}

        p.hint(v-if="ours.length < several.length") Several vendors' keys begin like that. One left unanswered is not added.

      footer
        q-space
        q-btn(label="Back" @click="several = []")
        q-btn(
          color="dark"
          autofocus
          :label="`Add ${ours.length || ''}`"
          :disable="!ours.length"
          :loading="isBusy"
          @click="addAll"
        )

    .body(v-else)
      q-input(
        v-model="find"
        placeholder="Find, or paste a key, URL, curl command or .env"
        outlined
        dense
        autofocus
        @keydown.enter.prevent="enter"
        @paste="paste"
      )
        template(#prepend)
          q-icon(:name="symOutlinedSearch")

      p(v-if="key") Whose key is it? The form opens with it filled in.

      button.preset(v-if="typed" type="button" @click="enter")
        b {{ typed.name }}
        span {{ typed.baseURL }}

      template(v-else)
        p(v-if="isUnknown") No preset by that name. Any endpoint will do, by its URL.

        .field.loose(v-for="g in shown" :key="g.title")
          h2 {{ g.title }}
          .presets
            button.preset(v-for="p in g.presets" :key="p.name" type="button" @click="pick(p)")
              b {{ p.name }}
              span {{ p.says }}
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Notify, Screen } from 'quasar'
import { symOutlinedClose, symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { attempt } from '@/attempt'
import { fits } from '@/find'
import { count, masked } from '@/format'
import { pasted, waiting, wanted } from '@/paste'
import {
  canRun,
  fresh,
  fromURL,
  groups,
  hostOf,
  isHost,
  isKey,
  keyOf,
  keysIn,
  madeOf,
  modelIn,
  ownerOf,
  TOKEN,
  type Found,
  type Preset,
} from '@/presets'
import { config, save, type Credential } from '@/stores/config'

const emit = defineEmits<{ pick: [Credential]; done: [] }>()

const opener = document.activeElement

function leave() {
  if (opener instanceof HTMLElement) opener.focus()
  emit('done')
}

const find = ref(''),
  key = ref(''), // pasted, and not known by its looks
  several = ref<(Found & { isAsked: boolean })[]>([]), // pasted together, and not here yet
  isBusy = ref(false)

const router = useRouter()

const typed = computed(() => pointedAt(find.value.trim()))

const byName = (p: Preset) => p.name,
  byAnything = (p: Preset, group: string) => [group, p.name, p.also, p.says, p.command].join(' ')

function search(words: string, by: (p: Preset, group: string) => string) {
  const some = groups.map(g => ({
    title: g.title,
    presets: g.presets.filter(
      p => canRun(p) && fits(by(p, g.title), words) && (!key.value || takesKey(p))
    ),
  }))

  return some.filter(g => g.presets.length)
}

// A name goes first: "claude" is Claude Code, and "gpt" is whatever serves it.
const found = computed(() => {
  const words = find.value.trim(),
    some = search(words, byName)

  return some.length ? some : search(words, byAnything)
})

const isUnknown = computed(() => !found.value.length)

// What is no preset's name may still be one of the last group's: a custom one.
const shown = computed(() => (isUnknown.value ? search('', byName).slice(-1) : found.value))

// A bare host is an address too, where it is no preset's name.
function pointedAt(text: string) {
  const isNamed = !isHost(text) || search(text, byAnything).length > 0

  return fromURL(text) ?? (isNamed ? undefined : fromURL(`https://${text}`))
}

// Enter takes what is typed as if it were pasted, or else the first that is left: "deep",
// Enter, and the form is open.
function enter() {
  if (!take(find.value.trim())) pick(shown.value[0]!.presets[0]!)
}

function pick(p: Preset) {
  const isToken = !takesKey(p) && p.keys?.test(key.value) // made by the CLI, for the CLI
  emit('pick', {
    ...fresh(p),
    key: takesKey(p) ? key.value : '',
    ...(isToken && { env: `${TOKEN}=${key.value}` }),
  })
}

function takesKey(p: Preset) {
  return !!p.apis && !p.oauth
}

function paste(e: ClipboardEvent) {
  if (take(e.clipboardData?.getData('text').trim() ?? '')) e.preventDefault()
}

// take makes use of a URL or a key, and tells whether the text was one.
function take(text: string) {
  const keys = keysIn(text)
  if (keys.length > 1) {
    const news = keys.filter(k => !config.credentials.some(c => c.key === k.key))
    several.value = news.map(k => ({ ...k, isAsked: !k.preset }))
    if (!several.value.length) Notify.create('Each of these keys is here already')
    return true
  }

  const pointed = pointedAt(text)
  if (pointed) {
    wanted.value = modelIn(text)
    emit('pick', { ...pointed, key: pointed.key || key.value })
    return true
  }

  const [named] = keys,
    said = named?.key ?? keyOf(text)
  if (!isKey(said)) return false

  find.value = ''
  key.value = said

  const owner = named?.preset ?? ownerOf(said)
  if (owner) pick(owner)

  return true
}

const KEYED = groups[0]!.presets.filter(takesKey)

const ours = computed(() => several.value.filter(s => s.preset))

// Each goes on to have its models imported, one account after another.
async function addAll() {
  isBusy.value = true

  const isDone = await attempt(async () => {
    for (const s of ours.value) {
      waiting.value.push(await save('credentials', madeOf(s)))
      several.value = several.value.filter(other => other !== s)
    }
  })

  isBusy.value = false
  if (isDone) await router.push('/models?import')
}

onMounted(() => {
  if (!take(pasted.value)) find.value = pasted.value
  pasted.value = ''
})
</script>

<style lang="sass" scoped>
.presets
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr))
  gap: 8px

.keys
  display: grid
  gap: 8px
  padding: 12px 16px

.preset
  display: grid
  gap: 2px
  padding: 8px 10px
  border: 1px solid var(--line)
  border-radius: var(--radius)
  background: var(--white)
  text-align: left
  cursor: pointer

  &:hover
    border-color: var(--ink-4)

  span
    font-size: 12px
    line-height: 16px
    color: var(--ink-3)
</style>
