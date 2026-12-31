import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Bot } from 'lucide-react'
import { call } from '../lib/api'
import { t } from '../lib/i18n'
import type { AgentSettings } from '../lib/types'
import { Popover } from './ui'

// OwnAsk shows the owner, on their own page, that others can ask their agent.
export function OwnAsk() {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const { data } = useQuery({ queryKey: ['agent-settings'], queryFn: () => call<AgentSettings>('agent_settings_get') })
  if (!data?.proactive || data.answers.kind === 'nobody') return null
  const who = `${t.ask.answers} · ${t.audience[data.answers.kind]}`
  return (
    <Link
      to="/settings#ask"
      aria-label={t.ask.mine}
      aria-description={who}
      onPointerEnter={(event) => event.pointerType === 'mouse' && setAnchor(event.currentTarget)}
      onPointerLeave={() => setAnchor(null)}
      className="inline-flex size-9.5 shrink-0 items-center justify-center rounded-full border border-line text-soft transition-colors hover:bg-sunken"
    >
      <Bot className="size-4" aria-hidden />
      {anchor && (
        <Popover anchor={anchor} align="center" className="max-w-64 px-3 py-1.5 text-[13px] text-ink">
          {who}
        </Popover>
      )}
    </Link>
  )
}
