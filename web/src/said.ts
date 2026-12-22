// What a request asked and what came back, in words, from its kept bodies: in any of the APIs,
// whole or as a stream, and as far as it goes where a long body lost its middle.

type Block = {
  type?: string
  role?: string
  text?: string
  refusal?: string
  content?: unknown
  name?: string
  input?: unknown // a call's in messages, or a custom tool's
  arguments?: string // and in responses
}

type ToolCall = {
  index?: number
  function?: { name?: string; arguments?: string }
  custom?: { name?: string; input?: string }
}

type Message = { content?: unknown; refusal?: string; tool_calls?: ToolCall[] }
type Choice = {
  index?: number
  message?: Message
  delta?: Message
  text?: string
  finish_reason?: string | null
}

type Response = { output?: Block[]; incomplete_details?: { reason?: string } | null }

type Sent = { messages?: Block[]; input?: string | (string | Block)[]; prompt?: string }

// Event is a whole answer or one event of a stream.
type Event = Response & {
  type?: string
  stop_reason?: string | null
  choices?: Choice[]
  content?: Block[]
  content_block?: Block
  response?: Response
  delta?: string | { text?: string; partial_json?: string; stop_reason?: string | null }
}

export type Call = { name: string; input: string }

const WORDS = ['response.output_text.delta', 'response.refusal.delta']
const LIMITS = ['length', 'max_tokens', 'max_output_tokens']
const CUT = /^… \d+ bytes …$/m

function parsed<T>(json: string): T | undefined {
  try {
    return JSON.parse(json) as T
  } catch {
    return undefined
  }
}

function textOf(content: unknown): string {
  if (typeof content === 'string') return content
  if (!Array.isArray(content)) return ''

  const parts = content as (string | Block | null)[]
  return parts
    .map(p => (typeof p === 'string' ? p : (p?.text ?? p?.refusal)))
    .filter(Boolean)
    .join('\n')
}

// objectAt is the text of the JSON object that begins at i, or nothing if it is not whole.
function objectAt(s: string, i: number) {
  let depth = 0,
    isQuoted = false

  for (let j = i; j < s.length; j++) {
    const c = s[j]

    if (c === '\\') j++
    else if (c === '"') isQuoted = !isQuoted
    else if (isQuoted) continue
    else if (c === '{') depth++
    else if (c === '}' && !--depth) return s.slice(i, j + 1)
  }
}

// turnsAfterCut finds the messages that are whole in what follows the cut. What is inside one,
// such as the arguments of a call, is not looked into.
function turnsAfterCut(body: string) {
  const tail = body.split(CUT)[1] ?? ''
  const turns: Block[] = []
  let end = 0

  for (const { index } of tail.matchAll(/\{\s*"(?:role|type|content|id)"/g)) {
    const object = index >= end && objectAt(tail, index)
    if (!object) continue

    end = index + object.length
    turns.push(parsed<Block>(object) ?? {})
  }

  return turns
}

// asked is what the user said last: past the results of tools, which go by the same role.
export function asked(body = '') {
  const sent = parsed<Sent>(body)
  const turns = sent ? (sent.messages ?? sent.input ?? sent.prompt ?? '') : turnsAfterCut(body)
  if (typeof turns === 'string') return turns
  if (!Array.isArray(turns)) return '' // refused for it

  const said = turns.map(t => (typeof t === 'string' ? t : t.role === 'user' && textOf(t.content)))
  return said.findLast(Boolean) || ''
}

// events is a whole answer, or those of a stream. Of a whole one that was cut nothing can be read.
function events(body: string): Event[] {
  if (body.trimStart().startsWith('{')) return [parsed<Event>(body) ?? {}]

  return body.split(/\r?\n\r?\n/).map(event => {
    if (CUT.test(event)) return { type: 'cut' }

    const data = event.split(/\r?\n/).filter(l => l.startsWith('data:'))
    return parsed<Event>(data.map(l => l.slice(5)).join('\n')) ?? {}
  })
}

export function answered(body = '') {
  let text = '',
    calls: Call[] = [],
    isShort = false, // it met the limit on its tokens
    open: Call | undefined // the call of messages whose input is on its way

  function called(name = '', input = '') {
    open = { name, input }
    calls.push(open)
  }

  function block(b: Block) {
    if (b.type === 'tool_use') called(b.name, JSON.stringify(b.input))
    else if (b.type === 'function_call') called(b.name, b.arguments)
    else if (b.type === 'custom_tool_call') called(b.name, String(b.input))
    else if (b.type === 'message') text += textOf(b.content)
    else if (b.type === 'text') text += b.text ?? ''
  }

  for (const e of events(body)) {
    // What follows the cut may belong to a call that began inside it.
    if (e.type === 'cut') {
      const last = calls.at(-1)
      if (last) last.input += ' … '
      else text += ' … '
      open = undefined
    }

    const choice = e.choices?.find(c => !c.index)
    const message = choice?.message ?? choice?.delta
    text += textOf(message?.content) || message?.refusal || choice?.text || ''

    for (const c of message?.tool_calls ?? []) {
      const call = (calls[c.index ?? calls.length] ??= { name: '', input: '' })
      call.name += c.function?.name ?? c.custom?.name ?? ''
      call.input += c.function?.arguments ?? c.custom?.input ?? ''
    }

    const stop = typeof e.delta === 'object' ? e.delta.stop_reason : e.stop_reason
    const why = (e.response ?? e).incomplete_details?.reason
    isShort ||= [choice?.finish_reason, stop, why].some(r => LIMITS.includes(r ?? ''))

    if (Array.isArray(e.content)) e.content.forEach(block)
    if (Array.isArray(e.output)) e.output.forEach(block)

    // In a stream a block begins empty, and what it holds follows.
    if (e.content_block?.type === 'tool_use') called(e.content_block.name)

    if (typeof e.delta === 'object') {
      text += e.delta.text ?? ''
      if (open) open.input += e.delta.partial_json ?? ''
    }

    if (typeof e.delta === 'string' && WORDS.includes(e.type ?? '')) text += e.delta

    // A stream of responses ends by saying it all again, cut or not.
    if (e.response?.output?.length) {
      text = ''
      calls = []
      e.response.output.forEach(block)
    }
  }

  return { text, calls: calls.filter(c => c?.name), isShort }
}
