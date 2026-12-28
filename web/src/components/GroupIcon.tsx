import { initial, tint } from '../lib/initial'
import type { Group } from '../lib/types'

export function GroupIcon({ group, size = 44 }: { group: Pick<Group, 'icon' | 'url'> & { name?: string }; size?: number }) {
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
      {initial(group)}
    </span>
  )
}
