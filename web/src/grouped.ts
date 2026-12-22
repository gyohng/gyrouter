// Map.groupBy, which Safari has only from 17.4 on.
export function grouped<T, K>(list: Iterable<T>, by: (item: T) => K) {
  const groups = new Map<K, T[]>()

  for (const item of list) {
    const k = by(item)
    const group = groups.get(k)

    if (group) group.push(item)
    else groups.set(k, [item])
  }

  return groups
}
