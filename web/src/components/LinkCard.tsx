import { useState } from 'react'
import { cx, hostOf } from '../lib/format'
import type { LinkPreview } from '../lib/types'

// The card of a quoted web page. The picture stays on the linked site and is
// shown whole beside the text, only scaled down, since sites' pictures come in
// any proportions.
export function LinkCard({ preview, interactive = true, paddedRight = false, className }: { preview: LinkPreview; interactive?: boolean; paddedRight?: boolean; className?: string }) {
  const [broken, setBroken] = useState(false)
  const content = (
    <>
      {preview.image && !broken && (
        <img
          src={preview.image}
          alt=""
          loading="lazy"
          referrerPolicy="no-referrer"
          onError={() => setBroken(true)}
          className="h-auto max-h-24 w-auto max-w-[min(8rem,38%)] shrink-0 rounded-lg sm:max-h-28 sm:max-w-[min(10rem,45%)]"
        />
      )}
      <div className={cx('min-w-0 flex-1 [overflow-wrap:anywhere]', paddedRight && 'pr-7')}>
        <div className="truncate text-[13px] text-muted">{preview.site || hostOf(preview.url)}</div>
        <div className="line-clamp-2 font-semibold leading-snug">{preview.title}</div>
        {preview.description && <div className="mt-0.5 line-clamp-2 text-[14px] text-soft">{preview.description}</div>}
      </div>
    </>
  )
  const base = cx('flex items-center gap-3 overflow-hidden rounded-2xl border border-line px-3.5 py-2.5', className)
  if (!interactive) {
    return <div className={base}>{content}</div>
  }
  return (
    <a
      href={preview.url}
      target="_blank"
      rel="noopener noreferrer nofollow"
      data-stop
      className={cx(base, 'transition-colors hover:bg-sunken/60')}
    >
      {content}
    </a>
  )
}
