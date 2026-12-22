<template lang="pug">
q-page.page
  PageBar(title="Models")
    span.dim.ellipsis {{ summary }}

  .split(:class="{ editing }")
    section.pane.folders(aria-label="Folders")
      header.head
        h2 Folders
      nav.tree(aria-label="Folders")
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
          span {{ f.path || 'Top level' }}
          span.count {{ f.count }}

    section.pane(aria-label="Models")
      header.head
        q-input.grow(v-model="find" placeholder="Find a model" outlined dense)
          template(#prepend)
            q-icon(:name="symOutlinedSearch")
        q-btn(:icon="symOutlinedDownload" label="Import" @click="isImporting = true")
        q-btn(:icon="symOutlinedAdd" label="New model" @click="start(newModel())")

      table.grid.dense.pick
        thead
          tr
            th(scope="col" style="width: 38%") Model
            th(scope="col" style="width: 12%") Targets
            th(scope="col" style="width: 16%") Policy
            th.r.gt-xs(scope="col" style="width: 10%") Context
            th.r.gt-xs(scope="col" style="width: 24%") $ in / out per 1M
        tbody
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
            td {{ policyOf(m).name }}
            td.r.gt-xs {{ short(m.meta.context) }}
            td.r.gt-xs {{ price(m) }}

      .empty(v-if="!config.models.length")
        span A model is a name clients ask for, and the credentials that answer for it.
        q-btn(
          :icon="symOutlinedDownload"
          label="Import from a credential"
          @click="isImporting = true"
        )

    section.pane(aria-label="Model editor")
      q-btn.back(flat :icon="symOutlinedArrowBack" label="Models" @click="select()")
      ModelForm(
        v-if="editing"
        :key="key"
        :item="editing"
        :folder="folder ?? ''"
        @save="store"
        @copy="start"
      )

  ImportDialog(v-if="isImporting" @done="isImporting = false")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  symOutlinedAdd,
  symOutlinedArrowBack,
  symOutlinedDownload,
  symOutlinedSearch,
} from '@quasar/extras/material-symbols-outlined'
import ImportDialog from '@/components/ImportDialog.vue'
import ModelForm from '@/components/ModelForm.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import { attempt } from '@/attempt'
import { count, short } from '@/format'
import { useAskedNew, useSelection } from '@/selection'
import { clone, config, folderOf, newModel, policyOf, saveModel, type Model } from '@/stores/config'
import { folderHealth, targetHealth } from '@/stores/state'
import { markSaved } from '@/unsaved'

const { editing, key, select, start } = useSelection(() => config.models, 'model')
useAskedNew(() => void start(newModel()))

const find = ref(''),
  folder = ref<string | null>(null), // null is every folder, '' the top level
  isImporting = ref(false)

const folders = computed(() => {
  const paths = [...new Set(config.models.map(m => folderOf(m.id)))].sort()
  if (paths[0] === '') paths.push(paths.shift()!) // the top level goes last

  return paths.map(path => {
    const inside = config.models.filter(m => isIn(path, m.id))
    return { path, count: inside.length, health: folderHealth(inside) }
  })
})

const shown = computed(() => {
  const q = find.value.toLowerCase(),
    f = folder.value

  return config.models.filter(m => (f === null || isIn(f, m.id)) && m.id.toLowerCase().includes(q))
})

const summary = computed(() => {
  const combos = config.models.filter(m => m.targets.some(t => t.use)).length
  const said = [count(config.models.length, 'model'), count(combos, 'combo')]

  return [...said, count(config.credentials.length, 'credential')].join(' · ')
})

// A folder holds what is filed under it, however deep; the top level, only what has no folder.
function isIn(path: string, id: string) {
  return folderOf(id) === path || (path !== '' && id.startsWith(`${path}/`))
}

async function store(form: Model) {
  const m = clone(form)

  const done = () => saveModel(m, editing.value?.id)
  if (!(await attempt(done, `${m.id} saved`))) return

  markSaved(form, m)
  await select(m.id)
}

function price(m: Model) {
  const { input, output } = m.meta.price
  return input || output ? `${input.toFixed(2)} / ${output.toFixed(2)}` : '–'
}
</script>

<style lang="sass" scoped>
.split
  grid-template-columns: 184px minmax(0, 1fr) minmax(0, 640px)

.chip
  margin-left: 6px

@media (max-width: 1200px)
  .split
    grid-template-columns: minmax(0, 1fr) minmax(0, 640px)

  .folders
    display: none
</style>
