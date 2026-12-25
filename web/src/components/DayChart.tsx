import { useEffect, useRef, useState } from 'react'
import { count, cx, formatDay } from '../lib/format'
import { language, t } from '../lib/i18n'

export interface Series {
  label: string
  color: 'var(--color-chart-1)' | 'var(--color-chart-2)'
  // One value for each day; null where there is none.
  values: (number | null)[]
}

const height = 168
const top = 8
const bottom = 22
const left = 34

// The largest tick is at or above the largest value, and all are whole numbers.
function ticks(max: number): number[] {
  const rough = Math.max(max, 1) / 3
  const power = 10 ** Math.floor(Math.log10(rough))
  const step = Math.max(1, ([1, 2, 5, 10].find((n) => n * power >= rough) ?? 10) * power)
  const out = [0]
  while (out[out.length - 1] < max || out.length < 2) out.push(out.length * step)
  return out
}

// DayChart shows one number per day: as bars when days add up to something,
// with several series stacked, or as a line for a level such as followers.
// caption is shown above a single series, where several have their legend, and
// aside at the end of that line. note adds to what is shown for the day under
// the pointer.
export function DayChart(props: {
  days: string[]
  series: Series[]
  line?: boolean
  caption?: string
  aside?: string
  note?: (index: number) => string | undefined
}) {
  const { days, series, line, caption, aside, note } = props
  const ref = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  const [at, setAt] = useState<number | null>(null)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const observer = new ResizeObserver(() => setWidth(el.clientWidth))
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  const total = (i: number) => series.reduce((sum, s) => sum + (s.values[i] ?? 0), 0)
  const scale = ticks(Math.max(...days.map((_, i) => total(i))))
  const max = scale[scale.length - 1]
  const band = Math.max(width - left, 0) / days.length
  const x = (i: number) => left + band * (i + 0.5)
  const y = (v: number) => top + (height - top - bottom) * (1 - v / max)
  const bar = Math.min(24, Math.max(1.5, band - 2))
  const base = y(0)

  const lastLabel = days.length - 1
  const every = Math.max(1, Math.ceil(58 / Math.max(band, 0.1)))
  const labelled = days.map((_, i) => i).filter((i) => (lastLabel - i) % every === 0 && x(i) - 20 >= left - 8)

  const move = (clientX: number) => {
    const box = ref.current?.getBoundingClientRect()
    if (box && band > 0) setAt(Math.max(0, Math.min(days.length - 1, Math.floor((clientX - box.left - left) / band))))
  }
  const onKey = (event: React.KeyboardEvent) => {
    const step = { ArrowLeft: -1, ArrowRight: 1 }[event.key]
    if (!step) return
    event.preventDefault()
    setAt((i) => Math.max(0, Math.min(days.length - 1, (i ?? days.length) + step)))
  }

  return (
    <figure>
      {/* Always one line, so that changing what is shown does not move what is below. */}
      <figcaption className="mb-1.5 flex h-5 items-center gap-x-4 text-[13px] whitespace-nowrap text-muted">
        {series.length > 1
          ? series.map((s) => (
              <span key={s.label} className="inline-flex items-center gap-1.5">
                <span className="size-2.5 rounded-[3px]" style={{ background: s.color }} />
                {s.label}
              </span>
            ))
          : caption && <span className="truncate">{caption}</span>}
        {aside && <span className="ml-auto truncate">{aside}</span>}
      </figcaption>
      <div
        ref={ref}
        tabIndex={0}
        role="group"
        aria-label={t.insights.chart(series.map((s) => s.label))}
        className="relative touch-pan-y rounded-lg"
        style={{ height }}
        onPointerMove={(event) => move(event.clientX)}
        onPointerDown={(event) => move(event.clientX)}
        onPointerLeave={(event) => event.pointerType === 'mouse' && setAt(null)}
        onKeyDown={onKey}
        onBlur={() => setAt(null)}
      >
        {width > 0 && (
          <svg width={width} height={height} aria-hidden className="block">
            {scale.map((v) => (
              <g key={v}>
                <line x1={left} x2={width} y1={y(v)} y2={y(v)} stroke="var(--color-line)" shapeRendering="crispEdges" />
                <text x={left - 8} y={y(v)} dy="0.32em" textAnchor="end" className="fill-muted text-[11px] tabular-nums">
                  {count(v)}
                </text>
              </g>
            ))}
            {labelled.map((i) => (
              <text key={i} x={x(i) > width - 28 ? width : x(i)} y={height - 5} textAnchor={x(i) > width - 28 ? 'end' : 'middle'} className="fill-muted text-[11px]">
                {formatDay(days[i])}
              </text>
            ))}
            {line ? (
              <LineMarks series={series[0]} x={x} y={y} at={at} base={base} />
            ) : (
              days.map((day, i) => {
                let below = 0
                const stacked = series.filter((s) => s.values[i])
                return (
                  <g key={day} opacity={at === null || at === i ? 1 : 0.45} className="transition-opacity">
                    {/* Nothing happened, as opposed to nothing being known. */}
                    {stacked.length === 0 && series.some((s) => s.values[i] === 0) && (
                      <rect x={x(i) - bar / 2} y={base - 1.5} width={bar} height={1.5} fill="var(--color-chart-2)" />
                    )}
                    {stacked.map((s, n) => {
                      const from = below
                      below += s.values[i] ?? 0
                      // A hairline of surface between the parts of a bar.
                      const low = y(from) - (n > 0 ? 0.5 : 0)
                      const high = Math.min(y(below), low - 1)
                      const r = n === stacked.length - 1 ? Math.min(4, bar / 2, low - high) : 0
                      return <path key={s.label} fill={s.color} d={`M${x(i) - bar / 2},${low}V${high + r}q0,${-r} ${r},${-r}h${bar - 2 * r}q${r},0 ${r},${r}V${low}Z`} />
                    })}
                  </g>
                )
              })
            )}
          </svg>
        )}
        {at !== null && width > 0 && (
          <div
            className="pointer-events-none absolute z-10 rounded-xl border border-line bg-surface px-3 py-2 text-[13px] whitespace-nowrap shadow-lg"
            style={x(at) > width / 2 ? { top: 0, right: width - x(at) + band / 2 + 8 } : { top: 0, left: x(at) + band / 2 + 8 }}
            aria-live="polite"
          >
            <div className="text-muted">{formatDay(days[at], true)}</div>
            {series.map((s) => (
              <div key={s.label} className="flex items-center gap-2">
                <span className="h-0.5 w-3 rounded-full" style={{ background: s.color }} />
                <b className="font-semibold tabular-nums">{s.values[at] === null ? t.insights.noData : s.values[at]?.toLocaleString(language)}</b>
                <span className="text-soft">{s.label}</span>
              </div>
            ))}
            {note?.(at) && <div className="text-muted">{note(at)}</div>}
          </div>
        )}
      </div>
      <table className="sr-only">
        <thead>
          <tr>
            <th>{t.insights.day}</th>
            {series.map((s) => (
              <th key={s.label}>{s.label}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {days.map((day, i) => (
            <tr key={day}>
              <td>{day}</td>
              {series.map((s) => (
                <td key={s.label}>{s.values[i] ?? t.insights.noData}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  )
}

function LineMarks({ series, x, y, at, base }: { series: Series; x: (i: number) => number; y: (v: number) => number; at: number | null; base: number }) {
  const points = series.values.flatMap((v, i) => (v === null ? [] : [{ i, v }]))
  if (points.length === 0) return null
  const path = points.map((p, n) => `${n ? 'L' : 'M'}${x(p.i)},${y(p.v)}`).join('')
  const marked = at === null ? points[points.length - 1] : points.find((p) => p.i === at)
  return (
    <>
      <path d={`${path}V${base}H${x(points[0].i)}Z`} fill={series.color} opacity={0.1} />
      <path d={path} fill="none" stroke={series.color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
      {at !== null && <line x1={x(at)} x2={x(at)} y1={top} y2={base} stroke="var(--color-muted)" shapeRendering="crispEdges" className={cx(!marked && 'opacity-40')} />}
      {marked && <circle cx={x(marked.i)} cy={y(marked.v)} r={4.5} fill={series.color} stroke="var(--color-surface)" strokeWidth={2} />}
    </>
  )
}
