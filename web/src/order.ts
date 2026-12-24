import { byName } from '@/stores/config'

// How a table is sorted: by a column of figures, by its names, which are the column '', or, with
// none picked, as the rows came.
export type Order = { by?: string; isUp: boolean }

// arranged is the rows in that order. figure reads the picked column of a row: what is not known is
// neither the least nor the most, and comes last.
export function arranged<T>(
  rows: T[],
  { by, isUp }: Order,
  name: (row: T) => string,
  figure: (row: T, column: string) => number | undefined
) {
  if (by === undefined) return rows

  const sign = isUp ? 1 : -1
  if (!by) return rows.toSorted((a, b) => sign * byName(name(a), name(b)))

  const isKnown = (row: T) => figure(row, by) !== undefined
  const known = rows.filter(isKnown).toSorted((a, b) => sign * (figure(a, by)! - figure(b, by)!))
  return [...known, ...rows.filter(row => !isKnown(row))]
}
