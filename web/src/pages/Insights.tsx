import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { count, cx, formatDay, plainText, shiftDay, timeAgo, warningNote } from '../lib/format'
import { t } from '../lib/i18n'
import { PostLink } from '../lib/side'
import type { InsightDay, Insights, Interactions, Reach } from '../lib/types'
import { DayChart, type Series } from '../components/DayChart'
import { describeInteractions, reachSeries, replyTotal } from '../components/PostInsights'
import { Empty, ErrorNote, IconButton, Loading, PageHeader, Segmented } from '../components/ui'

type Period = '7' | '28' | '90'
type Metric = 'subscribers' | 'followers' | 'feed' | 'posts' | 'interactions'
type Sort = 'visitors' | 'interactions'

const level = (label: string, values: (number | null)[]): Series[] => [{ label, color: 'var(--color-chart-1)', values }]

interface MetricView {
  label: () => string
  caption?: () => string
  series: (days: InsightDay[], since: string) => Series[]
  line?: boolean
  aside?: (data: Insights) => string
  note?: (day: InsightDay) => string
}

const metrics: Record<Metric, MetricView> = {
  subscribers: {
    label: () => t.insights.subscribers,
    caption: () => t.insights.subscribersCaption,
    series: (days) => level(t.insights.subscribers, days.map((d) => d.subscribers ?? null)),
    line: true,
  },
  followers: {
    label: () => t.insights.followers,
    caption: () => t.insights.followersCaption,
    series: (days, since) => level(t.insights.followers, days.map((d) => (d.day < since ? null : d.followers))),
    line: true,
    note: (d) => change(d),
  },
  feed: {
    label: () => t.insights.feedVisitors,
    series: (days) => reachSeries(days.map((d) => d.feed)),
    aside: (data) => requests(data.feed),
  },
  posts: {
    label: () => t.insights.postVisitors,
    series: (days) => reachSeries(days.map((d) => d.posts)),
    aside: (data) => requests(data.posts),
  },
  interactions: {
    label: () => t.insights.interactions,
    series: (days, since) => [
      { label: t.insights.replies, color: 'var(--color-chart-1)', values: days.map((d) => (d.day < since ? null : replyTotal(d.interactions))) },
      { label: t.insights.reactions, color: 'var(--color-chart-2)', values: days.map((d) => (d.day < since ? null : d.interactions.reactions)) },
    ],
  },
}

function requests(reach?: Reach): string {
  return reach ? t.insights.countRequests(reach.requests) : ''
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
  // What the list of posts is sorted by.
  const total = (reach: Reach, n: Interactions) => (sort === 'visitors' ? (reach.visitors ?? 0) : replyTotal(n) + n.reactions)
  const reachTile = (reach?: Reach) => ({
    value: reach?.visitors === undefined ? '–' : count(reach.visitors),
    detail: reach ? (reach.visitors === undefined ? t.insights.onlyByDay : t.insights.notFollowing(count(reach.non_followers ?? 0))) : '',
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
      <PageHeader title={t.nav.insights} />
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
                { value: '7', label: t.insights.days(7) },
                { value: '28', label: t.insights.days(28) },
                { value: '90', label: t.insights.days(90) },
              ]}
            />
            <div className="-ml-2 flex items-center text-[13px] text-soft sm:-mr-2 sm:ml-0">
              <IconButton label={t.insights.earlier} disabled={data.from <= data.since} onClick={() => move(-1)}>
                <ChevronLeft className="size-4.5" />
              </IconButton>
              <span className="tabular-nums">
                {formatDay(data.from, data.from.slice(0, 4) !== data.to.slice(0, 4))} – {formatDay(data.to, data.to.slice(0, 4) !== data.today.slice(0, 4))}
              </span>
              <IconButton label={t.insights.later} disabled={data.to >= data.today} onClick={() => move(1)}>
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
                  // The rows are shared, so that the numbers line up beside a label of two lines.
                  'row-span-3 grid min-w-0 grid-rows-subgrid gap-y-0 rounded-2xl border px-3 py-2.5 text-left transition-colors sm:px-3.5',
                  i < 2 ? 'col-span-3' : i < 4 ? 'col-span-3 sm:col-span-2' : 'col-span-6 sm:col-span-2',
                  key === metric ? 'border-accent bg-accent-soft' : 'border-line hover:bg-sunken',
                )}
              >
                <span className="text-[13px] leading-5 text-soft">{metrics[key].label()}</span>
                <span className="text-[22px] leading-tight font-semibold">{tile.value}</span>
                <span className="min-h-[18px] text-xs leading-[18px] text-muted">{tile.detail}</span>
              </button>
            ))}
          </div>

          <div className="border-b border-line px-4 pt-4 pb-4">
            <DayChart
              days={data.days.map((d) => d.day)}
              series={shown.series(data.days, data.since)}
              line={shown.line}
              caption={shown.caption?.()}
              aside={shown.aside?.(data)}
              note={(i) => data.days[i] && shown.note?.(data.days[i])}
            />
          </div>

          <div className="flex items-center justify-between gap-3 px-4 pt-4 pb-1.5">
            <h2 className="font-semibold">{t.insights.posts}</h2>
            <Segmented
              value={sort}
              onChange={setSort}
              options={[
                { value: 'visitors', label: t.insights.visitors },
                { value: 'interactions', label: t.insights.interactions },
              ]}
            />
          </div>
          {data.top_posts.length === 0 ? (
            <Empty title={t.insights.empty}>{t.insights.emptyText}</Empty>
          ) : (
            <ul className="pb-2">
              {data.top_posts.map(({ post, reach, interactions }) => (
                <li key={post.url}>
                  <PostLink url={post.url} className="flex items-center gap-4 px-4 py-2.5 transition-colors hover:bg-sunken/60">
                    <span className="min-w-0 flex-1 leading-5">
                      <span className="line-clamp-2 text-[15px]">{post.title || (post.warning ? warningNote(post.warning) : plainText(post)) || (post.media?.length ? t.insights.withoutText : '')}</span>
                      <span className="text-[13px] text-muted">
                        {[
                          timeAgo(post.published_at),
                          sort !== 'visitors' && !!reach.visitors && t.insights.countVisitors(reach.visitors),
                          sort === 'visitors' && !!reach.non_followers && t.insights.countNonFollowers(reach.non_followers),
                          describeInteractions(interactions),
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </span>
                    </span>
                    <span className="w-18 shrink-0 text-right leading-5">
                      <span className="block font-semibold tabular-nums">{count(total(reach, interactions))}</span>
                      <span className="block text-xs text-muted">{(sort === 'visitors' ? t.insights.visitorsUnit : t.insights.interactionsUnit)(total(reach, interactions))}</span>
                    </span>
                  </PostLink>
                </li>
              ))}
            </ul>
          )}
          <p className="border-t border-line px-4 py-4 text-[13px] text-muted">
            {t.insights.timeZone(`UTC${data.time_zone}`)}
          </p>
        </div>
      )}
    </>
  )
}
