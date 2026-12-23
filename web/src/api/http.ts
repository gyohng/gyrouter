export class Refused extends Error {
  status: number

  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

export const AWAY = 'gyrouter is not answering. Try again in a moment.'

// Asks to sign in again, where a session ended under an open page, and answers whether one did.
let renew = () => Promise.resolve(false)

export function onEnded(ask: () => Promise<boolean>) {
  renew = ask
}

// One call to the admin API. A body makes it a POST unless a method says otherwise; a
// refusal throws the server's own words, which are written to be shown as they are.
export async function api<T = void>(path: string, body?: unknown, method?: string): Promise<T> {
  let res: Response, answer: { error?: string }

  // While the server is away nobody answers, or a proxy in front of it does, and not in JSON.
  try {
    res = await fetch(`/api${path}`, {
      method: method ?? (body === undefined ? 'GET' : 'POST'),
      body: body === undefined ? null : JSON.stringify(body),
    })
    answer = (await res.json()) as { error?: string }
  } catch {
    throw new Error(AWAY)
  }

  // What was asked for is then done after all.
  if (res.status === 401 && path !== '/login' && (await renew())) return api(path, body, method)

  if (!res.ok) throw new Refused(answer.error ?? res.statusText, res.status)

  return answer as T
}
