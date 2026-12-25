import { t } from '../lib/i18n'
import type { DiscoveryState } from '../lib/types'
import { ErrorNote } from './ui'

export function DownloadProgress({ state }: { state: DiscoveryState }) {
  const percent = Math.floor(state.progress * 100)
  return (
    <>
      <span className="mt-4 flex items-center gap-3">
        <span className="h-1 flex-1 overflow-hidden rounded-full bg-line" role="progressbar" aria-label={t.discover.download} aria-valuenow={percent}>
          <span className="block h-full rounded-full bg-accent transition-[width]" style={{ width: `${percent}%` }} />
        </span>
        <span className="text-[13px] tabular-nums text-muted">{percent}%</span>
      </span>
      {state.problem && <ErrorNote className="mt-3">{t.discover.downloadProblem(state.problem)}</ErrorNote>}
    </>
  )
}
