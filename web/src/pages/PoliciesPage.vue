<template lang="pug">
q-page.page
  PageBar(title="Policies")
    span.dim.ellipsis How a model's targets are ordered, and what a failure costs

  .split(:class="{ editing }")
    section.pane(aria-label="Policies")
      header.head
        h2.grow {{ count(config.policies.length, 'policy', 'policies') }}
        q-btn(:icon="symOutlinedAdd" label="New policy" @click="start(newPolicy())")

      table.grid.pick
        thead
          tr
            th(scope="col" style="width: 44%") Name
            th(scope="col" style="width: 32%") Strategy
            th.r(scope="col" style="width: 24%") Models
        tbody
          tr(
            v-for="p in config.policies"
            :key="p.id"
            :class="{ sel: p.id === editing?.id }"
            @click="select(p.id)"
          )
            td
              .lane
                | {{ p.name }}
                span.chip(v-if="p.id === DEFAULT_POLICY") default
            td {{ p.strategy }}
            td.r {{ used(p.id) }}

    section.pane(aria-label="Policy")
      q-btn.back(flat :icon="symOutlinedArrowBack" label="Policies" @click="select()")
      PolicyForm(
        v-if="editing"
        :key="key"
        :item="editing"
        @saved="select"
        @copy="start"
        @discard="discard"
      )
</template>

<script setup lang="ts">
import { symOutlinedAdd, symOutlinedArrowBack } from '@quasar/extras/material-symbols-outlined'
import PageBar from '@/components/PageBar.vue'
import PolicyForm from '@/components/PolicyForm.vue'
import { count } from '@/format'
import { useSelection } from '@/selection'
import { config, DEFAULT_POLICY, newPolicy } from '@/stores/config'

const { editing, key, select, start, discard } = useSelection(() => config.policies, 'id')

function used(policy: string) {
  return config.models.filter(m => (m.policy || DEFAULT_POLICY) === policy).length
}
</script>

<style lang="sass" scoped>
.split
  grid-template-columns: 360px minmax(0, 1fr)
</style>
