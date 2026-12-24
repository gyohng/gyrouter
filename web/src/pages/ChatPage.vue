<template lang="pug">
q-page.page(@dragover="over" @drop="dropped")
  PageBar(title="Chat" :open="chat.title")
    q-btn.lists(flat :icon="symOutlinedForum" label="Chats" @click="isListing = !isListing")
    q-btn(:icon="symOutlinedAdd" label="New chat" @click="pick()")

  .split(:class="{ editing: !isListing }")
    nav.pane(aria-label="Chats")
      header.head(v-if="chats.list.length > 5 || seek")
        q-input.grow(
          v-model="seek"
          placeholder="Find a chat"
          outlined
          dense
          @keydown.enter="pickFirst"
        )
          template(#prepend)
            q-icon(:name="symOutlinedSearch")
      .tree(v-walk)
        a(
          v-for="c in sought"
          :key="c.id"
          :aria-current="c.id === draftID() || undefined"
          :title="c.title"
          :href="`/chat?id=${c.id}`"
          @click.exact.prevent="pick(c.id, c.found)"
        )
          i.st.busy(v-if="isAnswering(c.id)")
          span.grow
            .ellipsis {{ c.title }}
            .hint.ellipsis {{ c.found?.text ?? c.model }}
          span.hint.when {{ ago(now - c.updated) }}
          q-btn.icon.small(
            flat
            :icon="symOutlinedDelete"
            :aria-label="`Delete ${c.title}`"
            @click.stop.prevent="drop(c.id, c.title)"
          )
      .empty(v-if="!chats.list.length && chats.failure")
        | {{ chats.failure }}
        q-btn(label="Try again" @click="attempt(loadChats)")
      .empty(v-else-if="!chats.list.length") Your chats are kept here.
      .empty(v-else-if="!sought.length && found.typed === seek") {{ found.error || 'No chat has that.' }}

    section.pane.talk(aria-label="Chat" :class="{ fresh: isFresh }")
      .unseen(role="status") {{ progress }}
      .turns(
        ref="turns"
        :class="{ stale: isOpening }"
        @scroll="follow"
        @wheel.passive="wheel"
        @touchmove.passive="touch"
        @pointerdown="touch"
        @keydown="touch"
        @focusin="touch"
      )
        .column
          ChatTurn(
            v-for="(t, i) in chat.turns"
            :key="`${chat.id} ${i}`"
            :class="{ replaced: isEditing(chat) && i >= lastQuestion(chat) }"
            :turn="t"
            :running="isAnswering(chat.id) && i === chat.turns.length - 1"
            :reading="!isAtEnd"
            :sought="landed === `${chat.id} ${i}`"
            @read="isAtEnd = false"
            @flip="attempt(() => flip(chat, t, $event))"
          )
            span(v-if="isWaiting && i === chat.turns.length - 1") {{ WAITS }}
            .push(v-if="!isAnswering(chat.id) || i < chat.turns.length - 1")
              q-btn.small(
                v-if="isLast(i) && t.text && t.error && modelOf(chat.model)"
                flat
                :icon="symOutlinedPlayArrow"
                label="Continue"
                title="Have it go on from where it stopped"
                @click="proceed"
              )
              q-btn.small(
                v-if="isLast(i) && modelOf(chat.model)"
                flat
                :icon="symOutlinedRefresh"
                :label="t.model === chat.model ? 'Retry' : `Retry with ${chat.model}`"
                @click="attempt(() => retry(chat))"
              )
              q-btn.icon.small(
                v-if="isLast(i) && modelOf(chat.model)"
                flat
                :icon="symOutlinedKeyboardArrowDown"
                title="Ask another model"
                aria-label="Ask another model"
              )
                ModelMenu(:models="talks" @pick="askOf")
              q-btn.small(
                v-if="isLast(i) && models.length"
                flat
                :icon="symOutlinedEdit"
                label="Edit"
                title="Change the question and ask again: ↑ in an empty message"
                @click="edit"
              )
              q-btn.small(
                v-if="t.began"
                flat
                :icon="symOutlinedReceiptLong"
                label="Log"
                title="This request in the log"
                @click="look(t.began)"
              )
              q-btn.small(
                v-if="t.text"
                flat
                :icon="symOutlinedContentCopy"
                label="Copy"
                @click="copy(t.text, 'Answer')"
              )

          q-resize-observer(:debounce="0" @resize="keepUp")
          .empty(v-if="!models.length")
            | There is no model to talk to yet.
            q-btn(color="dark" v-bind="nextStep")

        //- a phone's keyboard, or a longer message, leaves the talk less room
        q-resize-observer(:debounce="0" @resize="keepUp")
        .down(v-if="!isAtEnd")
          q-btn.icon(
            :icon="symOutlinedArrowDownward"
            title="To the end"
            aria-label="To the end"
            @click="toEnd"
          )

      .composer.column(v-if="models.length")
        GyroMark.gyro-lead(v-if="isFresh" :size="36")
        q-input(
          v-if="isDirecting"
          v-model="chat.system"
          type="textarea"
          label="System prompt"
          placeholder="How the model should behave in this chat"
          dir="auto"
          autocapitalize="sentences"
          :input-style="{ maxHeight: '25vh' }"
          :disable="isOpening"
          autogrow
          autofocus
          outlined
          dense
          @change="attempt(() => keepSystem(chat))"
        )
        .box
          q-input(
            ref="field"
            v-model="text"
            type="textarea"
            placeholder="Ask anything"
            aria-label="Message"
            dir="auto"
            autocapitalize="sentences"
            :input-style="{ maxHeight: '40vh' }"
            autogrow
            :autofocus="!isTouch || !route.query.id"
            borderless
            dense
            @paste="paste"
            @keydown.enter.exact="enter"
            @keydown.meta.enter.prevent="send"
            @keydown.ctrl.enter.prevent="send"
            @keydown.up.exact="recall"
            @keydown.esc="isRunning || isRewritten() || unedit()"
          )
          .lane
            //- where it is tight, the name of the model needs the room
            q-btn.icon(
              v-if="isTight"
              flat
              :icon="symOutlinedAdd"
              :text-color="chat.system ? 'primary' : undefined"
              aria-label="Add to the chat"
              :disable="isOpening"
            )
              q-menu(auto-close no-refocus)
                q-list(dense)
                  q-item(clickable @click="chooser?.click()")
                    q-item-section Text file
                  q-item(clickable :active="!!chat.system" @click="direct")
                    q-item-section System prompt
            q-btn.icon(
              v-if="!isTight"
              flat
              :icon="symOutlinedTune"
              :text-color="chat.system ? 'primary' : undefined"
              title="System prompt"
              aria-label="System prompt"
              :aria-expanded="isDirecting"
              @click="isDirecting = !isDirecting"
            )
            q-btn.icon(
              v-if="!isTight"
              flat
              :icon="symOutlinedAttachFile"
              :disable="isOpening"
              title="Add a text file: it can be dropped or pasted, too"
              aria-label="Add a text file"
              @click="chooser?.click()"
            )
            input(ref="chooser" type="file" multiple hidden @change="chosen")
            q-btn.pick(
              flat
              no-wrap
              :disable="isOpening"
              :title="trouble || 'Model'"
              :aria-label="`Model: ${chat.model}`"
            )
              i.st(v-if="modelOf(chat.model)" :class="modelHealth(modelOf(chat.model)!).state")
              ModelName(v-if="chat.model" :id="chat.model")
              span(v-else) Pick a model
              q-icon(:name="symOutlinedKeyboardArrowDown")
              ModelMenu(
                :models="talks"
                no-refocus
                @pick="choose(chat, { model: $event })"
                @hide="field?.focus()"
              )
            q-select.effort(
              :model-value="chat.effort"
              :options="efforts"
              :disable="isOpening"
              aria-label="Thinking effort"
              :dropdown-icon="symOutlinedKeyboardArrowDown"
              emit-value
              map-options
              options-dense
              borderless
              dense
              @update:model-value="think"
            )
            q-space
            //- mousedown.prevent: the cursor stays in the message
            q-btn.act(
              v-if="isRunning"
              :icon="symOutlinedStop"
              label="Stop"
              title="Esc"
              aria-label="Stop"
              @mousedown.prevent
              @click="stopChat(chat.id)"
            )
            q-btn.act(
              v-else
              color="dark"
              :icon="symOutlinedArrowUpward"
              label="Send"
              aria-label="Send"
              :disable="!text.trim() || !modelOf(chat.model) || isOpening"
              @mousedown.prevent
              @click="send"
            )
        .row.no-wrap.items-center(v-if="isEditing(chat)")
          p.hint.grow Sending this replaces your last question and its answer.
          q-btn.small(label="Cancel" @click="unedit")
        p.hint(v-if="trouble") {{ trouble }}
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { debounce, QInput, Screen } from 'quasar'
import {
  symOutlinedAdd,
  symOutlinedArrowDownward,
  symOutlinedArrowUpward,
  symOutlinedAttachFile,
  symOutlinedContentCopy,
  symOutlinedDelete,
  symOutlinedEdit,
  symOutlinedForum,
  symOutlinedKeyboardArrowDown,
  symOutlinedPlayArrow,
  symOutlinedReceiptLong,
  symOutlinedRefresh,
  symOutlinedSearch,
  symOutlinedStop,
  symOutlinedTune,
} from '@quasar/extras/material-symbols-outlined'
import { Refused } from '@/api/http'
import { quoted } from '@/attach'
import { attempt, copy } from '@/attempt'
import ChatTurn from '@/components/ChatTurn.vue'
import GyroMark from '@/components/GyroMark.vue'
import ModelMenu from '@/components/ModelMenu.vue'
import ModelName from '@/components/ModelName.vue'
import PageBar from '@/components/PageBar.vue'
import { erase } from '@/erase'
import { fits, flat } from '@/find'
import { ago } from '@/format'
import { gone, useAsked } from '@/selection'
import { chats, choose, dropChat, findChats, keepSystem, newChat, openChat } from '@/stores/chat'
import { UNFINISHED } from '@/stores/chat'
import { flip, goOn, isEditing, lastQuestion, loadChats, retry, say, stopChat } from '@/stores/chat'
import type { Chat, Found } from '@/stores/chat'
import { LEVELS, modelOf, talks, told } from '@/stores/config'
import { requestAt } from '@/stores/log'
import { isReady, leaves, liftsAt, modelHealth, nextStep, now, state, WAITS } from '@/stores/state'
import type { Health } from '@/stores/state'
import { vWalk } from '@/walk'

const route = useRoute(),
  router = useRouter()

const models = computed(() => talks.value.map(m => m.id))

// The first chat asks the model picked on Endpoint.
const first = () => models.value.find(id => id === localStorage.getItem('model')) ?? models.value[0]

const chat = ref<Chat>(newChat(first())),
  seek = ref(''),
  isDirecting = ref(false), // writing the system prompt
  isListing = ref(false), // on a phone, where the list and the chat take turns
  isAtEnd = ref(true)

const turns = ref<HTMLElement>(),
  field = ref<QInput>(),
  chooser = ref<HTMLInputElement>()

useAsked(what => {
  seek.value = what
  isListing.value = true
}, 'find')

// What the chats say is searched by the server, a moment after the last key.
const found = ref({ typed: '', places: [] as Found[], error: '' })

const search = debounce(async (typed: string) => {
  let places: Found[] = [],
    error = ''

  try {
    if (typed.trim()) places = await findChats(typed)
  } catch (e) {
    error = (e as Error).message
  }

  if (typed === seek.value) found.value = { typed, places, error }
}, 200)

watch(seek, search)

// By name first, then by what is said in them.
const sought = computed(() => {
  const isNamed = (c: { title: string; model: string }) =>
      fits(`${c.title} ${c.model}`, seek.value),
    named = chats.list.filter(isNamed),
    places = new Map(found.value.places.map(p => [p.id, p])),
    saying = chats.list.filter(c => seek.value && places.has(c.id) && !isNamed(c))

  return [
    ...named.map(c => ({ ...c, found: undefined })),
    ...saying.map(c => ({ ...c, found: places.get(c.id) })),
  ]
})

// a phone, or a tablet held upright, with the chats beside
const isTight = computed(() => Screen.width <= 900)

const isRunning = computed(() => chats.running.has(chat.value.id))

const isElsewhere = (id: string) => state.running.some(r => r.session === id)

// An answer that ends on another page is saved a moment later: until then it is not cut short.
const ended = ref('')
let settling = 0

watch(
  () => [chat.value.id, isElsewhere(chat.value.id)] as const,
  ([id, isOn], [was, wasOn]) => {
    if (id !== was || isOn || !wasOn) return

    ended.value = id
    clearTimeout(settling)
    settling = window.setTimeout(() => (ended.value = ''), 2000)
  }
)

// Here, or on another page.
function isAnswering(id: string) {
  const isEnding = id === ended.value && id === chat.value.id
  const isUnsaved = isEnding && chat.value.turns.at(-1)?.error === UNFINISHED

  return chats.running.has(id) || isElsewhere(id) || isUnsaved
}

// Each chat has its own draft, which can be written before the chat has come.
const text = computed({
  get: () => chats.drafts.get(draftID()) ?? '',
  set: said => void chats.drafts.set(draftID(), said),
})

function draftID() {
  return String(route.query.id ?? chat.value.id)
}

// Until the chat picked has come, the one before it is still shown, and is not to be written to.
const isOpening = computed(() => {
  const { id } = route.query
  return id ? id !== chat.value.id : chat.value.turns.length > 0
})

const isFresh = computed(() => !chat.value.turns.length && !isOpening.value)

// The last answer can be asked for anew.
function isLast(turn: number) {
  return turn === chat.value.turns.length - 1 && !isOpening.value && !isEditing(chat.value)
}

// A question may be waiting, as the policy has it, and not be thought about yet.
const isWaiting = computed(() =>
  state.running.some(r => r.session === chat.value.id && !r.credential)
)

// Why the model may not answer: what the target says that is likely to be back first, when none
// is ready. While it answers here it may be busy with just that.
const trouble = computed(() => {
  if (isRunning.value || !chat.value.model) return ''

  const model = modelOf(chat.value.model)
  if (!model) return `There is no ${chat.value.model} any more: pick another model.`

  const health = modelHealth(model)
  if (isReady(health)) return ''

  const targets = leaves(model)
  if (targets.length < 2) return (targets[0] ?? health).text

  const until = (h: Health) => (h.cooling ? liftsAt(h.cooling) : Infinity),
    [soonest] = targets.filter(h => h.state === 'cooling').sort((a, b) => until(a) - until(b)),
    next = targets.find(h => h.state === 'busy') ?? soonest ?? targets[0]!

  return `${health.text}. ${next.text}`
})

// The levels the model lists, or every one where it lists none.
const efforts = computed(() => {
  const m = modelOf(chat.value.model),
    listed = m ? told(m).efforts : {}
  const own = LEVELS.filter(l => l in listed)
  const levels = own.length ? own : LEVELS

  return [
    { label: isTight.value ? 'effort' : 'default effort', value: '' },
    ...levels.map(l => ({ label: l === 'none' ? 'no thinking' : l, value: l })),
  ]
})

// A level the model now chosen does not list is not offered, nor kept.
watch(
  efforts,
  offered => {
    if (!offered.some(o => o.value === chat.value.effort)) chat.value.effort = ''
  },
  { immediate: true }
)

// One that is no longer there is told of as on the other pages; what else went wrong is thrown on.
function deleted(e: unknown) {
  if (!(e instanceof Refused) || e.status !== 404) throw e
  gone()
  void loadChats().catch(() => {}) // its row goes too
}

// There the keyboard would cover half of a chat that is opened to be read.
const isTouch = matchMedia('(pointer: coarse)').matches

// leave remembers how far the open chat was read, for when it is come back to. Behind the list of
// a phone the talk itself would say 0.
function leave() {
  const { id } = chat.value
  if (isAtEnd.value || !turns.value) chats.left.delete(id)
  else chats.left.set(id, was.top)
}

onBeforeUnmount(leave)

// The chat the address names, or a new one.
async function show(id?: string) {
  if (route.path !== '/chat' || id === chat.value.id) return

  const next = id ? await openChat(id).catch(deleted) : newChat(first())
  if (route.query.id !== id) return
  if (!next) return void router.replace({ query: {} })

  leave()
  chat.value = next

  const top = chats.left.get(next.id)
  isAtEnd.value = top === undefined
  if (!isTouch || !next.turns.length) field.value?.focus()

  if (top === undefined) return
  await nextTick()
  turns.value!.scrollTop = top
}

watch(
  () => route.query.id as string | undefined,
  async id => {
    const isShown = await attempt(() => show(id))
    if (!isShown && id && id === route.query.id) void router.replace({ query: {} })
  },
  { immediate: true }
)

// The page shows what was said elsewhere, as it is said or once it is come back to. A chat being
// answered or changed here is left as it is until that is over.
async function refresh() {
  await loadChats()

  const open = chat.value,
    { id, updated } = open,
    there = chats.list.find(c => c.id === id)
  if (!updated || !there || there.updated === updated) return

  const isWriting = () => isRunning.value || isDirecting.value || isEditing(open),
    isOurs = () => isWriting() || open.updated !== updated
  if (isOurs()) return

  const grown = await openChat(id)
  if (chat.value === open && !isOurs()) chat.value = grown
}

function wake() {
  if (!document.hidden && state.live) void refresh().catch(() => {})
}

document.addEventListener('visibilitychange', wake)
watch(() => state.live, wake)
watch(
  [() => state.chatted, () => chats.running.size, () => isEditing(chat.value), isDirecting],
  () => chats.running.size || wake() // an answer coming here is saved every few seconds
)
onUnmounted(() => document.removeEventListener('visibilitychange', wake))

// Whichever way a chat is asked for, even the one already open, it takes over from the list.
onUnmounted(router.afterEach(() => (isListing.value = false)))

// askOf puts the last question to another model too.
async function askOf(model: string) {
  choose(chat.value, { model })
  await nextTick() // an effort it does not list is dropped

  await attempt(() => retry(chat.value))
}

function think(effort: string) {
  choose(chat.value, { effort })
  field.value?.focus()
}

// How the answer in the open chat goes, for who cannot see it come.
const progress = ref('')
watch([() => chat.value.id, isRunning], ([id, isNow], [was]) => {
  const over = id === was ? (chat.value.turns.at(-1)?.error ?? 'Answered') : ''
  progress.value = isNow ? 'Answering' : over
})

// A chat found by its words opens where they are said.
const place = ref<Found>(),
  landed = ref('') // the turn it was in

async function pick(id?: string, at?: Found) {
  landed.value = ''
  await router.push({ query: id ? { id } : {} })

  // The chat open here may have gone on elsewhere, to where the words are.
  const isBehind = at && id === chat.value.id && !chat.value.turns[at.turn]
  if (isBehind) {
    await attempt(async () => {
      const grown = await openChat(at.id)
      if (route.query.id === at.id) chat.value = grown
    })
  }

  place.value = at
}

// Until the answer to what is typed has come, the places are those of the search before.
function pickFirst() {
  const [first] = sought.value
  if (first && (!first.found || found.value.typed === seek.value)) void pick(first.id, first.found)
}

function longest() {
  return found.value.typed.split(/\s+/).toSorted((a, b) => b.length - a.length)[0]!
}

// The passage with all the words, or with the longest, which is the one the list shows.
function passage(turn: Element) {
  const { typed } = found.value,
    parts = [...turn.querySelectorAll('p, li, td, pre, h1, h2, h3, h4')]

  const having = (words: string) => parts.find(e => fits(e.textContent!, words))
  return having(typed) ?? having(longest())
}

// A question is one text, however long: the word itself is gone to, and lit as selected.
function light(question: Element) {
  const text = question.firstElementChild!.firstChild as Text,
    word = longest(),
    from = flat(text.data).indexOf(flat(word))

  if (from < 0) return question.scrollIntoView({ block: 'start' })

  getSelection()!.setBaseAndExtent(text, from, text, from + word.length)

  const el = turns.value!,
    { top } = getSelection()!.getRangeAt(0).getBoundingClientRect()
  el.scrollTop += top - el.getBoundingClientRect().top - el.clientHeight / 2
}

watch(
  [place, chat],
  async () => {
    if (place.value?.id !== chat.value.id) return

    const { turn: at } = place.value
    place.value = undefined
    if (!chat.value.turns[at]) return

    isAtEnd.value = false
    landed.value = `${chat.value.id} ${at}`
    await nextTick()

    const turn = turns.value!.firstElementChild!.children[at]!,
      part = passage(turn) ?? turn

    if (chat.value.turns[at]!.role === 'user') light(turn)
    else part.scrollIntoView({ block: part === turn ? 'start' : 'center' })
    part.animate([{ background: 'var(--accent-wash)' }, {}], { duration: 2500, easing: 'ease-in' })
    keepUp()
  },
  { flush: 'post' }
)

async function look(began: number) {
  await attempt(async () => {
    const { id } = await requestAt(began)
    await router.push({ path: '/log', query: { id } })
  })
}

async function drop(id: string, title: string) {
  const dropped = async () => {
    const restore = await dropChat(id)

    const isOpen = route.path === '/chat' && [chat.value.id, route.query.id].includes(id)
    if (isOpen) {
      const was = isListing.value
      await pick()
      isListing.value = was // the next may be deleted too
    }

    return async () => {
      await restore()
      if (isOpen && route.path === '/chat' && !route.query.id) void pick(id)
    }
  }

  await erase(`“${title}”`, dropped, '')
}

function edit() {
  const at = lastQuestion(chat.value),
    question = chat.value.turns[at]!.text

  chats.edits.set(chat.value.id, { question, at, unsent: text.value })
  text.value = question
  field.value?.focus()
}

// As in a shell, the arrow up in an empty field brings back what was said last.
function recall(e: KeyboardEvent) {
  const { length } = chat.value.turns
  if (!length || text.value || isAnswering(chat.value.id) || !isLast(length - 1)) return

  e.preventDefault()
  edit()
}

// Esc is pressed by habit: what was written anew goes only by Cancel.
function isRewritten() {
  return isEditing(chat.value) && text.value !== chats.edits.get(chat.value.id)!.question
}

function unedit() {
  if (!isEditing(chat.value)) return

  text.value = chats.edits.get(chat.value.id)!.unsent
  chats.edits.delete(chat.value.id)
}

// On a phone it breaks the line: there is no Shift+Enter there, and the arrow sends.
function enter(e: KeyboardEvent) {
  if (isTouch) return

  e.preventDefault()
  send()
}

// The menu it is picked from holds the focus until it has closed.
function direct() {
  setTimeout(() => (isDirecting.value = !isDirecting.value), 200)
}

function chosen() {
  void attach([...chooser.value!.files!])
  chooser.value!.value = '' // the same one can be chosen again
}

// Text copied out of a document can bring its picture along: it is the text that is meant.
function paste(e: ClipboardEvent) {
  const { files, types } = e.clipboardData!,
    isText = types.includes('text/plain') && [...files].every(f => f.type.startsWith('image/'))
  if (!files.length || isText) return

  e.preventDefault()
  void attach([...files])
}

function over(e: DragEvent) {
  if (e.dataTransfer?.types.includes('Files')) e.preventDefault()
}

function dropped(e: DragEvent) {
  const files = [...e.dataTransfer!.files]
  if (!files.length) return

  e.preventDefault()
  void attach(files)
}

// The files become a part of the message, to be written around.
async function attach(files: File[]) {
  await attempt(async () => {
    const read = await Promise.allSettled(files.map(quoted)),
      parts = read.flatMap(r => (r.status === 'fulfilled' ? r.value : []))
    if (parts.length) text.value = [text.value.trimEnd(), ...parts].filter(Boolean).join('\n\n')

    const refused = read.flatMap(r => (r.status === 'rejected' ? (r.reason as Error).message : []))
    if (!refused.length) return

    const more = refused.length - 3
    throw new Error(refused.slice(0, 3).join('; ') + (more > 0 ? `; and ${more} more` : ''))
  })
  field.value?.focus()
}

function send() {
  const to = chat.value,
    said = text.value

  if (!said.trim() || !modelOf(to.model) || isRunning.value || isOpening.value) return

  text.value = chats.edits.get(to.id)?.unsent ?? ''
  isAtEnd.value = true
  void router.replace({ query: { id: to.id } })
  void attempt(() => say(to, said))
}

function proceed() {
  isAtEnd.value = true
  void attempt(() => goOn(chat.value))
}

// Esc stops the answer wherever the focus is, unless it is there to close something or to clear
// a search.
function halt(e: KeyboardEvent) {
  if (e.key !== 'Escape' || document.querySelector('.q-dialog, .q-menu')) return
  if (!(e.target as Element).matches('input')) stopChat(chat.value.id)
}

window.addEventListener('keydown', halt)
onUnmounted(() => window.removeEventListener('keydown', halt))

// An answer is followed as it grows, until one scrolls up to read, and again from its end on.
// Being short of the end says nothing: a fast answer has grown on by the time a scroll is told
// of. Nor does a move up that no hand has made: the talk also shifts as the thinking folds away
// and as the field below is measured. A longer one, in a talk that is as it was, is a jump to
// what the browser's own search has found.
let was = { top: 0, height: 0 },
  touched = 0

function touch() {
  touched = Date.now()
}

// The wheel says so before the scroll does, which the next piece of the answer may outrun.
function wheel(e: WheelEvent) {
  touch()
  if (e.deltaY < 0 && turns.value!.scrollTop > 0) isAtEnd.value = false
}

function follow() {
  const { scrollTop: top, scrollHeight: height, clientHeight } = turns.value!
  const isJump = height === was.height && was.top - top > (field.value?.$el.offsetHeight ?? 0),
    isByHand = height >= was.height && Date.now() - touched < 1000,
    isUp = top < was.top && (isJump || isByHand),
    left = height - top - clientHeight

  if (isUp) isAtEnd.value = left <= 1
  else if (top !== was.top && left < 40) isAtEnd.value = true

  was = { top, height }
  if (isAtEnd.value) toEnd()
}

function keepUp() {
  const el = turns.value!
  if (!el.offsetHeight) return // behind the list

  if (el.scrollHeight - el.scrollTop - el.clientHeight <= 1) isAtEnd.value = true
  if (isAtEnd.value) toEnd()
}

function toEnd() {
  const el = turns.value!
  isAtEnd.value = true
  el.scrollTop = el.scrollHeight
  was = { top: el.scrollTop, height: el.scrollHeight }
}
</script>

<style lang="sass" scoped>
// the chats stay at the left edge, and only the talk is centred
.page
  --width: 100vw
  height: 100dvh

.split
  grid-template-columns: 260px minmax(0, 1fr)

.lists
  display: none

// as wide as a chat under it
nav .head
  padding-inline: 8px

.tree a
  height: 44px
  line-height: 18px

// how old a chat is gives its place to the button that deletes it; a finger, which points at
// nothing before it presses, finds them side by side
@media (min-width: 761px) and (hover: hover)
  .tree a
    position: relative

    .q-btn
      position: absolute
      right: 4px

    &:not(:hover, [aria-current], :focus-within) .q-btn
      opacity: 0
      pointer-events: none

    &:is(:hover, [aria-current], :focus-within) .when
      visibility: hidden

// Retry names the model, whose id can be wider than a phone
.push .q-btn
  flex: 0 1 auto
  white-space: normal
  overflow-wrap: anywhere
  line-height: 16px

  :deep(.q-btn__content)
    flex-wrap: nowrap

.talk
  display: flex
  flex-direction: column
  overflow: hidden

.turns
  flex: 1
  min-height: 0
  overflow: auto

// over the talk, and no part of its height
.down
  position: sticky
  bottom: 8px
  display: grid
  justify-content: center
  align-content: end
  height: 0

  .q-btn
    border-radius: 50%
    box-shadow: var(--float)

// a chat with nothing said yet begins in the middle, a little above it
.fresh
  justify-content: center
  padding-bottom: 12vh

  .turns
    flex: none

.gyro-lead
  justify-self: center
  margin-bottom: 8px

.column
  display: grid
  grid-template-columns: minmax(0, 1fr)
  gap: 24px
  width: 100%
  max-width: 800px
  margin: 0 auto
  padding: 24px 20px

.replaced
  opacity: 0.45

.composer
  flex: none
  gap: 8px
  padding-top: 8px

// one box for the question and what it is asked with
.box
  border-color: var(--line-strong)

  &:has(textarea:focus)
    border-color: var(--accent)
    box-shadow: 0 0 0 3px var(--accent-wash), var(--float)

  :deep(.q-textarea .q-field__native)
    padding: 12px 16px 6px

  .lane
    gap: 4px
    padding: 0 8px 8px

.pick
  flex: 0 1 auto
  min-width: 0

  :deep(.q-btn__content)
    gap: 6px
    min-width: 0

.effort
  flex: none
  padding-left: 8px

  // picked and not typed, it keeps to the size of the model beside it
  :deep(.q-field__native)
    font-size: 13px

// the name needs the room, and the menu has the folder
@media (max-width: 480px)
  .pick
    padding-inline: 6px

    :deep(.long)
      display: none

@media (max-width: 760px)
  .lists
    display: inline-flex

  .split
    display: grid
    grid-template-columns: minmax(0, 1fr)

  .pane
    overflow: auto

  .talk
    overflow: hidden

  .column
    padding-inline: 12px

  // all on one line: Send is its arrow
  .act :deep(.block)
    display: none !important // as Quasar's own .block is

  .act :deep(.on-left)
    margin: 0
</style>
