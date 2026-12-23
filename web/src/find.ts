// has is whether a word is somewhere in the text, whichever way a version is written: "gpt5.4"
// and "opus-5.5" are in gpt-5.4 and claude-opus-5-5. A digit stands apart from another as typed.
export function has(text: string, word: string) {
  const said = text.toLowerCase(),
    typed = word.toLowerCase()
  if (said.includes(typed)) return true

  const parts = typed.match(/[a-z]+|\d+|[-_. ]|[^a-z\d]/g) ?? []
  const loose = parts.map((part, i) => {
    if (/[-_. ]/.test(part)) return '[-_. ]'

    const isJoint = /^([a-z]\d|\d[a-z])$/.test((parts[i - 1]?.at(-1) ?? '') + part[0])
    return (isJoint ? '[-_. ]?' : '') + part.replace(/[^a-z\d]/g, '\\$&')
  })

  return new RegExp(loose.join('')).test(said)
}

// fits is whether every word of a search is somewhere in the text: "opus 5" finds claude-opus-5-6.
export function fits(text: string, typed: string) {
  return typed.split(/\s+/).every(w => has(text, w))
}
