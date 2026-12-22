<template lang="pug">
q-page.page
  PageBar(title="Models")
    span.dim.ellipsis.gt-xs {{ summary }}

  .empty(v-if="!config.models.length && !editing")
    span A model is a name clients ask for, and the credentials that answer for it.
    .lane(v-if="config.credentials.length")
      q-btn(
        color="dark"
        :icon="symOutlinedDownload"
        label="Import from a credential"
        @click="isImporting = true"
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
            @click="drop(folder)"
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
          @click="folder = f.path"
        )
          i.st(:class="f.health")
          span.ellipsis(:title="f.path") {{ f.path || 'Top level' }}
          span.count {{ f.count }}

    section.pane.list(:class="{ ruled: hasPolicies }" aria-label="Models")
      header.head
        q-input.grow(
          v-model="find"
          placeholder="Find a model"
          outlined
          dense
          @keydown.enter="shown[0] && select(shown[0].id)"
        )
          template(#prepend)
            q-icon(:name="symOutlinedSearch")
        q-btn(:icon="symOutlinedDownload" label="Import" @click="isImporting = true")
        q-btn(:icon="symOutlinedAdd" label="New model" @click="start(newModel())")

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
                @click="folder = f.path"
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
            @click="drop(folder)"
          )

      table.grid.dense.pick
        thead
          tr
            th(scope="col") Model
            th(scope="col" style="width: 66px") Targets
            th(v-if="hasPolicies" scope="col" style="width: 17%") Policy
            th.r.gt-xs.context(scope="col" style="width: 78px") Context
            th.r.gt-xs.price(scope="col" style="width: 106px" title="In / out, per million tokens") $ per 1M
        tbody(v-walk)
          tr(
            v-for="m in shown"
            :key="m.id"
            :class="{ sel: m.id === editing?.id }"
            @click="select(m.id)"
          )
            td
              ModelName(:id="m.id")
              span.chip(v-if="m.targets.some(t => t.use)") combo
              span.chip(v-else-if="config.kinds[m.id]") {{ config.kinds[m.id] }}
            td
              span.dots
                i.st(
                  v-for="(t, i) in m.targets"
                  :key="i"
                  :class="targetHealth(t).state"
                  :title="targetHealth(t).text"
                )
            td(v-if="hasPolicies") {{ policyOf(m).name }}
            td.r.gt-xs.context {{ short(told(m).context) }}
            td.r.gt-xs.price {{ price(m) }}
      .empty(v-if="find && !shown.length")
        | Nothing by that name{{ folder ? ` in ${folder}` : '' }}.
        q-btn(v-if="named.length" label="Look in all folders" @click="folder = null")

    section.pane(aria-label="Model editor")
      q-btn.back(flat :icon="symOutlinedArrowBack" label="Models" @click="select()")
      ModelForm(
        v-if="editing"
        :key="key"
        :item="editing"
        :folder="folder ?? ''"
        @save="keep"
        @copy="start"
      )

  ImportDialog(v-if="isImporting" @done="isImporting = false")
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  symOutlinedAdd,
  symOutlinedArrowBack,
  symOutlinedDelete,
  symOutlinedDownload,
  symOutlinedEdit,
  symOutlinedKeyboardArrowDown,
  symOutlinedSearch,
} from '@quasar/extras/material-symbols-outlined'
import ImportDialog from '@/components/ImportDialog.vue'
import ModelForm from '@/components/ModelForm.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import { asked, attempt, confirmed } from '@/attempt'
import { count, short } from '@/format'
import { folder, useAsked, useSelection } from '@/selection'
import {
  byName,
  config,
  folderOf,
  modelsByName,
  newModel,
  policyOf,
  removeFolder,
  renameFolder,
  saveModel,
  told,
  tollOf,
  type Model,
} from '@/stores/config'
import { folderHealth, targetHealth } from '@/stores/state'
import { discard, isHeld, mayLeave, store } from '@/unsaved'
import { vWalk } from '@/walk'

const route = useRoute()
const { editing, key, select, start } = useSelection(() => modelsByName.value, 'model')
useAsked(() => void start(newModel()))

const find = ref(''),
  isImporting = ref(false)

useAsked(() => (isImporting.value = true), 'import')

const folders = computed(() => {
  const paths = [...new Set(config.models.map(m => folderOf(m.id)))].sort(byName)
  if (paths[0] === '') paths.push(paths.shift()!) // the top level goes last

  return paths.map(path => {
    const inside = config.models.filter(m => isIn(path, m.id))
    return { path, count: inside.length, health: folderHealth(inside) }
  })
})

const named = computed(() => {
  const q = find.value.toLowerCase()
  return modelsByName.value.filter(m => `${m.id} ${m.meta.name}`.toLowerCase().includes(q))
})

const shown = computed(() => {
  const f = folder.value
  return f === null ? named.value : named.value.filter(m => isIn(f, m.id))
})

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

// A folder holds what is filed under it, however deep; the top level, only what has no folder.
function isIn(path: string, id: string) {
  return folderOf(id) === path || (path !== '' && id.startsWith(`${path}/`))
}

async function keep(form: Model) {
  const { id } = form,
    was = editing.value?.id ?? ''

  if (await store(form, was, m => saveModel(m, was), `${id} saved`)) await select(id)
}

// The model that is open stays open under its new name.
async function rename(path: string) {
  if (isHeld.value || !(await mayLeave())) return

  const to = await asked(`Rename ${path} to`, path, 'Rename')
  if (!to || to === path) return

  const open = editing.value?.id ?? ''

  isHeld.value = true
  const isRenamed = await attempt(() => renameFolder(path, to), `${path} is ${to} now`)
  isHeld.value = false
  if (!isRenamed) return

  discard() // its targets may have new names
  folder.value = to
  if (isIn(path, open)) await select(to + open.slice(path.length))
}

async function drop(path: string) {
  const inside = config.models.map(m => m.id).filter(id => isIn(path, id)),
    asked = `Delete ${path} and its ${count(inside.length, 'model')}?`

  if (!(await confirmed(asked + tollOf('', inside), 'Delete'))) return

  if (await attempt(() => removeFolder(path), `${path} deleted`)) folder.value = null
}

function price(m: Model) {
  const { input, output } = told(m).price
  return input || output ? `${input.toFixed(2)} / ${output.toFixed(2)}` : '–'
}
</script>

<style lang="sass" scoped>
.page
  --width: 1440px

.split
  grid-template-columns: 184px minmax(400px, 1fr) minmax(0, 640px)

td .chip
  margin-left: 6px

// a figure cut short says nothing: its column goes first
.list
  container-type: inline-size

@container (max-width: 480px)
  .price, .ruled .context
    display: none

  .grid .context
    padding-right: 20px

@container (max-width: 565px)
  .ruled .price
    display: none

  .ruled .grid .context
    padding-right: 20px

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
