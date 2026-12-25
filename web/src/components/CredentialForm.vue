<template lang="pug">
q-form(ref="editor" :inert="isHeld" @submit="keep()")
  header.head
    h3 {{ item.name || 'New credential' }}
    template(v-if="item.id")
      i.st(:class="health.state")
      span.dim(v-if="!cooling.length") {{ health.text }}

    .lane.push(v-if="item.id")
      q-btn(
        v-if="item.parked"
        :icon="symOutlinedPlayArrow"
        label="Unpark"
        @click="bringBack(item)"
      )
      q-btn(v-else :icon="symOutlinedPlayArrow" label="Test" @click="testSaved")
      q-btn(v-if="isListless" :icon="symOutlinedAdd" label="Add model" @click="addModels")
      q-btn(v-else :icon="symOutlinedDownload" label="Import" @click="importSaved")
      q-btn(
        v-if="isProcess"
        :icon="symOutlinedTerminal"
        label="Terminal"
        :aria-pressed="isAtTerminal"
        @click="toggleTerminal"
      )
      q-btn.icon(
        flat
        :icon="symOutlinedReceiptLong"
        :to="{ path: '/log', query: { credential: item.id } }"
        aria-label="Its requests in the log"
      )
      q-btn.icon(
        v-if="!item.parked"
        flat
        :icon="symOutlinedPause"
        title="Park: keep it, but stop using it"
        aria-label="Park"
        @click="park(item)"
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

  section.sec(v-if="cooling.length")
    div
      CoolingRow(v-for="c in cooling" :key="c.key" :c="c")
        b {{ c.key.slice(item.id.length + 1) || 'Every model' }}

  ProcessFields(v-if="isProcess" :key="`${isAtLimit}`" :model-value="form" :limiting="isAtLimit")
  CliVersion(
    v-if="item.id && cli?.isOurs"
    :key="`${item.command} ${item.sandbox} ${isAtTerminal}`"
    :credential="item.id"
    @installed="installed"
  )
  section.sec(v-if="!isProcess")
    header
      h2 Connection
    .cols.connection
      label.field
        span.label Name
        q-input(
          v-model="form.name"
          :autofocus="!item.id && !form.preset"
          :placeholder="hostOf(form.baseURL)"
          outlined
          dense
        )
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
          q-btn.push(:icon="symOutlinedLogin" label="Sign in" @click="signInSaved")
      //- Were it of the type password, a browser would save it, or fill in the admin's own.
      label.field(v-else :class="{ span2: form.oauth }")
        span.label Key
        q-input.mono(
          ref="keyField"
          v-model="form.key"
          :autofocus="isRefused || (!item.id && !!form.preset && !!item.baseURL)"
          :input-style="isShown || !form.key ? '' : '-webkit-text-security: disc'"
          placeholder="if it needs one"
          autocomplete="off"
          spellcheck="false"
          outlined
          dense
          @paste="fillIn"
        )
          template(#append)
            q-btn.icon.small(
              flat
              :icon="isShown ? symOutlinedVisibilityOff : symOutlinedVisibility"
              aria-label="Reveal"
              @click="isShown = !isShown"
            )
            q-btn.icon.small(
              v-if="form.key"
              flat
              :icon="symOutlinedContentCopy"
              aria-label="Copy"
              @click="copy(form.key, 'Key')"
            )

  //- What shapes an HTTP request means nothing to a process.
  template(v-if="!isProcess")
    FoldSection(:key="`${isAstrayed}`" title="Endpoint" :open="!isFilled || isAstrayed")
      .cols
        label.field.span2
          span.label Base URL
          q-input(
            ref="urlField"
            v-model="form.baseURL"
            :autofocus="!item.id && !!form.preset && !item.baseURL"
            inputmode="url"
            placeholder="https://"
            outlined
            dense
            @paste="fillIn"
          )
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

    FoldSection(
      :key="`${isAtLimit} ${isAtProxy}`"
      title="Limits and proxy"
      :open="isAtLimit || isAtProxy"
    )
      .cols
        label.field
          span.label Outbound proxy
          q-input(
            v-model="form.proxy"
            :autofocus="isAtProxy"
            :rules="[v => isProxy(v) || 'Like http://host:8080 or socks5://host:1080']"
            inputmode="url"
            placeholder="not set"
            hide-bottom-space
            outlined
            dense
          )
          span.hint A URL this credential's requests leave through. Without one, that of the environment, if it has any.
        label.field
          span.label Concurrent requests
          NumberInput.short(v-model="form.limit" :autofocus="isAtLimit" placeholder="no limit")
          span.hint A request beyond it goes to the next target, or gets a 429 unless its policy waits for a free one.
        .field
          q-toggle(v-model="form.shared" label="Limits are the account's" dense)
          span.hint For a subscription, whose models share one quota: a refusal of one cools them all.
      template(#said)
        span.chip(v-for="b in bounds" :key="b") {{ b }}

    FoldSection(title="Headers" :hint="HEADERS")
      q-input.mono(
        v-model="form.headers"
        :rules="[v => misnamed(v) ?? true]"
        hide-bottom-space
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

    FoldSection(title="Quirks")
      CompatFields(v-model="form.compat")
      template(#said)
        span.chip(v-for="q in set" :key="q") {{ q }}
      template(v-if="preset" #tool)
        q-btn.small(
          :label="`Use the settings for ${preset.name}`"
          title="What is known to work with this endpoint"
          @click.stop="settleAs(preset)"
        )

  section.sec(v-if="users.length")
    header
      h2 Used by
      span.hint {{ count(users.length, 'model') }}
    ModelChips(:models="users")

  AccountQuota(v-if="item.id" :credential="item")

  TerminalPane(
    v-if="isAtTerminal"
    :key="logins"
    :credential="item.id"
    :cli="cli"
    :typing="isSigningUp"
    :has-token="hasToken"
    @done="isAtTerminal = false"
    @login="signIn"
    @signed="loggedIn"
  )

  SaveBar(:is-new="!item.id")

  TrialDialog(v-if="trial" :what="trial" @done="tried")
  SignInDialog(v-if="isSigningIn" :credential="item.id" :name="item.name" @done="signInClosed")
  ImportDialog(v-if="isImporting" :from="item.id" @done="listed")
</template>

<script setup lang="ts">
import {
  computed,
  defineAsyncComponent,
  nextTick,
  onMounted,
  ref,
  useTemplateRef,
  watch,
} from 'vue'
import { useRouter } from 'vue-router'
import type { QForm, QInput } from 'quasar'
import {
  symOutlinedAdd,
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
import AccountQuota from '@/components/AccountQuota.vue'
import CliVersion from '@/components/CliVersion.vue'
import CoolingRow from '@/components/CoolingRow.vue'
import CompatFields from '@/components/CompatFields.vue'
import ExtraFields from '@/components/ExtraFields.vue'
import FoldSection from '@/components/FoldSection.vue'
import ImportDialog from '@/components/ImportDialog.vue'
import ModelChips from '@/components/ModelChips.vue'
import NumberInput from '@/components/NumberInput.vue'
import ProcessFields from '@/components/ProcessFields.vue'
import SaveBar from '@/components/SaveBar.vue'
import SignInDialog from '@/components/SignInDialog.vue'
import TrialDialog from '@/components/TrialDialog.vue'
import { attempt, copy } from '@/attempt'
import { erase } from '@/erase'
import { count } from '@/format'
import { bringBack, park } from '@/park'
import { cliOf } from '@/clis'
import { wanted } from '@/paste'
import { baseOf, envOf, fromURL, headersOf, hostOf, keyOf } from '@/presets'
import { known, modelIn, TOKEN, type Preset } from '@/presets'
import { leave, returning, useAsked } from '@/selection'
import { lastAsked } from '@/stores/analytics'
import {
  clone,
  config,
  goneWith,
  kindsOf,
  quirks,
  remove,
  save,
  tollOf,
  unused,
  usedAt,
  usersOf,
  type Credential,
} from '@/stores/config'
import { accountHealth, rereadOf } from '@/stores/quota'
import { signing } from '@/stores/signin'
import { coolingOf, isAstray, isKeyRefused, isUnproxied, reset } from '@/stores/state'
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

const HEADERS =
    'One Name: value per line, on every request. {key} and {model} are filled in; one with no value is not sent.',
  EXTRA = "Merged into the outgoing body. A value overrides the client's; null removes the field.",
  SIGN_IN = 'Where the account is signed in to, by a code taken to a browser. A preset fills these.'

// Any of these, changed, may be what mends it.
const SETTINGS = ['proxy', 'headers', 'env', 'dir', 'driver', 'ready', 'sandbox', 'image'] as const

// The credential to edit; one without an id is made. The form is its own copy from then on.
// isNew: it was just made. What comes next is its models, once it is signed in where it has to be.
const props = defineProps<{ item: Credential; isNew?: boolean }>()
const emit = defineEmits<{ saved: [id: string]; copy: [Credential] }>()
const router = useRouter()

const form = edit(() => props.item)

const isProcess = computed(() => form.method !== 'http')
const cli = computed(() => (isProcess.value ? cliOf(props.item) : undefined))

const isSignedOut = props.item.auth === 'oauth' && !props.item.oauth?.expires

// A script or a terminal program has no list of models: one is named by hand.
const isListless = ['script', 'tmux'].includes(props.item.method)

const isToken = (line: string) => line.startsWith(`${TOKEN}=`)
const hasToken = computed(() => props.item.env.split('\n').some(isToken))

const isToSignIn = !!cli.value && !hasToken.value

const isShown = ref(false),
  isImporting = ref(props.isNew && !isToSignIn && !isSignedOut && !isListless),
  isAtTerminal = ref(props.isNew && isToSignIn),
  isSigningUp = ref(isAtTerminal.value), // the login is typed when it is what was asked for
  logins = ref(0),
  isSigningIn = ref(props.isNew && isSignedOut),
  trial = ref<{ credential: string; upstream: string } | null>(null)

// What fails of it, each with its remedy.
const cooling = computed(() => (health.value.cooling ? coolingOf(props.item.id) : []))

const isSignedIn = computed(() => !!props.item.oauth?.expires)
const health = computed(() => accountHealth(props.item.id))

// Where a request goes, as the server puts it together: the query of a base stays at the end.
const whole = computed(() => {
  const [base, query] = baseOf(form.baseURL).split('?')
  const path = PATHS[form.apis[0] ?? 'chat'] ?? `/${form.apis[0]}`

  return [base + path, query].filter(Boolean).join('?')
})

// By name: a header can hold a secret.
function isProxy(text: string) {
  const said = text.trim()
  const url = said.includes('://') ? said : `http://${said}`
  return !said || (/^(https?|socks5h?):\/\/[^\s/]+\/?$/.test(url) && URL.canParse(url))
}

// misnamed is what is wrong with the first header that no server would take.
function misnamed(text: string) {
  const lines = headersOf(text).split('\n')
  const bad = lines.find(l => l.trim() && !/^\s*[\w!#$%&'*+.^`|~-]+\s*:/.test(l))
  return bad && `Not a header: ${bad.trim()}. They go like X-Title: gyrouter`
}

const headers = computed(() => {
  const lines = form.headers.split('\n').filter(h => h.trim())
  return lines.map(h => h.split(':')[0])
})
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

// A hosted preset leaves only the key to give; a server of one's own has an address to check, and
// so has one that is not found where it was.
const isLost = cooling.value.some(c => isAstray(c.message)),
  isFilled = form.baseURL.startsWith('https://') && !isLost

// A key the upstream refused is there to be pasted over, and so is the one a copy came with.
const keyField = useTemplateRef<QInput>('keyField')
const isRefused = computed(() => health.value.cooling?.class === 'auth')

function offerKey() {
  const { id, baseURL } = props.item
  if (isRefused.value || (!id && baseURL && form.preset && form.key)) keyField.value?.select()
}

onMounted(offerKey)

function addModels() {
  if (isListless) void router.push(`/models?new=${props.item.id}`)
  else isImporting.value = true
}

// Only what is saved can sign in. A new one begins to by itself, in the form it gets once saved.
async function isSaved() {
  const isNew = !props.item.id
  if (!isNew && !changes.value.length) return true
  if (!(await editor.value!.validate())) return false

  await keep(true)
  return !isNew && !changes.value.length
}

async function signInSaved() {
  if (await isSaved()) isSigningIn.value = true
}

async function toggleTerminal() {
  if (isAtTerminal.value || (await isSaved())) isAtTerminal.value = !isAtTerminal.value
}

// What is in the form is what is to be asked for its models, so it is saved first.
async function importSaved() {
  if (!changes.value.length) return addModels()
  if (!(await editor.value!.validate())) return

  isMending = true // the import follows the save
  await keep()
}

onMounted(() => props.isNew && isListless && !isToSignIn && addModels())

useAsked(() => void nextTick(() => keyField.value?.select()), 'key')

// ?address in the address, where nothing was found at the one it has.
const urlField = useTemplateRef<QInput>('urlField'),
  isAstrayed = ref(false)

useAsked(() => {
  isAstrayed.value = true
  void nextTick(() => urlField.value?.select())
}, 'address')

// A list that did not come is asked for again once what was wrong with the credential is saved.
let isMending = false

// ?limit in the address, as a request turned away for it has it, begins there.
const isAtLimit = ref(false)
useAsked(() => (isAtLimit.value = true), 'limit')

// ?proxy in the address, where the proxy is at fault.
const isAtProxy = ref(cooling.value.some(c => isUnproxied(c.message)))
useAsked(() => (isAtProxy.value = true), 'proxy')

// ?signin in the address, as a refused credential's button has it, starts with the login.
useAsked(() => void signIn(), 'signin')

async function signIn() {
  if (!isProcess.value) {
    isSigningIn.value = true
    return
  }

  if (!(await isSaved())) return

  isSigningUp.value = !!cli.value
  isAtTerminal.value = true
  logins.value++ // a terminal already open starts afresh, to have the login typed
}

// A token in the environment would be taken before the login just made.
async function loggedIn(byLogin: boolean) {
  if (byLogin && hasToken.value) {
    const env = props.item.env.split('\n').filter(line => !isToken(line))
    const isSaved = await attempt(() => save('credentials', { ...props.item, env: env.join('\n') }))
    if (!isSaved) return
  }

  await signedIn()
}

// What kept it from answering may have been that it was missing.
async function installed() {
  if (cooling.value.length) await attempt(() => reset(props.item.id))
}

async function signedIn() {
  isAtTerminal.value = false
  rereadOf(props.item.id)

  if (!(await attempt(() => reset(props.item.id)))) return

  if (isMending || !users.value.length) addModels()
  else test()
}

function signInClosed() {
  isSigningIn.value = false
  if (signing.isOver && !signing.failure) void signedIn()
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
  if (cooling.value.some(c => isAstray(c.message))) isAstrayed.value = true
}

watch(isAtTerminal, isOpen => {
  if (!isOpen) isSigningUp.value = false
})

async function keep(isSignInNext = false) {
  let id = ''
  if (!isProcess.value) {
    const proxy = form.proxy.trim()
    form.proxy = !proxy || proxy.includes('://') ? proxy : `http://${proxy}`

    Object.assign(form, { key: keyOf(form.key), baseURL: baseOf(form.baseURL) })
    form.headers = headersOf(form.headers)
    follow()
  } else {
    form.name = form.name.trim() || props.item.name
    form.env = envOf(form.env)
  }

  const { item } = props,
    isNewKey = !!item.id && form.key !== item.key,
    isMoved = !!item.id && (form.baseURL !== item.baseURL || form.command !== item.command),
    isAltered = SETTINGS.some(f => form[f] !== item[f]),
    isMended = isNewKey || isMoved || (cooling.value.length > 0 && isAltered)

  const send = async (sent: Credential) => (id = await save('credentials', sent))
  if (!(await store(form, props.item.id, send, `${form.name} saved`))) return

  emit('saved', id)
  if (isNewKey || isMoved) rereadOf(id)
  if (isMended && !(await attempt(() => reset(id)))) return

  if (isSignInNext) return
  if (isMending) isImporting.value = true
  else if (isMended) test()
}

// A vendor's example, pasted into a field of a new credential, fills in the others as well.
function fillIn(e: ClipboardEvent) {
  const text = e.clipboardData?.getData('text').trim() ?? '',
    said = !props.item.id && /\s/.test(text) && fromURL(text)
  if (!said) return

  e.preventDefault()
  wanted.value = modelIn(text)
  Object.assign(form, said, { name: form.name || said.name, key: said.key || form.key })
}

// One without a name is called by its address, and one that is goes on to be.
function follow() {
  const { id, name, baseURL } = props.item,
    now = hostOf(form.baseURL),
    isCalledByIt = form.name === name && name === hostOf(baseURL) && now !== name
  if (!now || (form.name.trim() && !isCalledByIt)) return

  const others = config.credentials.filter(c => c.id !== id)
  form.name = unused(now, others)
}

// The copy of a signed-in account is for another one, not signed in yet. A CLI's login is in its
// home, or a token in its environment.
function another() {
  const name = unused(form.name, config.credentials)
  const made = { ...clone(form), id: '', name, parked: false }
  delete made.oauth?.expires

  if (cli.value) {
    const env = made.env.split('\n').filter(line => !isToken(line))
    Object.assign(made, { env: env.join('\n'), dir: '' })
  }

  return made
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

// What was put right in the form is what is to be tried. A new key is tested as it is saved.
const editor = useTemplateRef<QForm>('editor')

async function testSaved() {
  if (!(await editor.value!.validate())) return

  if (changes.value.length) await keep()
  if (!changes.value.length && !trial.value && !isImporting.value) test()
}

const users = computed(() => usersOf(props.item.id))

async function drop() {
  const { id, name, key } = props.item,
    own = key ? ' Its key goes with it.' : '',
    tile = config.trackers.some(t => t.credential === id) ? ' Its quota tile goes too.' : ''

  const lost = [...goneWith(id)]
  const toll = async () =>
    own + tollOf(id, [], lost.length ? await lastAsked('models', lost) : '') + tile

  const gone = returning(router, { id }, () => remove('credentials', id))
  if (await erase(name, gone, toll)) await leave(router, {})
}
</script>

<style lang="sass" scoped>
// those that take a second line stay clear of whose they are
.dialects
  flex-wrap: wrap
  gap: 4px 16px
  padding-left: 80px

  > .dim
    width: 64px
    margin-left: -80px

@media (min-width: 761px)
  .connection
    grid-template-columns: minmax(0, 280px) minmax(0, 1fr)
</style>
