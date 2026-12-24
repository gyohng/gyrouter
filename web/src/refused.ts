// refused goes to a field with a mistake inside, if there is one, and tells whether it did: hidden,
// what was typed would be lost, or hold up a save without a word.
export function refused(inside: HTMLElement) {
  const field = inside.querySelector<HTMLElement>('.q-field--error :is(input, textarea)')
  field?.focus()

  return !!field
}
