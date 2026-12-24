import { copyToClipboard, Dialog, Notify } from 'quasar'

let refusals: (() => void)[] = [] // each takes one off the screen

// attempt runs what the user asked for and says how it went: the server's refusal in its
// own words, or the given word that it is done. It answers whether it went through. A refusal
// comes at the top, where no keyboard is over it, and the rest below, clear of the buttons. What
// is done takes the refusals before it away.
export async function attempt(action: () => Promise<unknown>, done?: string) {
  try {
    await action()
  } catch (e) {
    const { message } = e as Error
    const timeout = Math.max(3000, message.length * 60) // to be read
    refusals.push(Notify.create({ type: 'negative', position: 'top', message, timeout }))
    return false
  }

  if (done) {
    for (const dismiss of refusals) dismiss()
    refusals = []
    Notify.create({ message: done })
  }

  return true
}

export function copy(text: string, what: string) {
  const put = () =>
    copyToClipboard(text).catch(() => {
      throw new Error('The browser did not let it be copied')
    })

  return attempt(put, `${what} copied`)
}

// Quasar's own is a bare word.
const cancel = { label: 'Cancel', color: undefined }

// asked asks for a line of text, beginning from the one there is; nothing is no answer.
export async function asked(message: string, model: string, ok: string) {
  return (await prompted(message, { model }, ok))?.trim()
}

export function askedPassword(message: string) {
  return prompted(message, { model: '', type: 'password' }, 'Sign in')
}

function prompted(message: string, prompt: { model: string; type?: 'password' }, ok: string) {
  const isValid = (said: string) => said.trim() !== ''

  // What is there is to be typed over, but not what was typed: coming back to the window is a
  // focus too.
  const onFocus = (e: Event) => {
    const field = e.target as HTMLInputElement
    if (field.value === prompt.model) field.select()
  }

  return new Promise<string | undefined>(resolve => {
    const dialog = Dialog.create({
      message,
      prompt: { ...prompt, isValid, onFocus, outlined: true, dense: true },
      cancel,
      ok: { label: ok, color: 'dark' },
    })

    dialog.onOk(resolve)
    dialog.onDismiss(() => resolve(undefined))
  })
}

// confirmed asks before something that cannot be taken back.
export function confirmed(message: string, ok: string) {
  return new Promise<boolean>(resolve => {
    const asked = Dialog.create({ message, cancel, ok: { label: ok, color: 'dark' } })

    asked.onOk(() => resolve(true))
    asked.onDismiss(() => resolve(false))
  })
}
