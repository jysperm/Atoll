import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { X } from 'lucide-react'
import { cx } from '../lib/format'
import { t } from '../lib/i18n'
import type { Post } from '../lib/types'
import { useScrollLock } from './ui'

export function MediaGrid({ post }: { post: Post }) {
  const [open, setOpen] = useState<number | null>(null)
  const media = post.media ?? []
  const images = media.filter((m) => m.mime.startsWith('image/'))
  const others = media.filter((m) => !m.mime.startsWith('image/'))
  const shown = images.slice(0, 4)

  return (
    <div className="mt-2.5 space-y-2" data-stop>
      {images.length === 1 && (
        <button type="button" onClick={() => setOpen(0)} className="block overflow-hidden rounded-2xl border border-line bg-sunken">
          <img
            src={images[0].url}
            alt={images[0].alt ?? ''}
            loading="lazy"
            width={images[0].width}
            height={images[0].height}
            className="max-h-[520px] w-auto max-w-full object-contain"
          />
        </button>
      )}
      {images.length > 1 && (
        <div className="grid grid-cols-2 gap-0.5 overflow-hidden rounded-2xl border border-line">
          {shown.map((m, i) => (
            <button
              type="button"
              key={m.url}
              onClick={() => setOpen(i)}
              className={cx('relative bg-sunken', shown.length === 3 && i === 0 ? 'row-span-2 aspect-auto' : 'aspect-[4/3]')}
            >
              <img src={m.url} alt={m.alt ?? ''} loading="lazy" className="absolute inset-0 size-full object-cover" />
              {i === 3 && images.length > 4 && (
                <span className="absolute inset-0 flex items-center justify-center bg-black/55 text-xl font-semibold text-white">+{images.length - 4}</span>
              )}
            </button>
          ))}
        </div>
      )}
      {others.map((m) =>
        m.mime.startsWith('video/') ? (
          <video key={m.url} src={m.url} controls preload="metadata" className="max-h-[520px] w-full rounded-2xl border border-line bg-black" />
        ) : (
          <audio key={m.url} src={m.url} controls preload="metadata" className="w-full" />
        ),
      )}
      {open !== null && <Lightbox images={images.map((m) => ({ src: m.url, alt: m.alt ?? '' }))} start={open} onClose={() => setOpen(null)} />}
    </div>
  )
}

// The images sit side by side in a scroll-snapping strip, so on a phone they
// follow the finger and a swipe moves one image; the keys and the dots scroll
// the same strip.
function Lightbox({ images, start, onClose }: { images: { src: string; alt: string }[]; start: number; onClose: () => void }) {
  const [index, setIndex] = useState(start)
  const strip = useRef<HTMLDivElement>(null)
  useScrollLock(true)
  useLayoutEffect(() => {
    const el = strip.current
    if (el) el.scrollLeft = start * el.clientWidth
  }, [start])
  const go = useCallback(
    (i: number) => {
      const el = strip.current
      if (!el) return
      const target = Math.max(0, Math.min(images.length - 1, i))
      el.scrollTo({ left: target * el.clientWidth, behavior: 'smooth' })
    },
    [images.length],
  )
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
      if (event.key === 'ArrowRight') go(index + 1)
      if (event.key === 'ArrowLeft') go(index - 1)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [go, index, onClose])
  const image = images[index]
  return createPortal(
    <div className="animate-fade fixed inset-0 z-50 flex flex-col bg-black/92" onClick={onClose} role="dialog" aria-label={t.post.image}>
      <button type="button" aria-label={t.common.close} className="absolute top-4 right-4 z-10 flex size-10 items-center justify-center rounded-full bg-white/10 text-white hover:bg-white/20">
        <X className="size-5" />
      </button>
      <div
        ref={strip}
        onScroll={(event) => {
          const el = event.currentTarget
          setIndex(Math.max(0, Math.min(images.length - 1, Math.round(el.scrollLeft / el.clientWidth))))
        }}
        className="flex min-h-0 flex-1 snap-x snap-mandatory overflow-x-auto overscroll-x-contain [scrollbar-width:none]"
      >
        {images.map((m, i) => (
          <div key={i} className="flex h-full w-full shrink-0 snap-center snap-always items-center justify-center p-4">
            <img src={m.src} alt={m.alt} className="max-h-full max-w-full object-contain" onClick={(event) => event.stopPropagation()} />
          </div>
        ))}
      </div>
      {(image.alt || images.length > 1) && (
        <div className="px-6 pb-6 text-center text-sm text-white/80" onClick={(event) => event.stopPropagation()}>
          {image.alt}
          {images.length > 1 && (
            <div className="mt-2 flex justify-center gap-1.5">
              {images.map((_, i) => (
                <button
                  key={i}
                  type="button"
                  aria-label={t.post.imageNumber(i + 1)}
                  onClick={() => go(i)}
                  className={cx('size-2 rounded-full', i === index ? 'bg-white' : 'bg-white/35')}
                />
              ))}
            </div>
          )}
        </div>
      )}
    </div>,
    document.body,
  )
}
