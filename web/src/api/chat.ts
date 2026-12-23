import { AWAY } from '@/api/http'

// The chat page speaks to the router as any client does: a streamed Responses request, the
// one shape in which thinking always arrives the same way.

export type Asked = {
  model: string
  stream: true
  instructions?: string
  input: { role: string; content: string }[]
  reasoning?: { effort?: string; summary: 'auto' }
}

type Answer = {
  usage?: {
    input_tokens: number
    output_tokens: number
    input_tokens_details?: { cached_tokens?: number }
    output_tokens_details?: { reasoning_tokens?: number }
  }
  incomplete_details?: { reason?: string }
  error?: { message: string }
}

const LOST = { done: true, value: undefined } as const

export type ChatEvent = {
  type: string
  delta?: string
  item?: { type: string }
  response?: Answer
  message?: string
  error?: { message: string }
}

// ask streams the answer to one request, event by event. The session keeps a conversation on
// the account that has it cached. began is told when the request began, by which the log has it.
// A connection lost on the way ends the events early.
export async function* ask(
  asked: Asked,
  session: string,
  signal: AbortSignal,
  began: (at: number) => void
) {
  let res: Response, refusal: { error: string | { message: string } } | undefined

  // While the server is away nobody answers, or a proxy in front of it does, and not in JSON.
  try {
    res = await fetch('/api/chat', {
      method: 'POST',
      headers: { 'x-session-id': session },
      body: JSON.stringify(asked),
      signal,
    })
    if (!res.ok) refusal = (await res.json()) as typeof refusal
  } catch {
    throw new Error(AWAY)
  }

  began(Number(res.headers.get('x-gyrouter-began')))

  if (refusal) {
    const { error } = refusal
    throw new Error(typeof error === 'string' ? error : error.message)
  }

  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader()
  let rest = ''

  for (;;) {
    const { done, value } = await reader.read().catch(() => LOST)
    if (done) return

    const lines = (rest + value).split('\n')
    rest = lines.pop()!

    for (const line of lines) {
      if (/^data: ?\{/.test(line)) yield JSON.parse(line.slice(5)) as ChatEvent
    }
  }
}
