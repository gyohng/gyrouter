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

// read takes JSON or YAML. JSON goes first: indented with tabs, it is no YAML.
export function read(s: string): unknown {
  try {
    return JSON.parse(s)
  } catch {
    return parse(s)
  }
}
