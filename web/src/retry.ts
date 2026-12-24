import { reactive, ref } from 'vue'
import { Notify } from 'quasar'
import { attempt } from '@/attempt'
import { secs } from '@/format'
import { canTry, usedAt, usersOf, type Model } from '@/stores/config'
import { cooledName, reason, reset, test, type Trial } from '@/stores/state'

// What is cooling down and being asked again now, by its key.
export const retrying = reactive(new Set<string>()),
  isTryingAll = ref(false)

// What a key can be asked by: its credential and a model there; none where a hello tells
// nothing, as of a model for images.
function hello(key: string) {
  const [credential, ...model] = key.split('/')
  const isUser = (m: Model) => m.targets.some(t => `${t.credential}/${t.model}` === key),
    user = usersOf(credential!).find(isUser)
  const upstream = model.join('/') || usedAt(credential!)

  return upstream && (!user || canTry(user)) ? { credential: credential!, upstream } : undefined
}

export function canAsk(key: string) {
  return !!hello(key)
}

// An answer ends the cooldown. What cannot be asked is only let go: its next request tells.
async function again(key: string) {
  const what = hello(key)
  if (!what) return void (await reset(key))

  retrying.add(key)
  try {
    return await test(what)
  } finally {
    retrying.delete(key)
  }
}

function outcome(key: string, { status, ms, trace }: Trial) {
  if (status === 200) return `${cooledName(key)} answered in ${secs(ms)}`

  const last = trace.at(-1)
  return `${cooledName(key)} did not answer: ${reason(last?.class ?? 'server', last?.note).toLowerCase()}`
}

// tryAgain asks each now, and says in one line how it went. The rows tell the rest: one that
// answered is gone, and the others have their new wait.
export async function tryAgain(keys: string[]) {
  const isMany = keys.length > 1
  if (isMany) isTryingAll.value = true

  await attempt(async () => {
    const trials = (await Promise.all(keys.map(again))).filter(t => !!t)
    if (!trials.length) return

    const answered = trials.filter(t => t.status === 200).length
    const message = isMany
      ? `${answered} of ${trials.length} answered`
      : outcome(keys[0]!, trials[0]!)

    Notify.create({ message, ...(!answered && { type: 'warning' }) })
  })

  if (isMany) isTryingAll.value = false
}
