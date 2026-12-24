import { reactive, shallowRef, watch } from 'vue'
import { ask, type Asked, type ChatEvent } from '@/api/chat'
import { api, Refused } from '@/api/http'
import { modelOf, told } from '@/stores/config'
import { isReady, leaves, modelHealth, reset } from '@/stores/state'

export type Stats = {
  first: number // ms to the first of the answer, thinking included
  duration: number
  output: number
  input?: number // these three only once the model has counted
  cached?: number
  reasoning?: number
}

export type Turn = {
  role: 'user' | 'assistant'
  text: string
  thinking?: string
  model?: string
  effort?: string
  error?: string
  stats?: Stats
  began?: number // unix ms, by the server's clock: how the log has it
  others?: Turn[] // the other answers to the same question
  at?: number // its place among them
}

type Listed = { id: string; title: string; model: string; effort: string; updated: number }
export type Chat = Listed & { system?: string; turns: Turn[] }

// The question as it was and its place in the chat, and the draft that the edit put aside.
type Edit = { question: string; at: number; unsent: string }

// What is being written outlives a reload of the page, in the new chat too: that is `blank`.
type Choice = { model: string; effort: string }
type Kept = {
  drafts: [string, string][]
  blank: { id: string; system: string }
  picks: [string, Choice][]
  edits: [string, Edit][]
}

const NOTHING: Kept = { drafts: [], blank: { id: '', system: '' }, picks: [], edits: [] },
  unsent = sessionStorage.getItem('unsent'),
  kept = unsent ? (JSON.parse(unsent) as Kept) : NOTHING

export const chats = reactive({
  list: [] as Listed[],
  failure: '', // why the list could not be read
  drafts: new Map(kept.drafts), // what is being written, by chat
  picks: new Map(kept.picks), // the model to ask next, by chat, until it has answered
  edits: new Map(kept.edits), // whose draft is the last question, changed
  running: new Map<string, { chat: Chat; stop: AbortController }>(),
  left: new Map<string, number>(), // how far down one was being read, by chat
})

export async function loadChats() {
  try {
    chats.list = await api<Listed[]>('/chats')
    chats.failure = ''
  } catch (e) {
    chats.failure = (e as Error).message
    throw e
  }
}

// Where in a chat the words of a search are said, and the piece of text around them.
export type Found = { id: string; turn: number; text: string }

export function findChats(typed: string) {
  return api<Found[]>(`/chats/search?q=${encodeURIComponent(typed)}`)
}

// A chat being answered is the one in memory; any other is as the server has it.
export async function openChat(id: string) {
  return chats.running.get(id)?.chat ?? picked(reactive(await api<Chat>(`/chats/${id}`)))
}

// choose picks what a chat asks next. That is no change to the chat until it is asked.
export function choose(chat: Chat, to: Partial<Choice>) {
  Object.assign(chat, to)
  chats.picks.set(chat.id, { model: chat.model, effort: chat.effort })
}

function picked(chat: Chat) {
  const pick = chats.picks.get(chat.id)
  return pick && modelOf(pick.model) ? Object.assign(chat, pick) : chat
}

// A new chat goes on with the model last used, and is kept from its first message. One left
// with a draft or a pick in it is come back to.
const blank = shallowRef<Chat>()

function isLeft(id: string) {
  return !!chats.drafts.get(id) || chats.picks.has(id)
}

function isBegun(chat: Chat) {
  return chat.turns.length > 0 || chats.running.has(chat.id)
}

function unbegun() {
  const chat = blank.value
  return chat && !isBegun(chat) ? { id: chat.id, system: chat.system ?? '' } : NOTHING.blank
}

watch(
  (): Kept => ({
    drafts: [...chats.drafts].filter(([, text]) => text),
    picks: [...chats.picks],
    edits: [...chats.edits],
    blank: unbegun(),
  }),
  what => sessionStorage.setItem('unsent', JSON.stringify(what))
)

export function newChat(first = ''): Chat {
  const last = blank.value
  if (last && !isBegun(last) && (last.system || isLeft(last.id))) return last

  // It asks what was asked last, or, that being out, the last one that answers.
  const known = chats.list.filter(c => modelOf(c.model)),
    ready = known.find(c => isReady(modelHealth(modelOf(c.model)!))),
    { model, effort } = ready ?? known[0] ?? { model: first, effort: '' }

  const isKept = !last && (kept.blank.system || isLeft(kept.blank.id)),
    begun = isKept ? kept.blank : { id: Date.now().toString(36), system: '' }

  const chat = reactive({ ...begun, title: '', model, effort, updated: 0, turns: [] })
  return (blank.value = picked(chat))
}

// draftChat puts a question in the new chat, after what may stand there unsent.
export function draftChat(text: string, model: string) {
  const chat = newChat(),
    was = chats.drafts.get(chat.id)

  // The effort that stands there was chosen for another model.
  if (model !== chat.model) choose(chat, { model, effort: '' })
  chats.drafts.set(chat.id, was && was !== text ? `${was}\n\n${text}` : text)
}

// dropChat deletes a chat, and answers with how to bring it back as it was.
export async function dropChat(id: string) {
  // Another page may have deleted it already.
  const chat = await openChat(id).catch(async e => {
    await loadChats()
    throw e
  })

  const draft = chats.drafts.get(id),
    edit = chats.edits.get(id)

  stopChat(id)
  chats.running.delete(id)
  chats.drafts.delete(id)
  chats.picks.delete(id)
  chats.edits.delete(id)
  chats.list = chats.list.filter(c => c.id !== id)

  // A save still on its way would bring the chat back.
  await Promise.allSettled([saving.get(id)])

  try {
    await api(`/chats/${id}`, undefined, 'DELETE')
  } finally {
    await loadChats()
  }

  return async () => {
    await api('/chats', chat)
    if (draft) chats.drafts.set(id, draft)
    if (edit) chats.edits.set(id, edit)

    await loadChats()
  }
}

export function stopChat(id: string) {
  chats.running.get(id)?.stop.abort()
}

const saving = new Map<string, Promise<Listed>>()

// The server says when a chat was saved: the clocks of two devices may differ.
async function save(chat: Chat, turns = chat.turns) {
  const saved = api<Listed>(`/chats/${chat.id}`, { ...chat, turns }, 'PUT')
  saving.set(chat.id, saved)

  chat.updated = (await saved).updated
}

export const UNFINISHED = 'Unfinished: this is what was saved.'

// Chrome breaks off the answers under way as a page is left, and still lets it save.
let isLeaving = false
window.addEventListener('pagehide', () => (isLeaving = true))
window.addEventListener('pageshow', () => (isLeaving = false))

// An answer is saved as it grows, for a page that is left or reloaded not to lose it, and says
// of itself that there was more to come. Those that were there before stay beside it.
function saveSoFar(chat: Chat, before: Turn[]) {
  const turn = { ...chat.turns.at(-1)!, error: UNFINISHED }
  return save(chat, chat.turns.with(-1, among(turn, before)))
}

// among puts an answer after the others to its question.
function among(turn: Turn, before: Turn[]) {
  return before.length ? Object.assign(turn, { others: before, at: before.length }) : turn
}

async function keep(chat: Chat) {
  await save(chat)

  // The chat is safe by now: a list that did not come is no reason to stop.
  await loadChats().catch(() => {})
}

// An answer may end while the server restarts. It waits for it, but not for good.
async function keepAnswer(chat: Chat) {
  for (let i = 0; ; i++) {
    try {
      return await keep(chat)
    } catch (e) {
      if (e instanceof Refused || isLeaving || i === 45) throw e

      await new Promise(done => setTimeout(done, 2000))
      if (!chats.running.has(chat.id)) return // deleted meanwhile
    }
  }
}

// A chat's system prompt is kept as it is written; a new chat's, with its first message, and
// one written during an answer, with that.
export async function keepSystem(chat: Chat) {
  if (!chat.updated || chats.running.has(chat.id)) return

  await catchUp(chat, 'system')
  await keep(chat)
}

// say asks a question, after what was said or, edited, in place of the last one and its answer.
export async function say(chat: Chat, text: string) {
  const question: Turn = { role: 'user', text },
    edit = isEditing(chat) && chats.edits.get(chat.id)

  chats.edits.delete(chat.id)

  try {
    await answer(chat, question, !!edit)
  } finally {
    // What could not be said is there to be sent again: in its chat, or if that was not yet
    // begun, in the new one there is now.
    if (edit && isOf(edit, chat) && !chat.turns.includes(question)) {
      chats.edits.set(chat.id, { ...edit, unsent: chats.drafts.get(chat.id) ?? '' })
      chats.drafts.set(chat.id, text)
    } else if (!chat.turns.includes(question)) {
      const { id } = chat.updated ? chat : blank.value!
      const since = [...new Set([chat.id, id])].map(i => chats.drafts.get(i))
      chats.drafts.set(id, [text, ...since].filter(Boolean).join('\n\n'))
    }
  }
}

// A chat goes by its first line, cut by character: half an emoji is not text.
function titled(text: string) {
  const [line] = text.trim().split('\n')
  return [...line!].slice(0, 80).join('')
}

// Every answer to a question, in the order they came.
export function takes({ others = [], at = 0, ...turn }: Turn): Turn[] {
  return others.toSpliced(at, 0, turn)
}

// flip shows another answer to the question, and the chat goes on from that one.
export async function flip(chat: Chat, turn: Turn, at: number) {
  const all = takes(turn),
    { model = '', effort = '' } = all[at]!
  if (turn === chat.turns.at(-1) && modelOf(model)) choose(chat, { model, effort })

  chat.turns.splice(chat.turns.indexOf(turn), 1, { ...all[at]!, others: all.toSpliced(at, 1), at })

  if (!chat.updated || chats.running.has(chat.id)) return
  await catchUp(chat)
  await keep(chat)
}

// rouse has a model asked all the same where all that could answer for it is cooling down.
async function rouse(chat: Chat) {
  const model = modelOf(chat.model),
    health = model ? leaves(model) : []
  const cooling = health.flatMap(h => h.cooling?.key ?? [])
  if (!health.some(isReady)) await Promise.all(cooling.map(reset))
}

// retry asks for another answer to the last question, of the model now chosen.
export async function retry(chat: Chat) {
  await rouse(chat)
  await answer(chat)
}

// goOn asks for the rest of an answer that was cut short.
export async function goOn(chat: Chat) {
  await rouse(chat)
  await say(chat, 'Continue from where you stopped.')
}

export function lastQuestion(chat: Chat) {
  return chat.turns.findLastIndex(t => t.role === 'user')
}

// An edit is of the question it was begun on: the chat may have gone on elsewhere since.
export function isEditing(chat: Chat) {
  const edit = chats.edits.get(chat.id)
  return !!edit && isOf(edit, chat)
}

function isOf({ question, at }: Edit, chat: Chat) {
  return at === lastQuestion(chat) && question === chat.turns[at]?.text
}

async function answer(chat: Chat, question?: Turn, isEdited = false) {
  const { id, model, effort, title } = chat
  const turn = reactive<Turn>({ role: 'assistant', text: '', model, effort })
  let was: Turn | undefined,
    before: Turn[] = [],
    old: Turn[] = [], // the question that was edited, and its answer
    failure = '',
    saved: Promise<void> | undefined,
    timer = 0

  const stop = new AbortController()
  chats.running.set(id, { chat, stop })

  // Until the chat is known to be up to date here, nothing of it is changed or saved.
  try {
    const isNews = await catchUp(chat)
    if (isNews && (!question || isEdited))
      throw new Error('This chat went on elsewhere. Here it is now.')
  } catch (e) {
    chats.running.delete(id)
    throw e
  }

  // Stopped, or deleted, before it was asked.
  if (stop.signal.aborted) {
    chats.running.delete(id)
    return
  }

  // A phone that locks itself would cut the answer off. The lock is lost when the page is hidden.
  let awake: Promise<WakeLockSentinel | undefined> | undefined
  const wake = () => {
    if (!document.hidden) awake = navigator.wakeLock?.request('screen').catch(() => undefined)
  }
  wake()
  document.addEventListener('visibilitychange', wake)

  try {
    if (isEdited) {
      old = chat.turns.splice(lastQuestion(chat))
      if (!chat.turns.length) chat.title = ''
    }

    if (question) {
      chat.title ||= titled(question.text)
      chat.turns.push(question)
    } else if (chat.turns.at(-1)?.role === 'assistant') {
      was = chat.turns.pop()!
      before = takes(was).filter(t => t.text)
    }

    const asked: Asked = { model, stream: true, input: said(chat.turns) }
    if (chat.system?.trim()) asked.instructions = chat.system

    // A model that does not reason may refuse to be asked for a summary of it.
    const m = modelOf(model)
    if (effort || (m && told(m).reasoning)) {
      asked.reasoning = { ...(effort && { effort }), summary: 'auto' }
    }

    chat.turns.push(turn)
    if (!before.length) {
      await saveSoFar(chat, before)
      void loadChats().catch(() => {})
    }

    const done = () => (saved = undefined)
    timer = window.setInterval(() => {
      const isWorth = turn.text || !before.length
      if (isWorth && chats.running.has(id)) saved ??= saveSoFar(chat, before).then(done, done)
    }, 3000)

    await listen(
      turn,
      ask(asked, id, stop.signal, at => (turn.began = at))
    )
  } catch (e) {
    if (isLeaving) turn.error = UNFINISHED
    else if (!stop.signal.aborted) turn.error = failure = (e as Error).message
    else if (turn.text) turn.error = 'Stopped.'
  }

  clearInterval(timer)
  document.removeEventListener('visibilitychange', wake)
  void awake?.then(lock => lock?.release())
  await saved

  // The answer there was gives way only to another, not to a piece of one; thinking alone, to
  // anything but a failure. It is kept beside the new one, to be flipped back to.
  const isLost = failure ? was?.text || was?.thinking : was?.text && !turn.text
  if (isLost) chat.turns.splice(-1, 1, was!)
  else among(turn, before)

  // Deleted while it was being answered, it stays deleted.
  if (!chats.running.has(id)) return

  // Nor does an edited question replace an answer with none: it is there to be sent again.
  const isUndone = old.some(t => t.role === 'assistant' && t.text) && !turn.text && !isLeaving
  if (isUndone) {
    chat.turns.splice(-2, 2, ...old)
    chat.title = title
  }

  // It runs until it is saved, for the save of a next answer not to overtake this one.
  try {
    await keepAnswer(chat)
    chats.picks.delete(id)
  } finally {
    chats.running.delete(id)
  }

  if (failure && (!question || isUndone)) throw new Error(failure)
}

// A chat may have gone on in another tab or on another device since it was opened here.
// catchUp answers whether it had. What is ours to say, it leaves as it is here.
async function catchUp(chat: Chat, ours?: 'system') {
  await saving.get(chat.id)?.catch(() => {}) // what is ours is no news
  await loadChats()

  const there = chats.list.find(c => c.id === chat.id)
  if (!there || there.updated === chat.updated) return false

  const { turns, updated, system } = await api<Chat>(`/chats/${chat.id}`)
  Object.assign(chat, { turns, updated }, ours ? {} : { system })
  return true
}

// What is sent of a chat: the words of both sides, without the thinking or the failures.
function said(turns: Turn[]) {
  const spoken = turns.filter(t => t.text)
  return spoken.map(t => ({ role: t.role, content: t.text }))
}

async function listen(turn: Turn, events: AsyncGenerator<ChatEvent>) {
  const began = performance.now()
  let isDone = false

  for await (const e of events) {
    switch (e.type) {
      case 'response.output_text.delta':
      case 'response.refusal.delta':
        turn.text += e.delta
        break

      case 'response.reasoning_summary_text.delta':
      case 'response.reasoning_text.delta':
        turn.thinking = (turn.thinking ?? '') + e.delta
        break

      case 'response.reasoning_summary_part.added':
        if (turn.thinking) turn.thinking += '\n\n'
        break

      case 'response.output_item.added':
        if (turn.text && e.item?.type === 'message') turn.text += '\n\n'
        break

      case 'response.completed':
      case 'response.incomplete':
        isDone = true
        break

      case 'response.failed':
      case 'error':
        throw new Error(e.response?.error?.message ?? e.error?.message ?? e.message)
    }

    if (e.delta || isDone) time(turn, performance.now() - began)
    if (isDone) count(turn, e.response!)
  }

  if (!isDone) throw new Error('The answer broke off.')
  if (!turn.text) throw new Error(turn.error ?? 'The model finished without an answer.')
}

// time keeps the clock of an answer, and guesses its tokens until the model counts them.
function time(turn: Turn, now: number) {
  const output = Math.ceil((turn.text.length + (turn.thinking?.length ?? 0)) / 4)
  turn.stats = { first: turn.stats?.first ?? now, duration: now, output }
}

const CUTS: Record<string, string> = {
  max_output_tokens: 'Cut short: it reached the limit on output.',
  content_filter: 'Cut short by the content filter of the provider.',
}

function count(turn: Turn, { usage, incomplete_details: cut }: NonNullable<ChatEvent['response']>) {
  if (cut?.reason) turn.error = CUTS[cut.reason] ?? `Cut short: ${cut.reason}`
  if (!usage?.input_tokens) return // an upstream that counts nothing leaves the guess

  Object.assign(turn.stats!, {
    output: usage.output_tokens,
    input: usage.input_tokens,
    cached: usage.input_tokens_details?.cached_tokens,
    reasoning: usage.output_tokens_details?.reasoning_tokens,
  })
}

// Tokens a second, as the log reckons them: after the first, unless all came at once.
export function speed({ first, duration, output }: Stats) {
  const streamed = duration - first
  return (output * 1000) / (streamed >= 250 ? streamed : duration)
}
