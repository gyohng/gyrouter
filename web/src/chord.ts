import { Platform } from 'quasar'

// 'K' → "⌘K", or "Ctrl+K" off a Mac: a shortcut as its keyboard has it.
export function chord(key: string) {
  return Platform.is.mac || Platform.is.ios ? `⌘${key}` : `Ctrl+${key}`
}
