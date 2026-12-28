import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { TriangleAlert } from 'lucide-react'
import { cx, warningLabel } from '../lib/format'
import { t } from '../lib/i18n'

// Text needs less to become unreadable than a picture to become unrecognizable.
// A picture is enlarged, since its edges fade, and cut back to its own size.
export const blurredPicture = 'scale-125 blur-[40px] [clip-path:inset(10%)]'
export const blurredThumbnail = 'scale-125 blur-[20px] [clip-path:inset(10%)]'
const blurred =
  'pointer-events-none select-none blur-[7px] [&_:is(img,video)]:scale-125 [&_:is(img,video)]:blur-[40px] [&_:is(img,video)]:[clip-path:inset(10%)]'

const gap = 12

// Veil shows what a warning is about in its own size but blurred, so readers
// know how much there is. Without onOpen it lies in a link to the post.
export function Veil({ warning, onOpen, className, children }: { warning: string; onOpen?: () => void; className?: string; children: ReactNode }) {
  const frame = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const label = useRef<HTMLSpanElement>(null)
  // The label is in the middle, but follows a few words, which it would
  // otherwise cover or lie far from, and keeps to a picture that is narrower.
  const [place, setPlace] = useState<{ after?: number; within?: number }>({})

  useLayoutEffect(() => {
    const measure = () => {
      const [outer, inner, tag] = [frame.current, content.current, label.current]
      if (!outer || !inner || !tag) return
      const height = inner.offsetHeight
      inner.style.width = 'fit-content'
      const { width } = inner.getBoundingClientRect()
      inner.style.width = ''
      const after = Math.ceil(width) + gap
      if (height < 60 && after + tag.offsetWidth <= outer.clientWidth) {
        setPlace({ after })
        return
      }
      const box = outer.getBoundingClientRect()
      const picture = inner.querySelector('[data-picture]')?.getBoundingClientRect()
      const middle = box.top + box.height / 2
      setPlace(picture && picture.top < middle && picture.bottom > middle ? { within: Math.max(picture.width, tag.offsetWidth) } : {})
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(frame.current!)
    return () => observer.disconnect()
  }, [warning, children])

  const cover = cx('absolute inset-0 flex flex-col rounded-2xl', place.after === undefined ? 'items-center' : 'items-start')
  const style = { paddingLeft: place.after, paddingRight: place.within && `calc(100% - ${place.within}px)` }
  const tag = (
    // On a post higher than the screen it stays in view.
    <span
      ref={label}
      className="sticky top-20 bottom-[calc(5rem+env(safe-area-inset-bottom))] my-auto inline-flex max-w-full items-center gap-1.5 rounded-full border border-line bg-surface/90 px-3 py-1 text-left text-[13px] leading-5 text-soft shadow-sm"
    >
      <TriangleAlert className="size-3.5 shrink-0" />
      <span className="min-w-0 [overflow-wrap:anywhere]">{warningLabel(warning)}</span>
      {onOpen && <span className="shrink-0 font-medium text-accent">{t.warning.show}</span>}
    </span>
  )
  return (
    <div ref={frame} className={cx('relative flex min-h-9 flex-col justify-center', className)}>
      <div ref={content} inert className={blurred}>
        {children}
      </div>
      {onOpen ? (
        <button type="button" onClick={onOpen} className={cx(cover, 'w-full cursor-pointer')} style={style}>
          {tag}
        </button>
      ) : (
        <span className={cover} style={style}>
          {tag}
        </span>
      )}
    </div>
  )
}
