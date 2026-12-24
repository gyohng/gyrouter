const MOST = 500_000 // bytes, past what most models take

// The code pages of Windows by language, where it is not 1252.
const PAGES = { 1250: 'cs hr hu pl ro sk sl', 1251: 'be bg ru uk', 1253: 'el', 1254: 'tr' }

// Excel saves its CSV in the code page of the computer, or in UTF-16 behind a byte order mark.
function decoded(bytes: ArrayBuffer) {
  const [a, b] = new Uint8Array(bytes)
  if (a === 0xff && b === 0xfe) return new TextDecoder('utf-16le').decode(bytes)
  if (a === 0xfe && b === 0xff) return new TextDecoder('utf-16be').decode(bytes)

  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    // English says nothing of the code page: the next language is asked.
    const spoken = navigator.languages.map(l => l.slice(0, 2)).find(l => l !== 'en') ?? 'en',
      page = Object.entries(PAGES).find(([, those]) => those.includes(spoken))?.[0] ?? '1252'
    return new TextDecoder(`windows-${page}`).decode(bytes)
  }
}

// quoted is a text file as a part of a message: its name, and what it holds in a fence that
// nothing in it can close.
export async function quoted(file: File) {
  const held = decoded(await file.slice(0, MOST).arrayBuffer())
  if (held.includes('\0')) throw new Error(`${file.name} is not text, and only text is read here`)
  if (file.size > MOST) throw new Error(`${file.name} is over 500 kB`)

  let fence = '```'
  while (held.includes(fence)) fence += '`'

  const kind = /\.(\w+)$/.exec(file.name)?.[1] ?? ''
  return `${file.name}\n\n${fence}${kind}\n${held.trimEnd()}\n${fence}\n`
}
