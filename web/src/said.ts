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
  text?: string // of a transcription
  stop_reason?: string | null
  choices?: Choice[]
  content?: Block[]
  content_block?: Block
  item?: Block
  response?: Response
  delta?: string | { text?: string; partial_json?: string; stop_reason?: string | null }
}

export type Call = { name: string; input: string }

const WORDS = ['response.output_text.delta', 'response.refusal.delta', 'transcript.text.delta']
const LIMITS = ['length', 'max_tokens', 'max_output_tokens']
const CALLS = ['function_call', 'custom_tool_call']
// A body too long to keep whole has its middle left out of the log.
export const CUT = /^… \d+ bytes …$/m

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

// scan reads JSON from i until as many brackets have closed as opened, or to its end. It gives
// where it stopped and how many are open there: less than none when more were closed.
function scan(s: string, i: number) {
  let depth = 0,
    isQuoted = false

  for (; i < s.length; i++) {
    const c = s[i]!

    if (c === '\\') i++
    else if (c === '"') isQuoted = !isQuoted
    else if (isQuoted) continue
    else if ('{['.includes(c)) depth++
    else if ('}]'.includes(c) && !--depth) return { end: i + 1, depth }
  }

  return { end: i, depth }
}

// turnsAfterCut finds the messages that are whole in what follows the cut. One lies in a list
// in the body, so two brackets close after it; after what looks like one in the arguments of a
// call, more do.
function turnsAfterCut(body: string) {
  const tail = body.split(CUT)[1] ?? ''
  const turns: Block[] = []

  for (const { index } of tail.matchAll(/\{\s*"(?:role|type|content|id)"/g)) {
    const { end, depth } = scan(tail, index)
    if (depth || scan(tail, end).depth !== -2) continue

    turns.push(parsed<Block>(tail.slice(index, end)) ?? {})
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
    open: Call | undefined // the call being written, unless it is the text

  function write(more = '') {
    if (!more) return

    text += more
    open = undefined
  }

  function called(name = '', input = '') {
    open = { name, input }
    calls.push(open)
  }

  function block(b: Block) {
    if (b.type === 'tool_use') called(b.name, JSON.stringify(b.input))
    else if (b.type === 'function_call') called(b.name, b.arguments)
    else if (b.type === 'custom_tool_call') called(b.name, String(b.input))
    else if (b.type === 'message') write(textOf(b.content))
    else if (b.type === 'text') write(b.text)
  }

  for (const e of events(body)) {
    // What follows the cut may belong to a call that began inside it.
    if (e.type === 'cut') {
      if (open) open.input += ' … '
      else text += ' … '
      open = undefined
    }

    if (!e.type) write(e.text)

    const choice = e.choices?.find(c => !c.index)
    const message = choice?.message ?? choice?.delta
    write(textOf(message?.content) || message?.refusal || choice?.text)

    for (const c of message?.tool_calls ?? []) {
      const name = c.function?.name ?? c.custom?.name ?? ''

      // Not every upstream counts its calls: there a name begins the next.
      const at = c.index ?? Math.max(name ? calls.length : calls.length - 1, 0)
      open = calls[at] ??= { name: '', input: '' }
      open.name += name
      open.input += c.function?.arguments ?? c.custom?.input ?? ''
    }

    const stop = typeof e.delta === 'object' ? e.delta.stop_reason : e.stop_reason
    const why = (e.response ?? e).incomplete_details?.reason
    isShort ||= [choice?.finish_reason, stop, why].some(r => LIMITS.includes(r ?? ''))

    if (Array.isArray(e.content)) e.content.forEach(block)
    if (Array.isArray(e.output)) e.output.forEach(block)

    // In a stream a block begins empty, and what it holds follows.
    if (e.content_block?.type === 'tool_use') called(e.content_block.name)

    if (typeof e.delta === 'object') {
      write(e.delta.text)
      if (open) open.input += e.delta.partial_json ?? ''
    }

    if (typeof e.delta === 'string' && WORDS.includes(e.type ?? '')) write(e.delta)

    if (e.type === 'response.output_item.done' && CALLS.includes(e.item?.type ?? '')) block(e.item!)

    // A stream of responses ends by saying it all again, cut or not.
    if (e.response?.output?.length) {
      text = ''
      calls = []
      e.response.output.forEach(block)
    }
  }

  return { text, calls: calls.filter(c => c?.name), isShort }
}
