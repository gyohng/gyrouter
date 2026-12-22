import { reactive } from 'vue'
import { api } from '@/api/http'
import type { Credential } from '@/stores/config'

// One figure of an account: an amount used of a limit, or, with no limit, an amount by
// itself — a balance, or what was spent.
export type Quota = {
  name: string
  amount: number
  limit: number
  unit: string // % | tokens | requests | a currency
  resetAt?: number // unix ms
}

// What a tracker showed when it was last read.
export type Reading = {
  plan?: string
  quotas: Quota[]
  note?: string
  refused?: string // the account refuses for its quota where no figure shows it
  error?: string // why there is nothing to show
  at: number // unix ms
}

// Where a tracker reads from. One with a driver asks that vendor's CLI, the script asks a
// command of the operator's, and the rest ask an endpoint.
type Kind = { value: string; label: string; driver?: string }

const KINDS: Kind[] = [
  { value: 'headers', label: 'Rate-limit headers' },
  { value: 'openrouter', label: 'OpenRouter key' },
  { value: 'zai', label: 'Z.ai coding plan' },
  { value: 'kimi', label: 'Kimi coding plan' },
  { value: 'minimax', label: 'MiniMax coding plan' },
  { value: 'deepseek', label: 'DeepSeek balance' },
  { value: 'moonshot', label: 'Moonshot balance' },
  { value: 'abliteration', label: 'abliteration.ai credits' },
  { value: 'grok', label: 'Grok subscription' },
  { value: 'claude', label: 'Claude Code limits', driver: 'claude' },
  { value: 'codex', label: 'Codex limits', driver: 'codex' },
  { value: 'agy', label: 'Antigravity usage', driver: 'agy' },
  { value: 'script', label: 'Script' },
]

// The kinds that can read a credential: an endpoint's or its CLI's own, and a script
// either way.
export function kindsFor(c?: Credential) {
  const reads = (k: Kind) => (k.driver ? k.driver === c?.driver : c?.method === 'http')
  return KINDS.filter(k => k.value === 'script' || reads(k))
}

// These read what the answers passing through a credential state anyway, and ask nothing.
export const PASSING = ['headers', 'claude']

// These ask an endpoint outside the vendor's documentation, which can change without notice.
export const UNOFFICIAL = ['zai', 'kimi', 'minimax', 'grok']

const readings: Record<string, Reading> = {}, // by tracker
  reading: Record<string, boolean> = {} // the trackers being read now

export const quota = reactive({ readings, reading, loading: false })

// loadQuota shows what every tracker says; the server asks an upstream once a minute at most.
export async function loadQuota() {
  quota.loading = true

  try {
    quota.readings = await api<Record<string, Reading>>('/quota')
  } finally {
    quota.loading = false
  }
}

// readAgain asks a tracker's upstream now.
export async function readAgain(id: string) {
  quota.reading[id] = true

  try {
    quota.readings[id] = await api<Reading>(`/quota/${id}`, {})
  } finally {
    quota.reading[id] = false
  }
}
