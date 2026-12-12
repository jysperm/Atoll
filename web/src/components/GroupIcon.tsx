import { tint } from '../lib/format'
import type { Group } from '../lib/types'

export function GroupIcon({ group, size = 44 }: { group: Pick<Group, 'name' | 'icon' | 'url'>; size?: number }) {
  const shape = { width: size, height: size, borderRadius: size * 0.28 }
  if (group.icon) {
    return <img src={group.icon} alt="" style={shape} className="shrink-0 bg-sunken object-cover" />
  }
  return (
    <span
      aria-hidden
      style={{ ...shape, background: tint(group.url), fontSize: size * 0.42 }}
      className="inline-flex shrink-0 items-center justify-center font-semibold text-white"
    >
      {(group.name.match(/\p{L}|\p{N}/u)?.[0] ?? '#').toUpperCase()}
    </span>
  )
}
