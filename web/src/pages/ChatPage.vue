<template lang="pug">
q-page.page
  PageBar(title="Chat")
    q-btn.lists(flat :icon="symOutlinedForum" label="Chats" @click="isListing = !isListing")
    q-btn(:icon="symOutlinedAdd" label="New chat" @click="pick()")

  .split(:class="{ editing: !isListing }")
    nav.pane(aria-label="Chats")
      .tree
        a(
          v-for="c in chats.list"
          :key="c.id"
          :aria-current="c.id === chat.id || undefined"
          :title="c.title"
          @click="pick(c.id)"
        )
          i.st.busy(v-if="chats.running.has(c.id)")
          span.grow.ellipsis {{ c.title }}
          q-btn.icon.small(
            flat
            :icon="symOutlinedDelete"
            :aria-label="`Delete ${c.title}`"
            @click.stop="drop(c.id, c.title)"
          )
      .empty(v-if="!chats.list.length") Your chats are kept here.

    section.pane.talk(aria-label="Chat")
      .turns(ref="turns" @scroll="follow")
        .column
          ChatTurn(
            v-for="(t, i) in chat.turns"
            :key="`${chat.id} ${i}`"
            :turn="t"
            :running="isRunning && i === chat.turns.length - 1"
          )
            .push(v-if="!isRunning || i < chat.turns.length - 1")
              q-btn.small(
                v-if="i === chat.turns.length - 1 && !isOpening"
                flat
                :icon="symOutlinedRefresh"
                label="Retry"
                @click="attempt(() => retry(chat))"
              )
              q-btn.small(
                v-if="t.text"
                flat
                :icon="symOutlinedContentCopy"
                label="Copy"
                @click="copy(t.text, 'Answer')"
              )

          q-resize-observer(@resize="keepUp")
          .empty(v-if="!models.length")
            | There is no model to talk to yet.
            q-btn(label="Add a model" to="/models?new")

      .composer.column
        q-input(
          ref="field"
          v-model="text"
          type="textarea"
          placeholder="Ask anything"
          aria-label="Message"
          :input-style="{ maxHeight: '40vh' }"
          autogrow
          autofocus
          outlined
          dense
          @keydown.enter.exact="enter"
        )
        .lane
          q-select.mono.grow(
            v-model="chat.model"
            :options="found"
            aria-label="Model"
            input-debounce="0"
            use-input
            fill-input
            hide-selected
            options-dense
            outlined
            dense
            @filter="search"
          )
          q-select.effort(
            v-model="chat.effort"
            :options="efforts"
            aria-label="Thinking effort"
            emit-value
            map-options
            options-dense
            outlined
            dense
          )
          q-btn(v-if="isRunning" :icon="symOutlinedStop" label="Stop" @click="stopChat(chat.id)")
          q-btn(
            v-else
            color="dark"
            :icon="symOutlinedArrowUpward"
            label="Send"
            :disable="!text.trim() || !chat.model || isOpening"
            @click="send"
          )
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { QInput } from 'quasar'
import {
  symOutlinedAdd,
  symOutlinedArrowUpward,
  symOutlinedContentCopy,
  symOutlinedDelete,
  symOutlinedForum,
  symOutlinedRefresh,
  symOutlinedStop,
} from '@quasar/extras/material-symbols-outlined'
import { attempt, confirmed, copy } from '@/attempt'
import ChatTurn from '@/components/ChatTurn.vue'
import PageBar from '@/components/PageBar.vue'
import { chats, dropChat, newChat, openChat, retry, say, stopChat, type Chat } from '@/stores/chat'
import { config, LEVELS, modelOf } from '@/stores/config'

const route = useRoute(),
  router = useRouter()

const models = computed(() => {
  const talks = config.models.filter(m => (config.kinds[m.id] || 'chat') === 'chat')
  return talks.map(m => m.id)
})

const chat = ref<Chat>(newChat(models.value[0])),
  find = ref(''),
  isListing = ref(false) // on a phone, where the list and the chat take turns

const turns = ref<HTMLElement>(),
  field = ref<QInput>()

let isAtEnd = true

const isRunning = computed(() => chats.running.has(chat.value.id))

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

const found = computed(() => models.value.filter(id => id.toLowerCase().includes(find.value)))

// The levels the model lists, or every one where it lists none.
const efforts = computed(() => {
  const listed = modelOf(chat.value.model)?.efforts ?? {}
  const own = LEVELS.filter(l => l in listed)
  const levels = own.length ? own : LEVELS

  return [
    { label: 'default effort', value: '' },
    ...levels.map(l => ({ label: l === 'none' ? 'no thinking' : l, value: l })),
  ]
})

// A level the model now chosen does not list is not offered, nor kept.
watch(efforts, offered => {
  if (!offered.some(o => o.value === chat.value.effort)) chat.value.effort = ''
})

// The chat the address names, or a new one.
async function show(id?: string) {
  if (route.path !== '/chat' || id === chat.value.id) return

  const next = id ? await openChat(id) : newChat(models.value[0])
  if (route.query.id !== id) return

  chat.value = next
  isAtEnd = true
  field.value?.focus()
}

watch(
  () => route.query.id as string | undefined,
  async id => {
    if (!(await attempt(() => show(id))) && id) pick()
  },
  { immediate: true }
)

function pick(id?: string) {
  isListing.value = false
  void router.push({ query: id ? { id } : {} })
}

async function drop(id: string, title: string) {
  if (!(await confirmed(`Delete “${title}”?`, 'Delete'))) return

  await attempt(() => dropChat(id))
  if (id === chat.value.id) pick()
}

function search(typed: string, done: (change: () => void) => void) {
  // Opened, the list is whole: what stands in the field is the choice, not a search.
  done(() => (find.value = typed === chat.value.model ? '' : typed.toLowerCase()))
}

function enter(e: KeyboardEvent) {
  if (e.isComposing) return // the end of a word in Japanese or Chinese, not of the message

  e.preventDefault()
  void send()
}

async function send() {
  const to = chat.value,
    before = to.turns.length,
    said = text.value.trim()

  if (!said || !to.model || isRunning.value || isOpening.value) return

  text.value = ''
  isAtEnd = true
  void router.replace({ query: { id: to.id } })
  await attempt(() => say(to, said))

  // What could not be said is there to be sent again.
  if (to.turns.length > before) return
  const since = chats.drafts.get(to.id)
  chats.drafts.set(to.id, since ? `${said}\n\n${since}` : said)
}

// An answer is followed as it grows, unless one has scrolled up to read.
function follow() {
  const el = turns.value!
  isAtEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 40
}

function keepUp() {
  if (isAtEnd) turns.value!.scrollTop = turns.value!.scrollHeight
}
</script>

<style lang="sass" scoped>
.page
  height: 100dvh

.split
  grid-template-columns: 260px minmax(0, 1fr)

.lists
  display: none

.tree
  grid-template-columns: minmax(0, 1fr)

.tree a
  &:not(:hover, [aria-current]) .q-btn:not(:focus-visible)
    opacity: 0

.talk
  display: flex
  flex-direction: column
  overflow: hidden

.turns
  flex: 1
  min-height: 0
  overflow: auto

.column
  display: grid
  grid-template-columns: minmax(0, 1fr)
  gap: 24px
  width: 100%
  max-width: 800px
  margin: 0 auto
  padding: 24px 20px

.composer
  flex: none
  gap: 8px
  padding-top: 8px

.effort
  width: 150px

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

  .tree a
    height: 44px

    .q-btn
      opacity: 1 !important

  .column
    padding-inline: 12px

  .effort
    width: 104px
</style>
