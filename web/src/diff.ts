// One field that differs between two versions of a thing.
export type Change = { path: string; was: unknown; now: unknown }

// What is zero, empty or missing is one and the same here: not set.
function isUnset(v: unknown) {
  if (typeof v === 'object' && v !== null) return !Object.keys(v).length
  return !v
}

// Lists of words are told whole; anything else is looked into, down to the fields.
function isNested(v: unknown): v is Record<string, unknown> {
  if (Array.isArray(v)) return v.some(e => typeof e === 'object')
  return typeof v === 'object' && v !== null
}

const isList = (v: unknown): v is unknown[] => Array.isArray(v)

// The same things in another order are one change, told by the places they had.
function reordered(was: unknown[], now: unknown[], path: string): Change | undefined {
  const [before, after] = [was, now].map(list => list.map(e => JSON.stringify(e))) as [
    string[],
    string[],
  ]
  if ([...before].sort().join() !== [...after].sort().join()) return

  const places = after.map(e => before.indexOf(e) + 1)
  return { path: `${path} order`, was: before.map((_, i) => i + 1), now: places }
}

// Inside extra JSON, which is sent as it is written, a zero is a zero. An effort level is on
// where it is there, whatever is sent for it.
export function diff(was: unknown, now: unknown, path = '', isLiteral = false): Change[] {
  if (!isLiteral && isUnset(was) && isUnset(now)) return []
  if (JSON.stringify(was) === JSON.stringify(now)) return []
  if (!isNested(was) || !isNested(now)) return [{ path, was, now }]

  const moved = isList(was) && isList(now) && reordered(was, now, path)
  if (moved) return [moved]

  const isInside = isLiteral || /(extra|efforts)$/.test(path)
  const steps = [...new Set([...Object.keys(was), ...Object.keys(now)])]
  return steps.flatMap(s => {
    const step = Array.isArray(now) ? String(Number(s) + 1) : s
    return diff(was[s], now[s], path ? `${path} ${step}` : step, isInside)
  })
}
