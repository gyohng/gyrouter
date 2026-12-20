export class Refused extends Error {
  status: number

  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

// One call to the admin API. A body makes it a POST unless a method says otherwise; a
// refusal throws the server's own words, which are written to be shown as they are.
export async function api<T = void>(path: string, body?: unknown, method?: string): Promise<T> {
  const res = await fetch(`/api${path}`, {
    method: method ?? (body === undefined ? 'GET' : 'POST'),
    body: body === undefined ? null : JSON.stringify(body),
  })

  const answer = (await res.json()) as { error?: string }
  if (!res.ok) throw new Refused(answer.error ?? res.statusText, res.status)

  return answer as T
}
