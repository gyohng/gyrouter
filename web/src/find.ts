// fits is whether every word of a search is somewhere in the text: "opus 5" finds claude-opus-5-6.
export function fits(text: string, typed: string) {
  const said = text.toLowerCase(),
    words = typed.toLowerCase().split(/\s+/)

  return words.every(w => said.includes(w))
}
