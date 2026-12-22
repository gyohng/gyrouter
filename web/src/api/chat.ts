// The chat page speaks to the router as any client does: a streamed Responses request, the
// one shape in which thinking always arrives the same way.

export type Asked = {
  model: string
  stream: true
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

export type ChatEvent = {
  type: string
  delta?: string
  item?: { type: string }
  response?: Answer
  message?: string
  error?: { message: string }
}

// ask streams the answer to one request, event by event. The session keeps a conversation on
// the account that has it cached.
export async function* ask(asked: Asked, session: string, signal: AbortSignal) {
  const res = await fetch('/api/chat', {
    method: 'POST',
    headers: { 'x-session-id': session },
    body: JSON.stringify(asked),
    signal,
  })

  if (!res.ok) {
    const { error } = (await res.json()) as { error: string | { message: string } }
    throw new Error(typeof error === 'string' ? error : error.message)
  }

  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader()
  let rest = ''

  for (;;) {
    const { done, value } = await reader.read()
    if (done) return

    const lines = (rest + value).split('\n')
    rest = lines.pop()!

    for (const line of lines) {
      if (line.startsWith('data: {')) yield JSON.parse(line.slice(6)) as ChatEvent
    }
  }
}
