<template lang="pug">
q-page.page
  PageBar(title="Models" :open="editing?.id")
    span.dim.ellipsis.gt-xs {{ summary }}

  .empty(v-if="!config.models.length && !editing")
    span A model is a name clients ask for, and the credentials that answer for it.
    .lane(v-if="config.credentials.length")
      q-btn(
        color="dark"
        :icon="symOutlinedDownload"
        label="Import from a credential"
        @click="bringIn"
      )
      q-btn(:icon="symOutlinedAdd" label="New model" @click="start(newModel())")
    q-btn(v-else color="dark" label="Add a credential" to="/credentials?new")

  .split.picks(v-else :class="{ editing }")
    section.pane.folders(aria-label="Folders")
      header.head
        h2 Folders
        template(v-if="folder")
          q-btn.icon.small.push(
            flat
            :icon="symOutlinedEdit"
            :title="`Rename ${folder}`"
            aria-label="Rename the folder"
            @click="rename(folder)"
          )
          q-btn.icon.small(
            flat
            text-color="negative"
            :icon="symOutlinedDelete"
            :title="`Delete ${folder}`"
            aria-label="Delete the folder"
            @click="dropFolder(folder)"
          )
      nav.tree(v-walk aria-label="Folders")
        a(:aria-current="folder === null || undefined" @click="folder = null")
          i.st
          | All models
          span.count {{ config.models.length }}
        a(
          v-for="f in folders"
          :key="f.path"
          :aria-current="folder === f.path || undefined"
          @click="openFolder(f.path)"
        )
          i.st(:class="f.health")
          span.ellipsis(:title="f.path") {{ f.path || 'Top level' }}
          span.count {{ f.count }}

    section.pane.list(
      :class="{ ruled: hasPolicies, picking: picked.length }"
      aria-label="Models"
      @keydown.esc="isFinding ? showChosen() : (ticked = [])"
    )
      header.head(v-if="picked.length && !isFinding")
        .grow
          q-btn(
            v-if="chosen.length > picked.length"
            :label="`${picked.length} of ${chosen.length}`"
            :title="`${chosen.length} are selected. Show them all`"
            @click="showChosen"
          )
          b.text-no-wrap(v-else)
            | {{ picked.length }}
            |
            span.said selected
        q-btn(label="Targets")
          q-menu
            q-list(dense)
              q-item(
                v-if="picked.length > 1"
                v-close-popup
                clickable
                title="One new model that tries these in turn, in the order they were ticked"
                @click="combine"
              )
                q-item-section Combine into one model
              q-item(clickable)
                q-item-section Add a target…
                FindMenu(
                  :choices="others"
                  placeholder="Find a model"
                  anchor="top start"
                  @pick="addTarget($event.name)"
                )
              q-item(v-if="config.policies.length > 1" clickable)
                q-item-section Policy…
                q-menu(anchor="top start" auto-close)
                  q-list(dense)
                    q-item(v-for="p in config.policies" :key="p.id" clickable @click="follow(p)")
                      q-item-section {{ p.name }}
              q-item(
                v-close-popup
                clickable
                title="Clients can ask for a hidden model, but are not told of it"
                @click="hide(!areHidden)"
              )
                q-item-section {{ areHidden ? 'Show again' : 'Hide' }}
        q-btn(label="Move")
          q-menu(auto-close)
            q-list(dense)
              q-item(
                v-for="f in folders.filter(f => picked.some(id => folderOf(id) !== f.path))"
                :key="f.path"
                clickable
                @click="move(f.path)"
              )
                q-item-section {{ f.path || 'Top level' }}
              q-item(clickable @click="moveToNew")
                q-item-section New folder…
        q-btn.icon(
          flat
          :icon="symOutlinedTravelExplore"
          :loading="isLearning"
          :title="`Discover: ${LEARN}`"
          aria-label="Discover"
          @click="learn(picked)"
        )
        q-btn.icon(
          flat
          :icon="symOutlinedSearch"
          title="Find more to select"
          aria-label="Find more to select"
          @click="findMore"
        )
        q-btn.icon(
          flat
          text-color="negative"
          :icon="symOutlinedDelete"
          title="Delete"
          aria-label="Delete"
          @click="drop(picked, count(picked.length, 'model'))"
        )
        q-btn.icon(
          flat
          :icon="symOutlinedClose"
          title="Select none"
          aria-label="Select none"
          @click="ticked = []"
        )
      header.head(v-else)
        q-input.grow(
          ref="field"
          v-model="find"
          :placeholder="Screen.width < 480 ? 'Find' : 'Find a model'"
          aria-label="Find a model"
          outlined
          dense
          @focus="isFinding = chosen.length > 0"
          @keydown.enter="pickFirst"
          @keydown.esc="stopFinding"
        )
          template(#prepend)
            q-icon(:name="symOutlinedSearch")
        q-btn(
          v-if="chosen.length"
          :label="`${chosen.length} selected`"
          title="Show them"
          @click="showChosen"
        )
        q-btn.all(
          v-if="shown.length && !chosen.length"
          :icon="symOutlinedTravelExplore"
          label="Discover all"
          :loading="isLearning"
          :title="`Discover all: ${LEARN}`"
          aria-label="Discover all"
          @click="learn(shown.map(m => m.id))"
        )
        q-btn(v-if="!chosen.length" :icon="symOutlinedDownload" label="Import" @click="bringIn")
        q-btn(
          v-if="!chosen.length"
          :icon="symOutlinedAdd"
          :label="Screen.width < 480 ? 'New' : 'New model'"
          aria-label="New model"
          @click="start(newModel())"
        )

      //- Where there is no room for the tree, its folders are a menu.
      .lane.filed(v-if="folder !== null || folders.some(f => f.path)")
        button.chip.big(type="button" :class="folder === null ? 'off' : 'on'")
          span.ellipsis {{ folder === null ? 'All folders' : folder || 'Top level' }}
          q-icon(:name="symOutlinedKeyboardArrowDown" size="14px")
          q-menu(auto-close)
            q-list(dense)
              q-item(clickable :active="folder === null" @click="folder = null")
                q-item-section All folders
              q-item(
                v-for="f in folders"
                :key="f.path"
                clickable
                :active="folder === f.path"
                @click="openFolder(f.path)"
              )
                q-item-section(side)
                  i.st(:class="f.health")
                q-item-section {{ f.path || 'Top level' }}
                q-item-section.dim(side) {{ f.count }}
        template(v-if="folder")
          q-btn.icon.small(
            flat
            :icon="symOutlinedEdit"
            :title="`Rename ${folder}`"
            aria-label="Rename the folder"
            @click="rename(folder)"
          )
          q-btn.icon.small(
            flat
            text-color="negative"
            :icon="symOutlinedDelete"
            :title="`Delete ${folder}`"
            aria-label="Delete the folder"
            @click="dropFolder(folder)"
          )

      table.grid.dense.pick
        thead
          tr
            SortHead(v-model="order" name="" title="Model")
              span.tick(title="Select all" @click="tickAll")
                q-checkbox(
                  :model-value="picked.length ? isAllPicked || null : false"
                  @update:model-value="tickAll"
                  aria-label="Select all"
                  dense
                  size="30px"
                )
            th(scope="col" style="width: 68px") Targets
            th(v-if="hasPolicies" scope="col" style="width: 17%") Policy
            SortHead.gt-xs.context(v-model="order" name="Context" style="width: 78px")
            SortHead.gt-xs.price(
              v-model="order"
              name="$ per 1M"
              title="In / out, per million tokens. Sorted by the two together."
              style="width: 124px"
            )
        tbody(v-walk)
          tr(
            v-for="m in shown"
            :key="m.id"
            :class="{ sel: m.id === editing?.id }"
            @mousedown.shift.prevent
            @click="$event.shiftKey || $event.metaKey || $event.ctrlKey ? gather(m.id, $event.shiftKey) : select(m.id)"
            @keydown.space.self.prevent="tick(m.id, $event.shiftKey)"
          )
            td
              span.tick(@click.stop="tick(m.id, $event.shiftKey)")
                q-checkbox(
                  :model-value="picked.includes(m.id)"
                  @update:model-value="tick(m.id)"
                  :aria-label="`Select ${m.id}`"
                  tabindex="-1"
                  dense
                  size="30px"
                )
              .lane
                ModelName(:id="m.id" :title="m.id")
                span.chip(v-if="m.targets.some(t => t.use)") combo
                span.chip(v-else-if="(config.kinds[m.id] ?? 'chat') !== 'chat'") {{ config.kinds[m.id] }}
                span.chip(v-if="m.hidden") hidden
            td
              span.dots
                i.st(
                  v-for="(t, i) in m.targets"
                  :key="i"
                  :class="targetHealth(t).state"
                  role="img"
                  :title="targetHealth(t).text"
                  :aria-label="targetHealth(t).text"
                )
            td(v-if="hasPolicies") {{ policyOf(m).name }}
            td.r.gt-xs.context {{ short(told(m).context) }}
            td.r.gt-xs.price {{ priced(m) }}
      .empty(v-if="find && !shown.length")
        | Nothing by that name{{ folder ? ` in ${folder}` : '' }}.
        q-btn(v-if="named.length" label="Look in all folders" @click="folder = null")

    section.pane(aria-label="Model editor")
      q-btn.icon.back(
        flat
        :icon="symOutlinedArrowBack"
        aria-label="Back to the models"
        @click="select()"
      )
      ModelForm(
        v-if="editing"
        :key="key"
        :item="editing"
        :folder="folder ?? ''"
        :credential="source"
        @save="keep"
        @copy="start"
      )

  ImportDialog(
    v-if="isImporting"
    :from="isBrought && hasUnused ? undefined : source"
    :near="folder"
    @done="isImporting = false"
    @imported="showFolder"
  )
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Notify, Screen, type QInput } from 'quasar'
import {
  symOutlinedAdd,
  symOutlinedArrowBack,
  symOutlinedClose,
  symOutlinedDelete,
  symOutlinedDownload,
  symOutlinedEdit,
  symOutlinedKeyboardArrowDown,
  symOutlinedSearch,
  symOutlinedTravelExplore,
} from '@quasar/extras/material-symbols-outlined'
import FindMenu from '@/components/FindMenu.vue'
import ImportDialog from '@/components/ImportDialog.vue'
import ModelForm from '@/components/ModelForm.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import SortHead from '@/components/SortHead.vue'
import { asked, attempt } from '@/attempt'
import { erase, tell, undoably, type Back } from '@/erase'
import { fits } from '@/find'
import { count, price, short } from '@/format'
import { arranged } from '@/order'
import { folder, modelFind as find, modelOrder as order } from '@/selection'
import { useAsked, useSelection } from '@/selection'
import { lastAsked } from '@/stores/analytics'
import {
  alias,
  aliases,
  assign,
  byName,
  clone,
  config,
  credentialOf,
  DEFAULT_POLICY,
  discover,
  folderOf,
  joinModels,
  modelOf,
  modelsByName,
  moveModels,
  newModel,
  newTarget,
  policyOf,
  removeModels,
  renameFolder,
  saveModel,
  some,
  told,
  tollOf,
  usersOf,
  type Model,
  type Policy,
  type Target,
} from '@/stores/config'
import { folderHealth, modelHealth, targetHealth } from '@/stores/state'
import { offerSwap } from '@/swap'
import { discard, isHeld, mayLeave, store, unsaved } from '@/unsaved'
import { vWalk } from '@/walk'

const route = useRoute(),
  router = useRouter()

// Those of the folder come first, for the first to be open beside it.
const isInOpen = (id: string) => folder.value === null || isIn(folder.value, id)
const outward = computed(() => {
  const isOut = (m: Model) => Number(!isInOpen(m.id))
  return modelsByName.value.toSorted((a, b) => isOut(a) - isOut(b))
})

const { editing, key, select, start } = useSelection(
  () => outward.value,
  'model',
  undefined,
  isInOpen
)

// ?new names the credential to ask, where one that lists no models sends here.
useAsked(credential => {
  const targets = credential ? [{ ...newTarget(), credential }] : []
  void start({ ...newModel(), targets })
})

// ?named, as a request for a model that is not here has it, starts one by that name.
useAsked(id => void (modelOf(id) ? select(id) : start({ ...newModel(), id })), 'named')

const isImporting = ref(false),
  isLearning = ref(false)

const LEARN = 'fill in what is missing: context, prices, efforts and the rest'

useAsked(bringIn, 'import')

// There has to be an account to ask for its models.
function bringIn() {
  if (config.credentials.length) isImporting.value = true
  else void router.push('/credentials?new')
}

const folders = computed(() => {
  const paths = [...new Set(config.models.map(m => folderOf(m.id)))].sort(byName)
  if (paths[0] === '') paths.push(paths.shift()!) // the top level goes last

  return paths.map(path => {
    const inside = config.models.filter(m => isIn(path, m.id))
    return { path, count: inside.length, health: folderHealth(inside) }
  })
})

// A model is found by the name of an account that serves it, too, when all that is typed is in it.
const named = computed(() => {
  const isBy = (t: Target) => fits(credentialOf(t.credential)?.name ?? '', find.value)
  const isNamed = (m: Model) => fits(`${m.id} ${aliases(m)}`, find.value)

  return modelsByName.value.filter(m => isNamed(m) || m.targets.some(isBy))
})

function figure(m: Model, column: string) {
  const { context, price } = told(m)
  return column === 'Context' ? context : price.input + price.output
}

// One whose figure is not known is neither the least nor the most: it comes last.
const shown = computed(() => {
  const f = folder.value,
    list = f === null ? named.value : named.value.filter(m => isIn(f, m.id)),
    sorted = arranged(list, order.value, m => m.id, figure)

  const isKnown = (m: Model) => !order.value.by || figure(m, order.value.by) > 0
  return [...sorted.filter(isKnown), ...sorted.filter(m => !isKnown(m))]
})

// What is ticked and in the list: a model that a search hides is left alone.
const ticked = ref<string[]>([])
const picked = computed(() => shown.value.map(m => m.id).filter(id => ticked.value.includes(id)))
const isAllPicked = computed(() => picked.value.length === shown.value.length)

// All that are ticked, in sight or not. With some, a search is for more of them.
const chosen = computed(() => ticked.value.filter(id => modelOf(id))),
  isFinding = ref(false),
  field = useTemplateRef<QInput>('field')

watch(chosen, ids => {
  if (!ids.length) isFinding.value = false
})

async function findMore() {
  isFinding.value = true
  await nextTick()
  field.value!.focus()
}

function showChosen() {
  find.value = ''
  isFinding.value = false
  if (picked.value.length < chosen.value.length) folder.value = null
}

function stopFinding(e: KeyboardEvent) {
  if (!chosen.value.length) return

  e.stopPropagation() // or the list would untick them
  showChosen()
}

let last = '' // the one ticked before this, where a stretch begins

// The last of a folder's models takes it along.
watch(
  folders,
  list => {
    if (!list.some(f => f.path === folder.value)) folder.value = null
  },
  { immediate: true }
)

// A model come to from elsewhere is not to be missing from the list.
watch(
  () => route.query.model,
  id => {
    if (id && folder.value !== null && !isIn(folder.value, String(id))) folder.value = null

    const come = modelOf(String(id ?? ''))
    if (come && !named.value.includes(come)) find.value = ''
  },
  { immediate: true }
)

// The policy is worth a column once some model has one of its own.
const hasPolicies = computed(() => config.models.some(m => m.policy))

const summary = computed(() => {
  const combos = config.models.filter(m => m.targets.some(t => t.use)).length
  const said = [count(config.models.length, 'model'), combos && count(combos, 'combo')]

  return [...said, count(config.credentials.length, 'credential')].filter(Boolean).join(' · ')
})

// The one account all models of the open folder are from, where there is one.
const source = computed(() => {
  const path = folder.value
  if (path === null) return

  const inside = config.models.filter(m => isIn(path, m.id)),
    from = new Set(inside.flatMap(m => m.targets.map(t => t.credential)))
  return (from.size === 1 && [...from][0]) || undefined
})

// After an import the page opened its folder by itself: the next is from an account not used yet.
const isBrought = ref(false),
  hasUnused = computed(() => config.credentials.some(c => !usersOf(c.id).length))

// A folder holds what is filed under it, however deep; the top level, only what has no folder.
function isIn(path: string, id: string) {
  return folderOf(id) === path || (path !== '' && id.startsWith(`${path}/`))
}

// A model from elsewhere makes way for the folder's first, unless it is being edited.
function openFolder(path: string) {
  folder.value = path
  isBrought.value = false

  const open = modelOf(editing.value?.id)
  if (open && !isIn(path, open.id) && !unsaved.value) void select()
}

// What was imported is shown, whatever the list was cut to. Into the top level, it may have come
// with folders of its own.
function showFolder(path: string) {
  find.value = ''
  if (path && folders.value.some(f => f.path === path)) {
    openFolder(path)
    isBrought.value = true
  } else {
    folder.value = null
    find.value = path && `${path}/` // it holds only folders, and is not among them
  }
}

async function keep(form: Model, isTried: boolean) {
  const { id } = form,
    was = modelOf(editing.value?.id)?.id ?? '',
    before = clone(editing.value!)

  if (!(await store(form, was, m => saveModel(m, was), `${id} saved`))) return

  if (was) offerSwap(before, modelOf(id)!)
  if (was && was !== id) void offerName(was, id)
  await select(id)
  if (isTried && !unsaved.value) await router.replace({ query: { model: id, test: null } })
}

// Clients that ask for a renamed model by the name it had are refused.
let offered = { was: '', id: '' } // follows the model through a further rename
let withdraw = () => {}

async function offerName(was: string, id: string) {
  if (offered.id === was) offered.id = id
  if (offered.id === offered.was) withdraw()

  const asked = await lastAsked('models', [was])
  if (!asked) return

  const offer = (offered = { was, id })
  const handler = () => {
    const done = `${was} is ${offer.id} by another name`
    void undoably(() => alias(was, offer.id), done, `${was} is gone again`)
  }

  withdraw = Notify.create({
    message: `Clients that ask for ${was} are refused now.${asked}`,
    timeout: 15_000,
    multiLine: true,
    actions: [
      { label: `Keep ${was} too`, color: 'white', handler },
      { label: 'Close', color: 'white' },
    ],
  }) as () => void
}

// Enter opens the first found; while some are ticked it ticks it, and makes way for the next search.
function pickFirst() {
  const [first] = shown.value
  if (!first) return
  if (!chosen.value.length) return void select(first.id)
  if (!find.value) return

  if (!ticked.value.includes(first.id)) tick(first.id)
  find.value = ''
}

// With Shift, all from the one ticked last to this one.
function tick(id: string, isStretch = false) {
  const ids = shown.value.map(m => m.id),
    [from, to] = [ids.indexOf(last), ids.indexOf(id)].sort((a, b) => a - b) as [number, number]
  last = id

  if (isStretch && from >= 0) {
    ticked.value = [...new Set([...ticked.value, ...ids.slice(from, to + 1)])]
  } else if (ticked.value.includes(id)) ticked.value = ticked.value.filter(t => t !== id)
  else ticked.value = [...ticked.value, id]
}

// A click with a key held adds to the model that is open, as to one picked in any list. The
// first of the list opens by itself, and is not picked by that.
function gather(id: string, isStretch: boolean) {
  const open = shown.value.find(m => m.id === route.query.model)?.id
  if (open && open !== id && !chosen.value.length) ticked.value = [(last = open)]

  tick(id, isStretch)
}

// All that the list shows, or none of it; what a search hides stays as it was.
function tickAll() {
  const ids = shown.value.map(m => m.id),
    others = ticked.value.filter(id => !ids.includes(id))
  ticked.value = isAllPicked.value ? others : [...others, ...ids]
}

// What was acted on is let go of; what is ticked elsewhere stays so.
function untick(ids: string[]) {
  ticked.value = ticked.value.filter(id => !ids.includes(id))
}

async function combine() {
  const ids = ticked.value.filter(id => picked.value.includes(id)),
    targets = ids.map(use => ({ ...newTarget(), use }))

  if (await start({ ...newModel(), targets })) untick(ids)
}

const others = computed(() =>
  modelsByName.value
    .filter(m => !picked.value.includes(m.id))
    .map(m => ({ name: m.id, state: modelHealth(m).state }))
)

// addTarget gives the ticked models one more, after their own.
async function addTarget(use: string) {
  const lacks = (id: string) => !modelOf(id)!.targets.some(t => t.use === use),
    asked = picked.value,
    ids = asked.filter(lacks)
  if (!ids.length) return Notify.create({ message: `They have ${use} already` })
  if (ids.includes(editing.value?.id ?? '') && !(await mayLeave())) return

  const models = ids.map(id => ({ ...newModel(), id, targets: [{ ...newTarget(), use }] })),
    done = `${use} added to ${count(ids.length, 'model')}`
  if (await undoably(() => joinModels(models), done, 'It is as it was')) untick(asked)
}

async function held<T>(action: () => Promise<T>) {
  isHeld.value = true

  try {
    return await action()
  } finally {
    isHeld.value = false
  }
}

type Renamed = (id: string) => string

// The model that is open stays open under its new name, and under the old one again.
async function refile(send: () => Promise<Back>, done: string, renamed: Renamed) {
  const ids = config.models.map(m => m.id),
    open = editing.value?.id ?? '',
    from = folder.value

  const before = (id: string) => ids.find(was => renamed(was) === id) ?? id

  const sent = async () => {
    const back = await held(send)

    return async () => {
      const now = (route.path === '/models' && editing.value?.id) || ''
      if (now && !(await mayLeave())) throw new Error('It was left as it is')

      await held(back)
      folder.value = from
      if (now) await reopen(now, before)
    }
  }

  const isDone = await undoably(sent, done, 'It is as it was')
  if (isDone) await reopen(open, renamed)
  return isDone
}

// One may have gone to another model since, or to another page, which is then left alone.
async function reopen(open: string, renamed: Renamed) {
  if (route.path !== '/models') return

  const id = renamed(String(route.query.model ?? open))
  discard() // its targets may have new names
  if (id) await select(id)
}

async function rename(path: string) {
  if (isHeld.value || !(await mayLeave())) return

  const ask = `Rename ${path}, a part of the names clients ask for`

  // One that is refused is there to be put right.
  for (let said = path; ;) {
    const to = await asked(ask, said, 'Rename')
    if (!to || to === path) return

    const renamed = (id: string) => (isIn(path, id) ? to + id.slice(path.length) : id)
    const send = () => renameFolder(path, to)
    if (await refile(send, `${path} is ${to} now`, renamed)) {
      folder.value = to
      return
    }

    said = to
  }
}

// move answers whether it did.
async function move(to: string) {
  if (isHeld.value || !(await mayLeave())) return false

  const ids = picked.value,
    filed = (id: string) => (to && `${to}/`) + id.slice(id.lastIndexOf('/') + 1)

  const names = ids.length === 1 ? filed(ids[0]!) : to ? `${to}/…` : 'them with no folder',
    done = `${count(ids.length, 'model')} moved: clients ask for ${names} now`

  const renamed = (id: string) => (ids.includes(id) ? filed(id) : id)
  if (!(await refile(() => moveModels(ids, to), done, renamed))) return false

  untick(ids)
  return true
}

async function moveToNew() {
  if (isHeld.value || !(await mayLeave())) return

  const ask = 'Move to a new folder, a part of the name clients ask for'
  let to = await asked(ask, '', 'Move')
  while (to && !(await move(to))) to = await asked(ask, to, 'Move')
}

async function follow(policy: Policy) {
  const ids = picked.value,
    done = `${count(ids.length, 'model')} on ${policy.name}`

  const id = policy.id === DEFAULT_POLICY ? '' : policy.id
  if (await undoably(() => assign(ids, { policy: id }), done, 'It is as it was')) untick(ids)
}

const areHidden = computed(() => picked.value.every(id => modelOf(id)!.hidden))

async function hide(hidden: boolean) {
  const ids = picked.value,
    done = `${count(ids.length, 'model')} ${hidden ? 'hidden' : 'shown again'}`

  if (await undoably(() => assign(ids, { hidden }), done, 'It is as it was')) untick(ids)
}

async function learn(ids: string[]) {
  isLearning.value = true
  await attempt(async () => {
    const { filled, unknown, refusal, back } = await discover(ids)

    const gained = filled.length ? `${count(filled.length, 'model')} filled in` : 'Nothing new',
      missed = unknown.length ? `. Nothing is known of ${some(unknown)}` : '',
      message = gained + missed + (refusal ? `. ${refusal}` : '')

    // It takes a while to look them over.
    if (back) tell(message, 'It is as it was', back, 60_000)
    else Notify.create({ message, timeout: 10_000 })
    untick(ids)
  })
  isLearning.value = false
}

function dropFolder(path: string) {
  const inside = config.models.map(m => m.id).filter(id => isIn(path, id))
  return drop(inside, `${path} and its ${count(inside.length, 'model')}`)
}

async function drop(ids: string[], what: string) {
  const toll = async () =>
    ` That is ${some(ids)}.${await lastAsked('models', ids)}${tollOf('', ids)}`

  if (await erase(what, () => removeModels(ids), toll)) untick(ids)
}

function priced(m: Model) {
  const { input, output } = told(m).price
  return input || output ? `${price(input)} / ${price(output)}` : '–'
}
</script>

<style lang="sass" scoped>
.page
  --width: 1440px

.split
  grid-template-columns: 184px minmax(400px, 1fr) minmax(0, 640px)

// beside the tick, which stands in the margin
td .lane
  display: inline-flex
  max-width: 100%
  vertical-align: middle

  .chip
    flex: none

// In the margin, and out of sight until it is pointed at or there is no pointer.
.tick
  display: inline-grid
  align-items: center
  width: 18px
  height: 24px
  margin: -6px 0 -6px -18px // the line is no taller for it
  vertical-align: middle
  opacity: 0
  cursor: pointer

  .q-checkbox
    pointer-events: none

tr:hover .tick, .tick:focus-within, .picking .tick
  opacity: 1

// on a phone, clear of the edge that the navigation is swiped in from
@media (hover: none), (max-width: 760px)
  .list
    th:first-child, td:first-child
      padding-left: 40px

  .tick
    justify-items: center
    width: 40px
    height: 36px
    margin: -12px 0 -12px -40px
    opacity: 1

// a figure cut short says nothing: its column goes first
.list
  container-type: inline-size

// with no room for the words, the glyph
@container (max-width: 520px)
  .all
    width: 32px
    min-width: 0
    padding: 0

    :deep(.block)
      display: none !important // Quasar's own is

    :deep(.q-icon)
      margin: 0

@container (max-width: 480px)
  .head .q-field ~ .q-btn:not(.all) :deep(.q-icon)
    display: none

  .said, .price, .ruled .context
    display: none

  .grid .context
    padding-right: 20px

@container (max-width: 565px)
  .ruled .price
    display: none

  .ruled .grid .context
    padding-right: 20px

// all that can be done with the ticked ones, on one line
@container (max-width: 400px)
  .picking .head
    gap: 6px

    .q-btn
      padding: 0 9px

    .icon
      width: 36px
      min-width: 0
      padding: 0

      + .icon
        margin-left: -6px

@container (max-width: 340px)
  .context
    display: none

.filed
  min-height: 40px
  padding: 4px 12px 4px 20px
  border-bottom: 1px solid var(--line)

  > .chip
    min-width: 0

@media (max-width: 1200px)
  .split
    grid-template-columns: minmax(400px, 1fr) minmax(0, 640px)

  .folders
    display: none

@media (min-width: 1201px)
  .filed
    display: none
</style>
