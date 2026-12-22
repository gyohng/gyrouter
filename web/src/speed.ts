// Speeds are drawn on a log scale, five bands to a tenfold: 1, 1.6, 2.5, 4, 6.3, 10, 16, …
// tokens a second. A band is the whole number of fifths of a decade below a speed.
const PER_DECADE = 5

export function scale(speed: number) {
  return Math.log10(speed) * PER_DECADE
}

export function band(speed: number) {
  return Math.floor(scale(speed))
}

// The lowest speed in a band.
export function edge(band: number) {
  return 10 ** (band / PER_DECADE)
}

export function isDecade(band: number) {
  return band % PER_DECADE === 0
}

// The bands a list of speeds needs: from the slowest to the fastest, a hundredfold at the least.
// Anything under a token a second shares the lowest band.
export function bandsOf(speeds: number[]) {
  const all = speeds.map(band)
  const lo = Math.max(Math.min(...all), 0),
    hi = Math.max(...all, lo + 2 * PER_DECADE - 1)

  return { lo, hi }
}

// The speed a share p of the sorted list is at or below, by nearest rank.
export function percentile(sorted: number[], p: number) {
  return sorted[Math.max(Math.ceil(p * sorted.length) - 1, 0)] ?? 0
}

// How many of the speeds fall in each band from lo to hi.
export function spread(speeds: number[], lo: number, hi: number) {
  const counts = Array<number>(hi - lo + 1).fill(0)
  for (const s of speeds) counts[Math.min(Math.max(band(s), lo), hi) - lo]!++

  return counts
}
