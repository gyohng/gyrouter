// has is whether a word is somewhere in the text, whichever way a version is written: "gpt5.4"
// and "opus-5.5" are in gpt-5.4 and claude-opus-5-5, and "qwen-3" is in qwen3. A digit stands
// apart from another as typed.
export function has(text: string, word: string) {
  const said = plain(text),
    typed = plain(word)
  if (said.includes(typed)) return true

  const parts = typed.match(/[a-z]+|\d+|[-_. ]|[^a-z\d]/g) ?? []
  const isJoint = (a = '', b = '') => /^([a-z]\d|\d[a-z])$/.test(a.slice(-1) + b.slice(0, 1))

  const loose = parts.map((part, i) => {
    const before = parts[i - 1]
    if (/[-_. ]/.test(part)) return isJoint(before, parts[i + 1]) ? '[-_. ]?' : '[-_. ]'

    return (isJoint(before, part) ? '[-_. ]?' : '') + part.replace(/[^a-z\d]/g, '\\$&')
  })

  return new RegExp(loose.join('')).test(said)
}

// "jose" finds José.
function plain(text: string) {
  return text.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
}

// flat is plain letter for letter: a place in it is the place in the text.
export function flat(text: string) {
  return text.replace(/./gsu, c => {
    const p = plain(c)
    return p.length === c.length ? p : c
  })
}

// fits is whether every word of a search is somewhere in the text: "opus 5" finds claude-opus-5-6.
export function fits(text: string, typed: string) {
  return typed.split(/\s+/).every(w => has(text, w))
}

// exactFirst puts what goes by the very name typed before the others: "gpt-5.4" is itself, and
// not the azure/gpt-5.4 that comes before it in a list.
export function exactFirst<T>(list: T[], name: (item: T) => string, typed: string) {
  const isExact = (item: T) => plain(name(item)) === plain(typed.trim())
  return [...list.filter(isExact), ...list.filter(item => !isExact(item))]
}
