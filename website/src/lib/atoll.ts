// Draws an atoll as a nautical chart does: from the height of the ground, with
// lines that join points of equal depth. Runs only when the site is built.
import { contours } from 'd3-contour'

export interface Island {
  /** Where its middle is on the ring, in degrees clockwise from the right. */
  at: number
  /** Half its length, in degrees. */
  half: number
  height: number
}

interface Chart {
  /** The drawn area: left, top, width and height. */
  box: [number, number, number, number]
  /** The ring that the islands lie on. */
  ring: { cx: number; cy: number; rx: number; ry: number }
  islands: Island[]
  /** How wide the islands are, across the ring. */
  width: number
  /** The distance between lines, which grows a little with depth. */
  gap: number
  lines: number
  /** The size of one cell of the ground. Smaller is finer, and a larger file. */
  step: number
}

const shore = 26
const shallow = 4

export function chart({ box: [left, top, w, h], ring, islands, width, gap, lines, step }: Chart) {
  const { cx, cy, rx, ry } = ring
  const cols = Math.ceil(w / step) + 1
  const rows = Math.ceil(h / step) + 1
  let ground = Array.from({ length: cols * rows }, (_, i) => {
    const x = left + (i % cols) * step
    const y = top + Math.floor(i / cols) * step
    const angle = Math.atan2((y - cy) / ry, (x - cx) / rx)
    const k = Math.hypot((x - cx) / rx, (y - cy) / ry)
    const bent = 1 + 0.04 * Math.sin(2 * angle + 0.7) + 0.028 * Math.sin(3 * angle + 2) + 0.012 * Math.sin(6 * angle + 1)
    // Roughly the distance from the ring; negative in the lagoon.
    const d = (k - bent) * Math.min(rx, ry) * (0.6 + 0.4 * Math.min(1, k))
    let land = 0
    for (const { at, half, height } of islands) {
      const along = ((((angle * 180) / Math.PI - at + 540) % 360) - 180) / half
      const across = (d - width * 0.16 * Math.sin(along * 1.6 + at)) / (width * (0.62 + 0.16 * Math.sin(at)))
      land += height * Math.exp(-(Math.abs(along) ** 2.6) - across ** 2)
    }
    // The lagoon stays shallow, while the sea outside gets deeper and deeper.
    const depth = d > 0 ? d : Math.min(-d * 0.9, 6 + 6 * Math.tanh(-d / 200))
    const scale = width / 41
    const bumps = 5 * Math.sin(x / (130 * scale) + 1) * Math.cos(y / (110 * scale)) + 3.5 * Math.sin(x / (61 * scale) + y / (83 * scale))
    return land * 80 - depth + bumps * scale
  })

  // Blurred, so that no line has a sharp corner.
  for (let pass = 0; pass < 5; pass++) {
    ground = ground.map((v, i) => (i % cols && (i + 1) % cols ? (ground[i - 1] + 2 * v + ground[i + 1]) / 4 : v))
    ground = ground.map((v, i) => (ground[i - cols] === undefined || ground[i + cols] === undefined ? v : (ground[i - cols] + 2 * v + ground[i + cols]) / 4))
  }

  const n = (v: number) => String(Math.round(v * 10) / 10)
  const point = (x: number, y: number) => `${n(x)} ${n(y)}`
  const field = contours().size([cols, rows])
  const path = (height: number) =>
    field
      .contour(ground, height)
      .coordinates.flat()
      .map((loop) => {
        const points = loop
          .slice(0, -1)
          .filter((_, i, all) => all.length < 40 || i % 4 === 0)
          .map(([x, y]) => [left + (x - 0.5) * step, top + (y - 0.5) * step])
        if (points.length < 5) return ''
        const middle = (i: number) => {
          const [a, b] = [points[i % points.length], points[(i + 1) % points.length]]
          return point((a[0] + b[0]) / 2, (a[1] + b[1]) / 2)
        }
        return `M${middle(points.length - 1)}${points.map(([x, y], i) => `Q${point(x, y)} ${middle(i)}`).join('')}Z`
      })
      .join('')

  const levels = Array.from({ length: lines }, (_, i) => path(shallow - gap * i * (1 + i * 0.06)))
  return { viewBox: [left, top, w, h].join(' '), land: path(shore), shallows: levels[0], lagoon: levels[1], levels }
}
