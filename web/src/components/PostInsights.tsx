import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChartColumn, ChevronDown } from 'lucide-react'
import { call } from '../lib/api'
import { cx, shiftDay } from '../lib/format'
import { t } from '../lib/i18n'
import type { Interactions, PostInsights, Reach } from '../lib/types'
import { DayChart, type Series } from './DayChart'

export function reachSeries(reach: (Reach | undefined)[]): Series[] {
  return [
    { label: t.insights.followers, color: 'var(--color-chart-1)', values: reach.map((r) => (r ? (r.visitors ?? 0) - (r.non_followers ?? 0) : null)) },
    { label: t.insights.nonFollowers, color: 'var(--color-chart-2)', values: reach.map((r) => (r ? (r.non_followers ?? 0) : null)) },
  ]
}

// Quotes are too few for a part of their own.
export function replyTotal(n: Interactions): number {
  return n.replies + n.quotes
}

export function describeInteractions(n: Interactions): string {
  const replies = replyTotal(n)
  return [replies && t.insights.countReplies(replies), n.reactions && t.insights.countReactions(n.reactions)].filter(Boolean).join(' · ')
}

const minDays = 14
const maxDays = 90

// How one of the owner's posts is doing, under the post itself.
export function PostInsightsLine({ url }: { url: string }) {
  const [open, setOpen] = useState(false)
  const query = useQuery({ queryKey: ['insights', 'post', url], queryFn: () => call<PostInsights>('insights_post_get', { url }) })
  const data = query.data
  if (!data) return null
  const { visitors = 0, non_followers = 0, requests } = data.reach
  const byDay = new Map(data.days.map((d) => [d.day, d]))
  const first = data.days[0]?.day ?? data.today
  const days: string[] = []
  for (let day = data.today; days.length < maxDays && (days.length < minDays || day >= first); day = shiftDay(day, -1)) days.unshift(day)
  return (
    <div className="border-b border-line">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center gap-2 px-4 py-2.5 text-left text-[13px] text-muted transition-colors hover:bg-sunken/50"
      >
        <ChartColumn className="size-4 shrink-0" />
        <span className="min-w-0 flex-1 truncate">
          {t.insights.postReach(visitors, non_followers, (n) => (
            <b className="font-semibold text-ink">{n}</b>
          ))}
        </span>
        <ChevronDown className={cx('size-4 shrink-0 transition-transform', open && 'rotate-180')} />
      </button>
      {open && (
        <div className="px-4 pt-1 pb-4">
          <DayChart
            days={days}
            aside={t.insights.countRequests(requests)}
            series={reachSeries(days.map((day) => byDay.get(day)?.reach ?? (day < first ? undefined : { requests: 0 })))}
            note={(i) => describeInteractions(byDay.get(days[i])?.interactions ?? { replies: 0, quotes: 0, reactions: 0 })}
          />
        </div>
      )}
    </div>
  )
}
