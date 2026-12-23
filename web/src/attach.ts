const MOST = 500_000 // bytes, past what most models take

// quoted is a text file as a part of a message: its name, and what it holds in a fence that
// nothing in it can close.
export async function quoted(file: File) {
  if (file.size > MOST) throw new Error(`${file.name} is over 500 kB`)

  const held = await file.text()
  if (/[\0\uFFFD]/.test(held))
    throw new Error(`${file.name} is not text, and only text is read here`)

  let fence = '```'
  while (held.includes(fence)) fence += '`'

  const kind = /\.(\w+)$/.exec(file.name)?.[1] ?? ''
  return `${file.name}\n\n${fence}${kind}\n${held.trimEnd()}\n${fence}\n`
}
