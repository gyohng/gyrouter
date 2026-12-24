import { ref } from 'vue'
import { parse, stringify } from 'yaml'

// JSON is shown as YAML, which is easier on the eye, until it is asked for as it is.
export const isRaw = ref(false)

export function written(v: unknown) {
  if (isRaw.value) return JSON.stringify(v, null, 2)

  // Text keeps its own lines, and what occurs twice is written twice.
  const how = { lineWidth: 0, blockQuote: 'literal', aliasDuplicateObjects: false } as const
  return stringify(v, how).trimEnd()
}

// read takes JSON or YAML. JSON goes first: indented with tabs, it is no YAML. A part copied out
// of an object, "a": 1, comes without its braces.
export function read(s: string): unknown {
  const isPart = /^\s*"/.test(s)

  for (const json of isPart ? [s, `{${s.replace(/,\s*$/, '')}}`] : [s]) {
    try {
      return JSON.parse(json)
    } catch {
      continue
    }
  }

  return parse(s)
}
