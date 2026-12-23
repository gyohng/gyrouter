<template lang="pug">
q-form(:inert="isHeld" @submit="keep")
  header.head
    h3 {{ item.name || 'New credential' }}
    template(v-if="item.id")
      i.st(:class="health.state")
      span.dim {{ health.text }}

    .lane.push(v-if="item.id")
      q-btn(
        v-if="item.parked"
        :icon="symOutlinedPlayArrow"
        label="Bring it back"
        @click="park(false)"
      )
      q-btn(v-else :icon="symOutlinedPlayArrow" label="Test" @click="test")
      q-btn(:icon="symOutlinedDownload" label="Import" @click="isImporting = true")
      q-btn(
        v-if="isProcess"
        :icon="symOutlinedTerminal"
        label="Terminal"
        :aria-pressed="isAtTerminal"
        @click="isAtTerminal = !isAtTerminal"
      )
      q-btn.icon(
        flat
        :icon="symOutlinedReceiptLong"
        :to="{ path: '/log', query: { credential: item.id } }"
        aria-label="Its requests in the log"
      )
      q-btn.icon(
        flat
        :disable="item.parked"
        :icon="symOutlinedPause"
        title="Park: keep it, and have no model ask it"
        aria-label="Park"
        @click="park(true)"
      )
      q-btn.icon(
        flat
        :icon="symOutlinedFileCopy"
        aria-label="Duplicate"
        @click="emit('copy', another())"
      )
      q-btn.icon(
        flat
        text-color="negative"
        :icon="symOutlinedDelete"
        aria-label="Delete"
        @click="drop"
      )

  ProcessFields(v-if="isProcess" :model-value="form")
  section.sec(v-if="!isProcess")
    header
      h2 Connection
      span.hint(v-if="form.preset") Started from the {{ form.preset }} preset. Everything it filled stays editable.
    .cols.connection
      label.field
        span.label Name
        q-input(v-model="form.name" :autofocus="!item.id && !form.preset" outlined dense)
      //- Only what a preset has a sign-in for can do without a key.
      .field(v-if="form.oauth")
        span.label Signs in with
        q-btn-toggle.seg(
          v-model="form.auth"
          :options="AUTHS"
          unelevated
          toggle-color="white"
          toggle-text-color="dark"
        )
      .field.span2(v-if="form.auth === 'oauth'")
        span.label Account
        .lane
          span.state
            i.st(:class="isSignedIn ? 'healthy' : 'out'")
            | {{ isSignedIn ? 'Signed in' : 'Signed out' }}
          q-btn.push(
            :icon="symOutlinedLogin"
            label="Sign in"
            :disable="!item.id || item.auth !== 'oauth'"
            @click="isSigningIn = true"
          )
        span.hint(v-if="!item.id || item.auth !== 'oauth'") Save it first, then sign in.
      label.field(v-else :class="{ span2: form.oauth }")
        span.label Key
        q-input.mono(
          ref="keyField"
          v-model="form.key"
          :autofocus="isRefused || (!item.id && !!form.preset)"
          :type="isShown ? 'text' : 'password'"
          placeholder="none, for a server that asks for none"
          autocomplete="off"
          outlined
          dense
        )
          template(#append)
            q-btn.icon.small(
              flat
              :icon="isShown ? symOutlinedVisibilityOff : symOutlinedVisibility"
              aria-label="Reveal"
              @click="isShown = !isShown"
            )
            q-btn.icon.small(
              flat
              :icon="symOutlinedContentCopy"
              aria-label="Copy"
              @click="copy(form.key, 'Key')"
            )
        span.hint(v-if="isRefused")
          | Refused by the upstream:
          |
          SaidText(:text="health.cooling!.message")

  //- What shapes an HTTP request means nothing to a process.
  template(v-if="!isProcess")
    FoldSection(title="Endpoint" :open="!isFilled")
      .cols
        label.field.span2
          span.label Base URL
          q-input(v-model="form.baseURL" inputmode="url" placeholder="https://" outlined dense)
          span.hint(v-if="form.baseURL") Requests go to #[span.mono {{ whole }}]
        .field.span2
          span.label Dialects
          .lane.dialects(v-for="(apis, vendor) in DIALECTS" :key="vendor")
            span.dim {{ vendor }}
            q-checkbox(
              v-for="api in apis"
              :key="api"
              v-model="form.apis"
              :val="api"
              :label="api"
              dense
            )
          span.hint(v-if="form.apis.length > 1") Preferred first: {{ form.apis.join(', ') }}.
      template(#said)
        span.chip(v-if="form.baseURL") {{ form.baseURL.split('/')[2] }}
        span.chip(v-for="api in form.apis" :key="api") {{ api }}

    FoldSection(
      v-if="form.auth === 'oauth' && form.oauth"
      title="Sign-in"
      :hint="SIGN_IN"
      :open="!form.oauth.deviceURL"
    )
      .cols
        label.field.span2
          span.label Device URL
          q-input(v-model="form.oauth.deviceURL" placeholder="https://" outlined dense)
        label.field.span2
          span.label Token URL
          q-input(v-model="form.oauth.tokenURL" placeholder="https://" outlined dense)
        label.field
          span.label Client ID
          q-input(v-model="form.oauth.clientID" outlined dense)
        label.field
          span.label Scope
          q-input(v-model="form.oauth.scope" placeholder="none" outlined dense)
      template(#said)
        span.chip {{ form.oauth.deviceURL.split('/')[2] }}

    FoldSection(title="Limits and proxy" :hint="bounds.length ? '' : 'None set.'")
      .cols
        label.field
          span.label Outbound proxy
          q-input(v-model="form.proxy" inputmode="url" placeholder="none" outlined dense)
          span.hint Optional. A URL this credential's requests leave through.
        label.field
          span.label Concurrent requests
          NumberInput.short(v-model="form.limit")
          span.hint 0 is unlimited.
        .field
          q-toggle(v-model="form.shared" label="Limits are the account's" dense)
          span.hint A subscription's quota is shared: one refusal cools every model, not just the one.
      template(#said)
        span.chip(v-for="b in bounds" :key="b") {{ b }}

    FoldSection(title="Headers" :hint="HEADERS" :open="!!form.headers")
      q-input.mono(
        v-model="form.headers"
        type="textarea"
        aria-label="Headers"
        placeholder="X-Title: gyrouter"
        autogrow
        outlined
        dense
      )
      template(#said)
        span.chip(v-for="h in headers" :key="h") {{ h }}

    FoldSection(title="Extra fields" :hint="EXTRA" :open="extras.length > 0")
      ExtraFields(v-model="form.extra" :kinds="kindsOf(form)")
      template(#said)
        span.chip(v-for="k in extras" :key="k") {{ k }}

    FoldSection(title="Quirks" :hint="`${set.length} of 10 set`")
      .lane(v-if="preset")
        q-btn.small(:label="`Use the settings for ${preset.name}`" @click="settleAs(preset)")
        span.hint What this endpoint is known to take.
      CompatFields(v-model="form.compat")
      template(#said)
        span.chip(v-for="q in set" :key="q") {{ q }}
        q-btn.small(
          v-if="preset"
          :label="`Use the settings for ${preset.name}`"
          title="What this endpoint is known to take"
          @click.stop="settleAs(preset)"
        )

  section.sec(v-if="users.length")
    header
      h2 Used by
      span.hint {{ count(users.length, 'model') }}
    ModelChips(:models="users")

  TerminalPane(
    v-if="isAtTerminal"
    :key="logins"
    :credential="item.id"
    :login="login"
    :typing="isSigningUp"
    @done="isAtTerminal = false"
    @signed="signedIn"
  )

  SaveBar(:is-new="!item.id")

  TrialDialog(v-if="trial" :what="trial" @done="tried")
  SignInDialog(
    v-if="isSigningIn"
    :credential="item.id"
    :name="item.name"
    @done="isSigningIn = false"
  )
  ImportDialog(v-if="isImporting" :from="item.id" @done="listed")
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Notify, type QInput } from 'quasar'
import {
  symOutlinedContentCopy,
  symOutlinedDelete,
  symOutlinedDownload,
  symOutlinedFileCopy,
  symOutlinedLogin,
  symOutlinedPause,
  symOutlinedPlayArrow,
  symOutlinedReceiptLong,
  symOutlinedTerminal,
  symOutlinedVisibility,
  symOutlinedVisibilityOff,
} from '@quasar/extras/material-symbols-outlined'
import CompatFields from '@/components/CompatFields.vue'
import ExtraFields from '@/components/ExtraFields.vue'
import FoldSection from '@/components/FoldSection.vue'
import ImportDialog from '@/components/ImportDialog.vue'
import ModelChips from '@/components/ModelChips.vue'
import NumberInput from '@/components/NumberInput.vue'
import ProcessFields from '@/components/ProcessFields.vue'
import SaidText from '@/components/SaidText.vue'
import SaveBar from '@/components/SaveBar.vue'
import SignInDialog from '@/components/SignInDialog.vue'
import TrialDialog from '@/components/TrialDialog.vue'
import { attempt, copy } from '@/attempt'
import { erase } from '@/erase'
import { count } from '@/format'
import { baseOf, keyOf, known, loginOf, type Preset } from '@/presets'
import { leave, useAsked } from '@/selection'
import {
  clone,
  config,
  isParked,
  kindsOf,
  modelOf,
  quirks,
  remove,
  save,
  some,
  tollOf,
  unused,
  usedAt,
  usersOf,
  type Credential,
  type Target,
} from '@/stores/config'
import { credentialHealth, isKeyRefused, reset } from '@/stores/state'
import { changes, discard, edit, isHeld, store } from '@/unsaved'

// The terminal brings its emulator along, so it is fetched when first opened.
const TerminalPane = defineAsyncComponent(() => import('@/components/TerminalPane.vue'))

// Whose API each dialect is.
const DIALECTS = {
  OpenAI: ['chat', 'responses', 'completions'],
  Anthropic: ['messages'],
}
const AUTHS = [
  { label: 'A key', value: 'key' },
  { label: 'An account', value: 'oauth' },
]
const PATHS: Record<string, string> = { chat: '/chat/completions' }

const HEADERS = 'One Name: value per line, sent on every request. {key} and {model} are filled in.',
  EXTRA = "Merged into the outgoing body. A value overrides the client's; null removes the field.",
  SIGN_IN = 'Where the account is signed in to, by a code taken to a browser. A preset fills these.'

// The credential to edit; one without an id is made. The form is its own copy from then on.
// isNew: it was just made. What comes next is its models, or, for a CLI, signing it in.
const props = defineProps<{ item: Credential; isNew?: boolean }>()
const emit = defineEmits<{ saved: [id: string]; copy: [Credential] }>()
const router = useRouter()

const form = edit(() => props.item)

const isProcess = computed(() => form.method !== 'http')
const login = computed(() => (isProcess.value ? loginOf(props.item) : undefined))

const isShown = ref(false),
  isImporting = ref(props.isNew && !isProcess.value),
  isAtTerminal = ref(props.isNew && !!login.value),
  isSigningUp = ref(isAtTerminal.value), // the login is typed when it is what was asked for
  logins = ref(0),
  isSigningIn = ref(false),
  trial = ref<{ credential: string; upstream: string } | null>(null)

const isSignedIn = computed(() => !!props.item.oauth?.expires)
const health = computed(() => credentialHealth(props.item.id))

// Where a request goes, as the server puts it together: the query of a base stays at the end.
const whole = computed(() => {
  const [base, query] = baseOf(form.baseURL).split('?')
  const path = PATHS[form.apis[0] ?? 'chat'] ?? `/${form.apis[0]}`

  return [base + path, query].filter(Boolean).join('?')
})

const headers = computed(() => form.headers.split('\n').filter(h => h.trim()))
const extras = computed(() => Object.keys(form.extra))
const set = computed(() => quirks(form.compat))
const preset = computed(() => known(form))

// What the closed section says of the limits. A proxy's URL can hold a password.
const bounds = computed(() => {
  const said = []
  if (form.proxy) said.push('proxy')
  if (form.limit) said.push(`${form.limit} at once`)
  if (form.shared) said.push("limits are the account's")

  return said
})

// A hosted preset leaves only the key to give; a server of one's own has an address to check.
const isFilled = !props.item.id && form.baseURL.startsWith('https://')

// A key the upstream refused is there to be pasted over.
const keyField = useTemplateRef<QInput>('keyField')
const isRefused = computed(() => health.value.cooling?.class === 'auth')

function offerKey() {
  if (isRefused.value) keyField.value?.select()
}

onMounted(offerKey)

// A list that did not come is asked for again once what was wrong with the credential is saved.
let isMending = false

// ?signin in the address, as a refused credential's button has it, starts with the login.
useAsked(signIn, 'signin')

function signIn() {
  if (!isProcess.value) {
    isSigningIn.value = true
    return
  }

  isSigningUp.value = !!login.value
  isAtTerminal.value = true
  logins.value++ // a terminal already open starts afresh, to have the login typed
}

async function signedIn() {
  isAtTerminal.value = false

  if (isMending || !users.value.length) isImporting.value = true
  else if (await attempt(() => reset(props.item.id))) test()
}

function listed(refusal: string) {
  isImporting.value = false
  isMending = !!refusal
  if (isKeyRefused(refusal)) keyField.value?.select()

  // The import may have put the address right, which this form does not have yet.
  if (form.baseURL !== props.item.baseURL && !changes.value.length) discard()
}

function tried() {
  trial.value = null
  offerKey()
}

watch(isAtTerminal, isOpen => {
  if (!isOpen) isSigningUp.value = false
})

async function keep() {
  let id = ''
  if (!isProcess.value) {
    Object.assign(form, { key: keyOf(form.key), baseURL: baseOf(form.baseURL) })
  }

  const isNewKey = !!props.item.id && form.key !== props.item.key

  const send = async (sent: Credential) => (id = await save('credentials', sent))
  if (!(await store(form, props.item.id, send, `${form.name} saved`))) return

  emit('saved', id)
  if (isNewKey && !(await attempt(() => reset(id)))) return

  if (isMending) isImporting.value = true
  else if (isNewKey) test()
}

function another() {
  const { credentials } = config
  return { ...clone(form), id: '', name: unused(form.name, credentials), parked: false }
}

// The models that have every target parked, their own or those of the models they use.
function silent() {
  const isOut = (t: Target): boolean =>
    isParked(t) || (!!t.use && modelOf(t.use)!.targets.every(isOut))

  return config.models.filter(m => m.targets.every(isOut)).map(m => m.id)
}

// At once, and apart from what is being edited. A model with nobody else to ask is named.
async function park(parked: boolean) {
  const { id, name } = props.item,
    before = silent()

  // Brought back, it starts afresh.
  const send = async () => {
    await save('credentials', { ...clone(props.item), parked })
    if (!parked) await reset(id)
  }
  if (!(await attempt(send))) return

  const left = silent().filter(id => !before.includes(id))
  const toll = left.length ? `, and nobody else answers for ${some(left)}` : ''
  Notify.create({ message: parked ? `${name} is parked${toll}` : `${name} is back` })
}

// The quirks become the preset's; extra JSON already written here stays.
function settleAs({ compat, extra }: Preset) {
  Object.assign(form.compat, compat)
  form.extra = { ...clone(extra ?? {}), ...form.extra }
}

// A credential is tried under one of its upstream's names for a model: the one a model here
// already uses, to begin with. One that is parked is not asked.
function test() {
  if (props.item.parked) return

  trial.value = { credential: props.item.id, upstream: usedAt(props.item.id) }
}

const users = computed(() => usersOf(props.item.id))

async function drop() {
  const { id, name, key } = props.item,
    own = key ? ' Its key goes with it.' : '',
    tile = config.trackers.some(t => t.credential === id) ? ' Its quota tile goes too.' : ''

  if (await erase(name, () => remove('credentials', id), own + tollOf(id) + tile))
    await leave(router, {})
}
</script>

<style lang="sass" scoped>
.dialects
  gap: 4px 16px

  > .dim
    width: 64px

@media (min-width: 761px)
  .connection
    grid-template-columns: minmax(0, 280px) minmax(0, 1fr)
</style>
