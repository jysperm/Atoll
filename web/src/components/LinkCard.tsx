import { useState } from 'react'
import { hostOf } from '../lib/format'
import type { LinkPreview } from '../lib/types'

// The card of a link in a post. The picture stays on the linked site and is
// shown whole beside the text, only scaled down, since sites' pictures come in
// any proportions.
export function LinkCard({ preview }: { preview: LinkPreview }) {
  const [broken, setBroken] = useState(false)
  return (
    <a
      href={preview.url}
      target="_blank"
      rel="noopener noreferrer nofollow"
      className="mt-2.5 flex items-center gap-3 overflow-hidden rounded-2xl border border-line px-3.5 py-2.5 transition-colors hover:bg-sunken/60"
    >
      {preview.image && !broken && (
        <img
          src={preview.image}
          alt=""
          loading="lazy"
          referrerPolicy="no-referrer"
          onError={() => setBroken(true)}
          className="h-auto max-h-28 w-auto max-w-[min(10rem,50%)] shrink-0 rounded-lg"
        />
      )}
      <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        <div className="truncate text-[13px] text-muted">{preview.site || hostOf(preview.url)}</div>
        <div className="line-clamp-2 font-semibold leading-snug">{preview.title}</div>
        {preview.description && <div className="mt-0.5 line-clamp-2 text-[14px] text-soft">{preview.description}</div>}
      </div>
    </a>
  )
}
