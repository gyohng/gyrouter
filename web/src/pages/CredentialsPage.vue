<template lang="pug">
q-page.page
  PageBar(title="Credentials" :open="editing?.name")
    span.dim.ellipsis.gt-xs {{ summary }}
    q-btn.small(
      v-if="askable.length > 1"
      :label="shown.length < config.credentials.length ? 'Test these' : 'Test all'"
      title="Sends a short hello through each one, to a model in use"
      :loading="isTryingAll"
      @click="tryAgain(askable)"
    )
    q-btn.small(
      v-if="ailing || isAiling"
      flat
      :aria-pressed="isAiling"
      :label="isAiling ? 'Show all' : `${ailing} ${ailing === 1 ? 'needs' : 'need'} a look`"
      @click="narrow"
    )

  .empty(v-if="!config.credentials.length && !editing")
    span A credential is one way to reach one account: an endpoint and its key, or a CLI and its login.
    span.gt-sm Paste a key, a URL or a vendor's curl command here, or start from a preset.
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
        q-btn(
          :icon="symOutlinedAdd"
          :label="Screen.width < 480 ? 'New' : 'New credential'"
          aria-label="New credential"
          @click="isPicking = true"
        )

      table.grid.pick
        thead
          tr
            th.name(scope="col") Name
            th.at.gt-xs(scope="col") Points at
            th(scope="col" style="width: 112px") State
            th.r.gt-xs(scope="col" style="width: 64px") Used
        tbody(v-walk)
          //- One that is renamed is another row, which v-walk brings into sight.
          tr(
            v-for="c in shown"
            :key="`${c.id} ${c.name}`"
            :class="{ sel: c.id === editing?.id }"
            @click="select(c.id)"
          )
            td
              .lane
                i.st(:class="isAsked(c) ? 'busy turning' : accountHealth(c.id).state")
                b.ellipsis(:title="c.name") {{ c.name }}
            td.at.dim.ellipsis.gt-xs(:title="c.command || c.baseURL") {{ c.command || hostOf(c.baseURL) }}
            td(:title="`${accountHealth(c.id).text}\n${spentOf(c.id)}`.trim()")
              | {{ brief(c) }}
            td.r.gt-xs {{ usersOf(c.id).length }}
      .empty(v-if="config.credentials.length && !shown.length")
        | {{ !find ? 'None needs a look now.' : isAiling ? 'None by that name needs a look.' : 'Nothing by that name.' }}

    section.pane(aria-label="Credential")
      q-btn.icon.back(
        flat
        :icon="symOutlinedArrowBack"
        aria-label="Back to the credentials"
        @click="select()"
      )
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
import { useRoute } from 'vue-router'
import { Screen } from 'quasar'
import {
  symOutlinedAdd,
  symOutlinedArrowBack,
  symOutlinedSearch,
} from '@quasar/extras/material-symbols-outlined'
import CredentialForm from '@/components/CredentialForm.vue'
import PageBar from '@/components/PageBar.vue'
import PresetGrid from '@/components/PresetGrid.vue'
import { fits } from '@/find'
import { count } from '@/format'
import { usePaste } from '@/paste'
import { canAsk, isTryingAll, retrying, tryAgain } from '@/retry'
import { useAsked, useSelection } from '@/selection'
import { config, credentialsByName, usersOf, type Credential } from '@/stores/config'
import { accountHealth, spentOf } from '@/stores/quota'
import { cooling, credentialHealth, reason } from '@/stores/state'
import { unsaved } from '@/unsaved'
import { vWalk } from '@/walk'

const route = useRoute()
const find = ref(''),
  isPicking = ref(false),
  isAiling = ref(false), // listing only those not healthy
  made = ref('') // one just saved for the first time

// By name, by where it points, or by how its key ends, as a provider tells it: "sk-…f3a9" too.
function isSought(c: Credential) {
  const end = find.value
      .trim()
      .split(/[.…*•]+/)
      .at(-1)!,
    isKeyed = end.length >= 4 && c.key.endsWith(end)
  return isKeyed || fits(`${c.name} ${c.command || hostOf(c.baseURL)}`, find.value)
}

const shown = computed(() => {
  const named = credentialsByName.value.filter(isSought)

  return isAiling.value ? named.filter(isUnwell) : named
})

const { editing, key, select, start } = useSelection(
  () => credentialsByName.value,
  'id',
  undefined,
  () => shown.value
)
useAsked(() => (isPicking.value = true))
usePaste(() => (isPicking.value = true))

// What to ask each one listed for: what is cooling down there, or else any model in use.
const askable = computed(() =>
  shown.value.flatMap(({ id, parked }) => {
    if (parked) return []

    const keys = cooling.value.map(c => c.key).filter(key => isOf(id, key) && canAsk(key))
    return keys.length ? keys : [id].filter(canAsk)
  })
)

const ailing = computed(() => config.credentials.filter(isUnwell).length)

const summary = computed(() => {
  const all = config.credentials
  return `${count(all.length, 'credential')} · ${all.filter(isWell).length} healthy`
})

function isOf(id: string, key: string) {
  return key.split('/')[0] === id
}

function isAsked({ id }: Credential) {
  return [...retrying].some(key => isOf(id, key))
}

// One busy at its limit is only at work.
function isWell(c: Credential) {
  return ['healthy', 'busy'].includes(accountHealth(c.id).state)
}

// Of one parked, or waiting for a limit to lift, there is nothing to look at.
function isUnwell(c: Credential) {
  return !c.parked && ['failed', 'out'].includes(credentialHealth(c.id).state)
}

// The column is narrow, and most begin with api: whose it is comes after.
function hostOf(url: string) {
  return url.replace(/^https?:\/\/(api\.(?=.+\.))?/, '').split('/')[0]
}

// The list says how it is; its tooltip and the editor, since when or until when.
function brief(c: Credential) {
  if (isAsked(c)) return 'Asking'

  const { cooling, text } = accountHealth(c.id)
  return cooling ? reason(cooling.class, cooling.message) : text.split(',')[0]
}

// Those not healthy are looked at in the editor: one of them is open there.
function narrow() {
  isAiling.value = !isAiling.value
  if (!isAiling.value || Screen.width <= 1000 || unsaved.value) return

  const [first] = shown.value
  if (first && !shown.value.some(c => c.id === editing.value?.id)) void select(first.id)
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

// One come to from elsewhere is not left out of the list by an old search.
watch(
  () => route.query.id,
  id => {
    const come = config.credentials.find(c => c.id === id)
    if (!come || shown.value.includes(come)) return

    find.value = ''
    isAiling.value = false
  }
)

function begin(c: Credential) {
  isPicking.value = false
  void start(c)
}
</script>

<style lang="sass" scoped>
.split
  grid-template-columns: 40% minmax(0, 1fr)

// Beside an open credential there may be room for the names alone.
.pane:first-child
  container-type: inline-size

.name
  width: 40%

@container (max-width: 480px)
  .at
    display: none

  .name
    width: auto
</style>
