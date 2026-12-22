<template lang="pug">
q-page.page
  PageBar(title="Credentials")
    span.dim.ellipsis.gt-xs {{ summary }}
    q-btn.small(
      v-if="ailing || isAiling"
      flat
      :aria-pressed="isAiling"
      :label="isAiling ? 'Show all' : `${ailing} need a look`"
      @click="isAiling = !isAiling"
    )

  .empty(v-if="!config.credentials.length && !editing")
    span A credential is one way to reach one account: an endpoint and its key, or a CLI and its login.
    q-btn(color="dark" :icon="symOutlinedAdd" label="New credential" @click="isPicking = true")

  .split.picks(v-else :class="{ editing }")
    section.pane(aria-label="Credentials")
      header.head
        q-input.grow(
          v-model="find"
          placeholder="Find a credential"
          outlined
          dense
          @keydown.enter="shown[0] && select(shown[0].id)"
        )
          template(#prepend)
            q-icon(:name="symOutlinedSearch")
        q-btn(:icon="symOutlinedAdd" label="New credential" @click="isPicking = true")

      table.grid.pick
        thead
          tr
            th(scope="col" style="width: 34%") Name
            th.gt-xs(scope="col") Points at
            th(scope="col" style="width: 112px") State
            th.r.gt-xs(scope="col" style="width: 64px") Used
        tbody(v-walk)
          tr(
            v-for="c in shown"
            :key="c.id"
            :class="{ sel: c.id === editing?.id }"
            @click="select(c.id)"
          )
            td
              .lane
                i.st(:class="credentialHealth(c.id).state")
                span.ellipsis {{ c.name }}
            td.dim.ellipsis.gt-xs(:title="c.command || c.baseURL") {{ c.command || hostOf(c.baseURL) }}
            td(:title="credentialHealth(c.id).text") {{ brief(credentialHealth(c.id)) }}
            td.r.gt-xs {{ usersOf(c.id).length }}
      .empty(v-if="config.credentials.length && !shown.length")
        | {{ find ? 'Nothing by that name.' : 'None needs a look now.' }}

    section.pane(aria-label="Credential")
      q-btn.back(flat :icon="symOutlinedArrowBack" label="Credentials" @click="select()")
      CredentialForm(
        v-if="editing"
        :key="key"
        :item="editing"
        :is-new="!!made && editing.id === made"
        @saved="saved"
        @copy="start"
      )

  PresetGrid(v-if="isPicking" @pick="begin" @done="isPicking = false")
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  symOutlinedAdd,
  symOutlinedArrowBack,
  symOutlinedSearch,
} from '@quasar/extras/material-symbols-outlined'
import CredentialForm from '@/components/CredentialForm.vue'
import PageBar from '@/components/PageBar.vue'
import PresetGrid from '@/components/PresetGrid.vue'
import { count } from '@/format'
import { useAsked, useSelection } from '@/selection'
import { config, credentialsByName, usersOf, type Credential } from '@/stores/config'
import { credentialHealth, reason, type Health } from '@/stores/state'
import { vWalk } from '@/walk'

const { editing, key, select, start } = useSelection(() => credentialsByName.value, 'id')

const find = ref(''),
  isPicking = ref(false),
  isAiling = ref(false), // listing only those not healthy
  made = ref('') // one just saved for the first time

useAsked(() => (isPicking.value = true))

const shown = computed(() => {
  const q = find.value.toLowerCase()
  const named = credentialsByName.value.filter(c => c.name.toLowerCase().includes(q))

  return isAiling.value ? named.filter(isUnwell) : named
})

const ailing = computed(() => config.credentials.filter(isUnwell).length)

const summary = computed(() => {
  const all = config.credentials
  return `${count(all.length, 'credential')} · ${all.filter(isWell).length} healthy`
})

// One busy at its limit is only at work.
function isWell(c: Credential) {
  return ['healthy', 'busy'].includes(credentialHealth(c.id).state)
}

// Of one nobody has asked yet there is nothing to look at.
function isUnwell(c: Credential) {
  return !isWell(c) && credentialHealth(c.id).state !== 'untried'
}

function hostOf(url: string) {
  return url.replace(/^https?:\/\//, '').split('/')[0]
}

// The list says how it is; its tooltip and the editor, since when or until when.
function brief({ cooling, text }: Health) {
  return cooling ? reason(cooling.class) : text.split(',')[0]
}

function saved(id: string) {
  if (!editing.value?.id) made.value = id
  void select(id)
}

// Once its form is there, it is new no more.
watch(
  () => editing.value?.id,
  id => {
    if (id === made.value) made.value = ''
  },
  { flush: 'post' }
)

function begin(c: Credential) {
  isPicking.value = false
  void start(c)
}
</script>

<style lang="sass" scoped>
.split
  grid-template-columns: 40% minmax(0, 1fr)
</style>
