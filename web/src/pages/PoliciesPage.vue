<template lang="pug">
q-page.page
  PageBar(title="Policies" :open="editing?.name")
    span.dim.ellipsis.gt-xs How a model's targets are ordered, and what a failure costs
    q-btn(:icon="symOutlinedAdd" label="New policy" @click="start(newPolicy())")

  .split.picks(:class="{ editing, single: isSingle }")
    section.pane(v-if="!isSingle" aria-label="Policies")
      table.grid.pick
        thead
          tr
            th(scope="col" style="width: 44%") Name
            th(scope="col" style="width: 32%") Strategy
            th.r(scope="col" style="width: 24%") Models
        tbody(v-walk)
          tr(
            v-for="p in config.policies"
            :key="p.id"
            :class="{ sel: p.id === editing?.id }"
            @click="select(p.id)"
          )
            td
              .lane
                span.ellipsis(:title="p.name") {{ p.name }}
                span.chip(v-if="p.id === DEFAULT_POLICY") default
            td {{ strategies.find(s => s.id === p.strategy)?.name }}
            td.r {{ used(p.id) }}

    section.pane(aria-label="Policy")
      q-btn.icon.back(
        v-if="!isSingle"
        flat
        :icon="symOutlinedArrowBack"
        aria-label="Back to the policies"
        @click="select()"
      )
      PolicyForm(v-if="editing" :key="key" :item="editing" @saved="select" @copy="start")
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Screen } from 'quasar'
import { symOutlinedAdd, symOutlinedArrowBack } from '@quasar/extras/material-symbols-outlined'
import PageBar from '@/components/PageBar.vue'
import PolicyForm from '@/components/PolicyForm.vue'
import { useAsked, useSelection } from '@/selection'
import { config, DEFAULT_POLICY, newPolicy } from '@/stores/config'
import { strategies } from '@/strategies'
import { vWalk } from '@/walk'

const { editing, key, select, start } = useSelection(
  () => config.policies,
  'id',
  () => Screen.width > 1000 || config.policies.length === 1
)
useAsked(() => void start(newPolicy()))

// The only policy there is needs no list to be picked from.
const isSingle = computed(() => config.policies.length === 1 && editing.value?.id !== '')

function used(policy: string) {
  return config.models.filter(m => (m.policy || DEFAULT_POLICY) === policy).length
}
</script>

<style lang="sass" scoped>
.split
  grid-template-columns: 360px minmax(0, 1fr)

.single
  grid-template-columns: minmax(0, 1fr)

// level with the editor's head beside it
@media (min-width: 1001px)
  .grid th
    height: 45px
</style>
