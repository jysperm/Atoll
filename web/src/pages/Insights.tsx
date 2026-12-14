import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { count, cx, formatDay, plainText, plural, shiftDay, timeAgo } from '../lib/format'
import { PostLink } from '../lib/side'
import type { InsightDay, Insights, Reach } from '../lib/types'
import { DayChart, type Series } from '../components/DayChart'
import { describeInteractions, reachSeries, replyTotal } from '../components/PostInsights'
import { Empty, ErrorNote, IconButton, Loading, PageHeader, Segmented } from '../components/ui'

type Period = '7' | '28' | '90'
type Metric = 'subscribers' | 'followers' | 'feed' | 'posts' | 'interactions'
type Sort = 'visitors' | 'interactions'

const level = (label: string, values: (number | null)[]): Series[] => [{ label, color: 'var(--color-chart-1)', values }]

interface MetricView {
  label: string
  caption?: string
  series: (days: InsightDay[], since: string) => Series[]
  line?: boolean
  aside?: (data: Insights) => string
  note?: (day: InsightDay) => string
}

const metrics: Record<Metric, MetricView> = {
  subscribers: {
    label: 'Active subscribers',
    caption: 'Got your feed in the last 7 days',
    series: (days) => level('Active subscribers', days.map((d) => d.subscribers ?? null)),
    line: true,
  },
  followers: {
    label: 'Followers',
    caption: 'Follow you publicly',
    series: (days, since) => level('Followers', days.map((d) => (d.day < since ? null : d.followers))),
    line: true,
    note: (d) => change(d),
  },
  feed: {
    label: 'Feed visitors',
    series: (days) => reachSeries(days.map((d) => d.feed)),
    aside: (data) => requests(data.feed),
  },
  posts: {
    label: 'Post visitors',
    series: (days) => reachSeries(days.map((d) => d.posts)),
    aside: (data) => requests(data.posts),
  },
  interactions: {
    label: 'Interactions',
    series: (days, since) => [
      { label: 'Replies', color: 'var(--color-chart-1)', values: days.map((d) => (d.day < since ? null : replyTotal(d.interactions))) },
      { label: 'Reactions', color: 'var(--color-chart-2)', values: days.map((d) => (d.day < since ? null : d.interactions.reactions)) },
    ],
  },
}

function requests(reach?: Reach): string {
  return reach ? plural(reach.requests, 'request') : ''
}

function change(d: { followers_gained: number; followers_lost: number }): string {
  return [d.followers_gained && `+${d.followers_gained}`, d.followers_lost && `−${d.followers_lost}`].filter(Boolean).join(' ')
}

export function InsightsPage() {
  const [period, setPeriod] = useState<Period>('28')
  // The last day shown; empty for today.
  const [until, setUntil] = useState('')
  const [metric, setMetric] = useState<Metric>('subscribers')
  const [sort, setSort] = useState<Sort>('visitors')
  const days = Number(period)
  const query = useQuery({
    queryKey: ['insights', period, until, sort],
    queryFn: () => call<Insights>('insights_get', { days, until, sort }),
    placeholderData: keepPreviousData,
  })
  const data = query.data
  const shown = metrics[metric]

  const move = (by: number) => {
    if (!data) return
    const next = shiftDay(data.to, by * days)
    setUntil(next >= data.today ? '' : next)
  }
  const reachTile = (reach?: Reach) => ({
    value: reach?.visitors === undefined ? '–' : count(reach.visitors),
    detail: reach ? (reach.visitors === undefined ? 'Only by day' : `${count(reach.non_followers ?? 0)} not following`) : '',
  })
  const tiles: [Metric, { value: string; detail: string }][] = data
    ? [
        ['subscribers', { value: data.subscribers === undefined ? '–' : count(data.subscribers), detail: '' }],
        ['followers', { value: count(data.followers), detail: change(data) }],
        ['feed', reachTile(data.feed)],
        ['posts', reachTile(data.posts)],
        ['interactions', { value: count(replyTotal(data.interactions) + data.interactions.reactions), detail: describeInteractions(data.interactions) }],
      ]
    : []

  return (
    <>
      <PageHeader title="Insights" />
      {query.isLoading ? (
        <Loading />
      ) : !data ? (
        <ErrorNote className="m-4">{errorMessage(query.error)}</ErrorNote>
      ) : (
        <div className={cx('transition-opacity', query.isPlaceholderData && 'opacity-60')}>
          <div className="flex flex-wrap items-center justify-between gap-2 px-4 pt-3.5">
            <Segmented
              value={period}
              onChange={setPeriod}
              options={[
                { value: '7', label: '7 days' },
                { value: '28', label: '28 days' },
                { value: '90', label: '90 days' },
              ]}
            />
            <div className="-ml-2 flex items-center text-[13px] text-soft sm:-mr-2 sm:ml-0">
              <IconButton label="Earlier" disabled={data.from <= data.since} onClick={() => move(-1)}>
                <ChevronLeft className="size-4.5" />
              </IconButton>
              <span className="tabular-nums">
                {formatDay(data.from, data.from.slice(0, 4) !== data.to.slice(0, 4))} – {formatDay(data.to, data.to.slice(0, 4) !== data.today.slice(0, 4))}
              </span>
              <IconButton label="Later" disabled={data.to >= data.today} onClick={() => move(1)}>
                <ChevronRight className="size-4.5" />
              </IconButton>
            </div>
          </div>

          <div className="grid grid-cols-6 gap-2 px-4 pt-3.5" role="tablist">
            {tiles.map(([key, tile], i) => (
              <button
                key={key}
                type="button"
                role="tab"
                aria-selected={key === metric}
                onClick={() => setMetric(key)}
                className={cx(
                  'flex min-w-0 flex-col rounded-2xl border px-3 py-2.5 text-left transition-colors sm:px-3.5',
                  i < 2 ? 'col-span-3' : i < 4 ? 'col-span-3 sm:col-span-2' : 'col-span-6 sm:col-span-2',
                  key === metric ? 'border-accent bg-accent-soft' : 'border-line hover:bg-sunken',
                )}
              >
                <span className="truncate text-[13px] text-soft">{metrics[key].label}</span>
                <span className="text-[22px] leading-tight font-semibold">{tile.value}</span>
                <span className="min-h-[18px] truncate text-xs leading-[18px] text-muted">{tile.detail}</span>
              </button>
            ))}
          </div>

          <div className="border-b border-line px-4 pt-4 pb-4">
            <DayChart
              days={data.days.map((d) => d.day)}
              series={shown.series(data.days, data.since)}
              line={shown.line}
              caption={shown.caption}
              aside={shown.aside?.(data)}
              note={(i) => data.days[i] && shown.note?.(data.days[i])}
            />
          </div>

          <div className="flex items-center justify-between gap-3 px-4 pt-4 pb-1.5">
            <h2 className="font-semibold">Posts</h2>
            <Segmented
              value={sort}
              onChange={setSort}
              options={[
                { value: 'visitors', label: 'Visitors' },
                { value: 'interactions', label: 'Interactions' },
              ]}
            />
          </div>
          {data.top_posts.length === 0 ? (
            <Empty title="Nothing in this period">Posts that were opened or got a reply or reaction appear here.</Empty>
          ) : (
            <ul className="pb-2">
              {data.top_posts.map(({ post, reach, interactions }) => (
                <li key={post.url}>
                  <PostLink url={post.url} className="flex items-center gap-4 px-4 py-2.5 transition-colors hover:bg-sunken/60">
                    <span className="min-w-0 flex-1 leading-5">
                      <span className="line-clamp-2 text-[15px]">{post.title || plainText(post) || (post.media?.length ? 'Without text' : '')}</span>
                      <span className="text-[13px] text-muted">
                        {[
                          timeAgo(post.published_at),
                          sort !== 'visitors' && !!reach.visitors && plural(reach.visitors, 'visitor'),
                          sort === 'visitors' && !!reach.non_followers && plural(reach.non_followers, 'non-follower'),
                          describeInteractions(interactions),
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </span>
                    </span>
                    <span className="w-18 shrink-0 text-right leading-5">
                      <span className="block font-semibold tabular-nums">
                        {count(sort === 'visitors' ? (reach.visitors ?? 0) : replyTotal(interactions) + interactions.reactions)}
                      </span>
                      <span className="block text-xs text-muted">{sort}</span>
                    </span>
                  </PostLink>
                </li>
              ))}
            </ul>
          )}
          <p className="border-t border-line px-4 py-4 text-[13px] text-muted">
            Days follow your server's time zone, UTC{data.time_zone}.
          </p>
        </div>
      )}
    </>
  )
}
