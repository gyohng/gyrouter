// What a request asked and what came back, in words, from its kept bodies: in any of the APIs,
// whole or as a stream, and as far as it goes where a long body lost its middle.

type Block = {
  type?: string
  role?: string
  text?: string
  content?: unknown
  name?: string
  input?: unknown // a call's in messages
  arguments?: string // and in responses
}

type ToolCall = { index?: number; function?: { name?: string; arguments?: string } }
type Message = { content?: unknown; tool_calls?: ToolCall[] }

type Sent = { messages?: Block[]; input?: string | (string | Block)[]; prompt?: string }

// Event is a whole answer or one event of a stream.
type Event = {
  type?: string
  choices?: { message?: Message; delta?: Message; text?: string }[]
  content?: Block[]
  content_block?: Block
  output?: Block[]
  item?: Block
  delta?: string | { text?: string; partial_json?: string }
}

export type Call = { name: string; input: string }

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
    .map(p => (typeof p === 'string' ? p : p?.text))
    .filter(Boolean)
    .join('\n')
}

// objectAt is the JSON object that begins at i, unless it is not whole.
function objectAt(s: string, i: number) {
  let depth = 0,
    isQuoted = false

  for (let j = i; j < s.length; j++) {
    const c = s[j]

    if (c === '\\') j++
    else if (c === '"') isQuoted = !isQuoted
    else if (isQuoted) continue
    else if (c === '{') depth++
    else if (c === '}' && !--depth) return parsed<Block>(s.slice(i, j + 1))
  }
}

// turnsAfterCut finds the messages that are whole in what follows the cut.
function turnsAfterCut(body: string) {
  const tail = body.split(CUT)[1] ?? ''
  const starts = [...tail.matchAll(/\{\s*"(?:role|type|content|id)"/g)]

  return starts.map(m => objectAt(tail, m.index)).filter(b => !!b)
}

// asked is what the user said last: past the results of tools, which go by the same role.
export function asked(body = '') {
  const sent = parsed<Sent>(body)
  const turns = sent ? (sent.messages ?? sent.input ?? sent.prompt ?? '') : turnsAfterCut(body)
  if (typeof turns === 'string') return turns

  const said = turns.map(t => (typeof t === 'string' ? t : t.role === 'user' && textOf(t.content)))
  return said.findLast(Boolean) || ''
}

function events(body: string): Event[] {
  const whole = parsed<Event>(body)
  if (whole) return [whole]

  const lines = body.split('\n').map(l => {
    return CUT.test(l) ? { choices: [{ text: ' … ' }] } : parsed<Event>(l.replace(/^data:/, ''))
  })

  return lines.filter(e => !!e && typeof e === 'object')
}

export function answered(body = '') {
  const calls: Call[] = []
  let text = ''

  function block(b: Block) {
    if (b.type === 'tool_use') calls.push({ name: b.name ?? '', input: JSON.stringify(b.input) })
    else if (b.type === 'function_call')
      calls.push({ name: b.name ?? '', input: b.arguments ?? '' })
    else if (b.type === 'message') text += textOf(b.content)
    else if (b.type === 'text') text += b.text ?? ''
  }

  for (const e of events(body)) {
    const choice = e.choices?.[0]
    const message = choice?.message ?? choice?.delta
    text += textOf(message?.content) || choice?.text || ''

    for (const c of message?.tool_calls ?? []) {
      const call = (calls[c.index ?? calls.length] ??= { name: '', input: '' })
      call.name += c.function?.name ?? ''
      call.input += c.function?.arguments ?? ''
    }

    if (Array.isArray(e.content)) e.content.forEach(block)
    if (Array.isArray(e.output)) e.output.forEach(block)

    // In a stream a block begins empty, and what it holds follows.
    if (e.content_block?.type === 'tool_use') {
      calls.push({ name: e.content_block.name ?? '', input: '' })
    }

    if (e.type === 'response.output_item.done' && e.item?.type === 'function_call') block(e.item)
    if (e.type === 'response.output_text.delta' && typeof e.delta === 'string') text += e.delta

    if (typeof e.delta === 'object') {
      text += e.delta.text ?? ''
      const call = calls.at(-1)
      if (call) call.input += e.delta.partial_json ?? ''
    }
  }

  return { text, calls: calls.filter(Boolean) }
}
