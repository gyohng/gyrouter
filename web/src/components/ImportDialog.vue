<template lang="pug">
q-dialog(
  :model-value="true"
  :maximized="Screen.width <= 760"
  :no-backdrop-dismiss="ticked.length > 0"
  @before-hide="isGone = true"
  @hide="emit('done', from === credential ? refusal : '')"
)
  .dialog
    q-form(@submit="store")
      header
        h1 Import models
        q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

      .body(:style="{ '--row': `${ROW}px`, '--all': `${(listed?.length ?? 0) * ROW + 14}px` }")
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

        div(v-if="listed && peers.length")
          q-checkbox(v-model="isStandIn" dense @update:model-value="tickShared")
            | Stand in for {{ peers.map(c => c.name).join(', ') }}
          p.hint
            | Models that both have get this account as their next target.
            |
            template(v-if="isStandIn && missing.length") Not in its list, and left without it: {{ some(missing) }}.

        .note(v-if="refusal")
          q-icon(:name="symOutlinedBlock")
          span
            SaidText(:text="refusal")
            div(v-if="isRootless") Most servers have their API under /v1, which its base URL does not.
            div(v-if="refusal.includes('nothing is listening at host.docker.internal')")
              | If it is running, it may listen on 127.0.0.1 only, which a container on Linux cannot reach. For Ollama, set OLLAMA_HOST=0.0.0.0.
        .lane(v-else-if="!listed")
          q-spinner(size="18px")
          span.dim Asking the upstream what it has.

        template(v-else)
          p.hint(v-if="unlisted.length") 
            | Not in its list, though models here ask for it:
            template(v-for="([name, model], i) in unlisted.slice(0, 5)" :key="name")
              | {{ i ? ', ' : ' ' }}
              router-link(
                :to="{ path: '/models', query: { model, target: `${credential}/${name}` } }"
              ) {{ name }}
            | {{ unlisted.length > 5 ? ` and ${unlisted.length - 5} more` : '' }}
          .lane.search(ref="search")
            q-input.grow(
              v-model="find"
              :placeholder="`Find among ${listed.length}`"
              :autofocus="Screen.width > 760"
              outlined
              dense
              @update:model-value="narrow"
              @keydown.enter="tickFirst"
              @keydown.esc="clearFind"
            )
              template(#prepend)
                q-icon(:name="symOutlinedSearch")
            q-btn(
              v-if="!isAllHere"
              :label="isAll ? 'None' : `All ${fresh.length}`"
              :disable="!fresh.length"
              @click="tick"
            )

          .box.found.empty(v-if="find && !shown.length") Nothing by that name.
          q-virtual-scroll.box.found(
            v-else
            v-slot="{ item }"
            :items="shown"
            :virtual-scroll-item-size="ROW"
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
        .grow(v-if="ticked.length || chosen")
          q-btn.small(
            flat
            :label="chosen ? 'Show all' : `Show the ${ticked.length} ticked`"
            @click="lookOver"
          )
        span.hint.grow(v-else)
          template(v-if="isAllHere") All of them are here already.
          template(v-else-if="!refusal && !isStandIn") Each one ticked becomes a model with this one target.
        q-btn(v-close-popup label="Cancel")
        q-btn(v-if="waiting.length && (refusal || isAllHere)" label="Next account" @click="goOn")
        q-btn(
          v-if="isListless"
          color="dark"
          label="Name it by hand"
          :to="`/models?new=${credential}`"
        )
        q-btn(
          v-else-if="refusal && (!cure || isAstray(refusal) || isUnproxied(refusal))"
          :color="better || cure ? undefined : 'dark'"
          label="Try again"
          @click="list"
        )
        q-btn(v-if="better" color="dark" :label="better.label" @click="move(better.url)")
        q-btn(v-else-if="cure" v-close-popup color="dark" v-bind="cure")
        q-btn(
          v-if="!refusal"
          type="submit"
          color="dark"
          :label="ticked.length ? `Import ${ticked.length}` : 'Import'"
          :disable="!ticked.length"
          :loading="isBusy"
        )
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, useTemplateRef } from 'vue'
import { useRouter } from 'vue-router'
import { Screen } from 'quasar'
import {
  symOutlinedBlock,
  symOutlinedClose,
  symOutlinedSearch,
} from '@quasar/extras/material-symbols-outlined'
import SaidText from '@/components/SaidText.vue'
import { attempt } from '@/attempt'
import { undoably } from '@/erase'
import { exactFirst, fits } from '@/find'
import { count, short } from '@/format'
import { waiting, wanted } from '@/paste'
import {
  addModels,
  bare,
  clone,
  config,
  credentialName,
  credentialOf,
  credentialsByName,
  filed,
  folderFor,
  joinModels,
  newModel,
  newTarget,
  peersOf,
  save,
  some,
  usersOf,
} from '@/stores/config'
import { type Model, type Target } from '@/stores/config'
import {
  amends,
  describe,
  isAstray,
  isUnproxied,
  test,
  upstreamModels,
  type Listed,
} from '@/stores/state'

// The credential to list first; otherwise the newest that no model uses yet.
const props = defineProps<{ from?: string; near?: string | null }>()
const emit = defineEmits<{ done: [refusal: string]; imported: [folder: string] }>()

const HANDFUL = 6 // models, most often all wanted
const lane = useTemplateRef<HTMLElement>('search')

// The keyboard of a phone leaves room for little: what is found comes right under the head.
function narrow() {
  chosen.value = undefined
  if (Screen.width <= 760) lane.value!.scrollIntoView()
}

const ROW = Screen.width > 760 && !matchMedia('(pointer: coarse)').matches ? 28 : 36 // px, room for a thumb

const router = useRouter()

const unused = config.credentials.findLast(c => !usersOf(c.id).length)

const credential = ref(
    props.from ?? waiting.value.shift() ?? (unused ?? config.credentials[0])?.id ?? ''
  ),
  folder = ref(''),
  find = ref('')

const listed = ref<Listed[]>(),
  ticked = ref<string[]>([]),
  refusal = ref(''),
  chosen = ref<string[]>(), // the ticked ones to look over, listed until told otherwise
  isBusy = ref(false),
  isStandIn = ref(false)

const peers = computed(() => peersOf(credential.value)),
  cure = computed(() => amends(credential.value, refusal.value))

// What models here ask the others for, and this one does not list.
const missing = computed(() => {
  const theirs = config.models.flatMap(m => m.targets).filter(isTheirs)
  const names = new Set(theirs.map(t => t.model!))

  return [...names].filter(name => !listed.value!.some(l => bare(l.id) === bare(name)))
})

// Esc clears a search before it closes the dialog.
function clearFind(e: KeyboardEvent) {
  if (!find.value) return

  e.stopPropagation()
  find.value = ''
}

// What models here ask this one for, and it does not list: it may be gone, or go by another name.
// Each comes with the first model that asks for it.
const unlisted = computed(() => {
  const levels = (l: Listed) => (l.efforts ?? []).map(e => l.id.replace('{effort}', e)),
    known = new Set(listed.value!.flatMap(l => [l.id, ...levels(l)]).map(bare))

  const isOwn = (t: Target) => t.credential === credential.value && !!t.model && !t.parked,
    asked = new Map<string, string>()

  for (const m of config.models) {
    for (const { model } of m.targets.filter(isOwn)) {
      if (!known.has(bare(model!)) && !asked.has(model!)) asked.set(model!, m.id)
    }
  }

  return [...asked]
})

// What is shared with the account to stand in for comes first, and what is here already last.
const shown = computed(() => {
  const found = listed.value!.filter(l => chosen.value?.includes(l.id) ?? fits(l.id, find.value)),
    place = (l: Listed) => (shared(l.id).length ? 0 : has(l.id) ? 2 : 1),
    at = new Map(found.map(l => [l, place(l)]))

  return found.sort((a, b) => at.get(a)! - at.get(b)!)
})

const isAllHere = computed(() => !!listed.value?.length && listed.value.every(l => has(l.id)))

const fresh = computed(() => shown.value.filter(l => !has(l.id)).map(l => l.id))
const isAll = computed(
  () => fresh.value.length > 0 && fresh.value.every(id => ticked.value.includes(id))
)

let asked = 0 // how many times

async function list() {
  listed.value = undefined
  ticked.value = []
  chosen.value = undefined
  isStandIn.value = false
  refusal.value = ''

  // An answer that comes after another credential was picked is not for this list.
  const mine = ++asked
  folder.value = folderFor(credential.value, props.near)

  try {
    const models = await upstreamModels(credential.value)
    if (mine !== asked) return
    if (!models.length) throw new Error('It answered, but has no models yet.')

    listed.value = models
    const first = wanted.value
    wanted.value = ''

    if (standsIn()) return
    if (fresh.value.length === 1 || models.length <= HANDFUL) return tick()
    if (!fresh.value.includes(first)) return

    ticked.value = [first]
    lookOver()
  } catch (e) {
    if (mine === asked) refusal.value = (e as Error).message
  }
}

// A program that has no way to say what it offers.
const isListless = computed(() => refusal.value.includes('lists no models'))

// Nothing is found at a bare host, as https://llm.example.net.
const isRootless = computed(
  () =>
    /answered 404\b/.test(refusal.value) &&
    /^https?:\/\/[^/?]+\/?$/.test(credentialOf(credential.value)?.baseURL ?? '')
)

// The address it probably has.
const better = computed(() => {
  const url = credentialOf(credential.value)?.baseURL ?? ''
  if (isRootless.value) return { label: 'Add /v1', url: `${url.replace(/\/$/, '')}/v1` }

  const [, there] = / sends on to (https?:\S+)\/models: /.exec(refusal.value) ?? []
  if (there) return { label: 'Use that address', url: there }

  const isPlain = refusal.value.endsWith('does not speak https') && !isUnproxied(refusal.value)
  return isPlain ? { label: 'Use http', url: url.replace(/^https/, 'http') } : undefined
})

async function move(baseURL: string) {
  const moved = { ...clone(credentialOf(credential.value)!), baseURL }
  if (await attempt(() => save('credentials', moved))) await list()
}

// All of what the search shows, or none of it; what it hides stays as it was.
function tick() {
  const others = ticked.value.filter(id => !fresh.value.includes(id))
  ticked.value = isAll.value ? others : [...others, ...fresh.value]
}

function lookOver() {
  chosen.value = chosen.value ? undefined : [...ticked.value]
  find.value = ''
}

// Enter ticks the first found and makes way for the next search; with none it imports.
function tickFirst(e: KeyboardEvent) {
  if (!find.value) return

  e.preventDefault()
  const [first] = exactFirst(fresh.value, id => id, find.value)
  if (!first) return

  if (!ticked.value.includes(first)) ticked.value.push(first)
  find.value = ''
}

function isTheirs(t: Target) {
  return peers.value.some(c => c.id === t.credential)
}

// Another account at the same place may have the model here already, once or more, and a target
// set up for it in each.
function shared(upstream: string) {
  if (!isStandIn.value) return []

  return config.models.flatMap(m => {
    const target = m.targets.find(t => bare(t.model ?? '') === bare(upstream) && isTheirs(t))
    return target && !reaches(m, upstream) ? [{ id: m.id, target }] : []
  })
}

function tickShared() {
  const names = listed.value!.map(l => l.id).filter(id => !has(id))
  ticked.value = names.filter(id => shared(id).length)
}

// Another account at the same place, not used yet, is most often there to stand in.
function standsIn() {
  isStandIn.value = !usersOf(credential.value).length
  tickShared()

  return (isStandIn.value = ticked.value.length > 0)
}

function has(upstream: string) {
  return !shared(upstream).length && config.models.some(m => reaches(m, upstream))
}

function reaches({ targets }: Model, upstream: string) {
  return targets.some(
    t => t.credential === credential.value && bare(t.model ?? '') === bare(upstream)
  )
}

function about(l: Listed) {
  const into = shared(l.id).map(m => m.id)
  if (into.length) return `next in ${into.join(', ')}`

  const said = [l.kind, l.context && `${short(l.context)} context`, l.efforts?.join(' ')]
  return said.filter(Boolean).join(' · ')
}

function imported(l: Listed): Model[] {
  const own = { credential: credential.value, model: l.id, parked: false }

  const there = shared(l.id)
  if (there.length) {
    return there.map(({ id, target }) => ({
      ...newModel(),
      id,
      targets: [{ ...clone(target), ...own }],
    }))
  }

  const m = newModel()
  m.id = filed(folder.value, l.id)
  m.targets = [{ ...newTarget(), ...own }]
  describe(m, l)

  return [m]
}

// Only what the other account has is joined: a name taken by any other model is refused.
async function add(models: Model[]) {
  const own = ticked.value.filter(id => !shared(id).length).map(id => filed(folder.value, id)),
    taken = own.find(id => config.models.some(m => m.id === id))

  if (taken) throw new Error(`There is a ${taken} already: pick another folder`)
  return (own.length < ticked.value.length ? joinModels : addModels)(models)
}

// Many a vendor lists its models to anyone. A hello tells at once whether the key is any good, and
// its health says so wherever the account is shown.
function greet(models: Model[]) {
  const { id, key } = credentialOf(credential.value)!,
    talker = models.find(m => ['', 'chat'].includes(m.meta.kind ?? ''))
  if (!key || !talker) return

  test({ credential: id, upstream: talker.targets[0]!.model! }).catch(() => {})
}

// Whoever closed the dialog and went on is not called back.
const isGone = ref(false)
onUnmounted(() => {
  isGone.value = true
  waiting.value = []
})

function goOn() {
  credential.value = waiting.value.shift()!
  void list()
}

const isFirst = !config.models.length // as it opened

async function store() {
  const models = listed.value!.filter(l => ticked.value.includes(l.id)).flatMap(imported)
  const into = filed(folder.value, '')
  const said = isStandIn.value
    ? `${count(models.length, 'model')} can use ${credentialName(credential.value)}`
    : `${count(models.length, 'model')} imported${into && ` into ${into}`}`

  const isNew = !usersOf(credential.value).length

  isBusy.value = true
  const isStored = await undoably(() => add(models), said, 'The models are as they were')
  isBusy.value = false
  if (!isStored) return
  if (isNew) greet(models)

  if (waiting.value.length) return goOn()

  const setup = { path: '/', query: { client: null } } // with the snippet to paste
  if (isFirst && !isGone.value) void router.push(setup)
  else if (!isStandIn.value) emit('imported', into)
  emit('done', '')
}

void list()
</script>

<style lang="sass" scoped>
.found
  height: clamp(224px, var(--all), 90vh - 400px)
  padding: 6px 10px

  .q-checkbox
    display: flex
    height: var(--row)

  .hint
    margin-left: 10px

// there the dialog is the whole screen, and the list takes what is left of it
@media (max-width: 760px)
  .dialog, .dialog > form, .dialog > form > .body
    display: flex
    flex-direction: column

  .dialog > form, .dialog > form > .body
    flex: 1

  .found
    flex: 1 0 308px

  .search
    scroll-margin-top: 68px // clear of the head
</style>
