// The avatar Atoll draws for someone who has not set one. A copy of palette()
// and defaultAvatar() in web/src/lib/format.ts.
function palette(domain: string): { from: number; to: number; light: number } {
  let h = 2166136261
  for (let i = 0; i < domain.length; i++) h = Math.imul(h ^ domain.charCodeAt(i), 16777619)
  h ^= h >>> 15
  h = Math.imul(h, 2246822507)
  h = (h ^ (h >>> 13)) >>> 0
  const from = h % 360
  const turn = 30 + ((h >>> 9) % 81)
  return { from, to: (from + ((h >>> 17) & 1 ? turn : 360 - turn)) % 360, light: 34 + 6 * ((h >>> 19) % 4) }
}

export function avatarColours(domain: string): [string, string] {
  const { from, to, light } = palette(domain)
  return [`hsl(${from} 52% ${light}%)`, `hsl(${to} 62% ${light + 24}%)`]
}

export function defaultAvatar(domain: string): string {
  const [from, to] = avatarColours(domain)
  return `radial-gradient(ellipse 16% 16% at 68% 30%, rgb(255 255 255 / 0.35) 96%, transparent), linear-gradient(135deg, ${from}, ${to})`
}
