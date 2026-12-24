const MOST = 500_000 // bytes, past what most models take

// Excel saves its CSV in Windows-1252, or in UTF-16 behind a byte order mark.
function decoded(bytes: ArrayBuffer) {
  const [a, b] = new Uint8Array(bytes)
  if (a === 0xff && b === 0xfe) return new TextDecoder('utf-16le').decode(bytes)
  if (a === 0xfe && b === 0xff) return new TextDecoder('utf-16be').decode(bytes)

  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    return new TextDecoder('windows-1252').decode(bytes)
  }
}

// quoted is a text file as a part of a message: its name, and what it holds in a fence that
// nothing in it can close.
export async function quoted(file: File) {
  if (file.size > MOST) throw new Error(`${file.name} is over 500 kB`)

  const held = decoded(await file.arrayBuffer())
  if (held.includes('\0')) throw new Error(`${file.name} is not text, and only text is read here`)

  let fence = '```'
  while (held.includes(fence)) fence += '`'

  const kind = /\.(\w+)$/.exec(file.name)?.[1] ?? ''
  return `${file.name}\n\n${fence}${kind}\n${held.trimEnd()}\n${fence}\n`
}
