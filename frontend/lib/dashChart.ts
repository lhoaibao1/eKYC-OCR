// Smooth lines for the dashboard (owner approved concepts A/B, 2026-10-12): Catmull-Rom → cubic Bézier.

export type Pt = [number, number]

/** Points of a series inside w × h (top / bottom padding), scaled to `max`. */
export function toPoints(values: number[], w: number, h: number, max: number, top = 8, bottom = 4): Pt[] {
  const n = values.length
  const m = max > 0 ? max : 1
  return values.map((v, i) => [n === 1 ? w / 2 : (i * w) / (n - 1), top + (h - top - bottom) * (1 - (Number(v) || 0) / m)])
}

/** A smooth path through the points that never overshoots them (monotone cubic, Fritsch–Carlson): a day with
 *  no orders stays on the zero line instead of dipping below it. */
export function smoothPath(p: Pt[]): string {
  const n = p.length
  if (!n) return ""
  if (n === 1) return `M${p[0]![0]} ${p[0]![1]}`
  const dx: number[] = []
  const sl: number[] = []
  for (let i = 0; i < n - 1; i++) {
    dx.push(p[i + 1]![0] - p[i]![0])
    sl.push((p[i + 1]![1] - p[i]![1]) / (dx[i] || 1))
  }
  const m: number[] = [sl[0]!]
  for (let i = 1; i < n - 1; i++) m.push(sl[i - 1]! * sl[i]! <= 0 ? 0 : (3 * (dx[i - 1]! + dx[i]!)) / ((2 * dx[i]! + dx[i - 1]!) / sl[i - 1]! + (dx[i]! + 2 * dx[i - 1]!) / sl[i]!))
  m.push(sl[n - 2]!)
  let d = `M${p[0]![0].toFixed(1)} ${p[0]![1].toFixed(1)}`
  for (let i = 0; i < n - 1; i++) {
    const [x0, y0] = p[i]!
    const [x1, y1] = p[i + 1]!
    const h = dx[i]! / 3
    d += ` C${(x0 + h).toFixed(1)} ${(y0 + m[i]! * h).toFixed(1)} ${(x1 - h).toFixed(1)} ${(y1 - m[i + 1]! * h).toFixed(1)} ${x1.toFixed(1)} ${y1.toFixed(1)}`
  }
  return d
}

/** At most `max` points, each the sum of its run of values (small trend lines read better with fewer bumps). */
export function squeeze(values: number[], max = 12): number[] {
  if (values.length <= max) return values
  const size = Math.ceil(values.length / max)
  const out: number[] = []
  for (let i = 0; i < values.length; i += size) out.push(values.slice(i, i + size).reduce((a, b) => a + (Number(b) || 0), 0))
  return out
}
