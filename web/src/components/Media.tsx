import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ChevronLeft, ChevronRight, X } from 'lucide-react'
import { cx } from '../lib/format'
import { t } from '../lib/i18n'
import { PostLink } from '../lib/side'
import type { Media, Post } from '../lib/types'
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
        <button type="button" onClick={() => setOpen(0)} data-picture className="block overflow-hidden rounded-2xl border border-line bg-sunken">
          <img
            src={images[0].thumbnail ?? images[0].url}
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
              <img src={m.thumbnail ?? m.url} alt={m.alt ?? ''} loading="lazy" className="absolute inset-0 size-full object-cover" />
              {i === 3 && images.length > 4 && (
                <span className="absolute inset-0 flex items-center justify-center bg-black/55 text-xl font-semibold text-white">+{images.length - 4}</span>
              )}
            </button>
          ))}
        </div>
      )}
      {others.map((m) =>
        m.mime.startsWith('video/') ? (
          <div key={m.url} className="overflow-hidden rounded-2xl border border-line bg-black">
            <video src={m.url} controls preload="metadata" className="block max-h-[520px] w-full" />
          </div>
        ) : (
          <audio key={m.url} src={m.url} controls preload="metadata" className="w-full" />
        ),
      )}
      {open !== null && <Lightbox images={images.map((media) => ({ media }))} start={open} onClose={() => setOpen(null)} />}
    </div>
  )
}

// How long moving to another image takes, in milliseconds.
const slide = 320

// The images sit side by side in a scroll-snapping strip, so on a phone they
// follow the finger and a swipe moves one image; the keys, the buttons and the
// dots scroll the same strip. post is the URL of the post an image is from,
// where that is not what the reader came from.
export function Lightbox({ images, start, onClose }: { images: { media: Media; post?: string }[]; start: number; onClose: () => void }) {
  const [index, setIndex] = useState(start)
  const strip = useRef<HTMLDivElement>(null)
  const track = useRef<HTMLDivElement>(null)
  const moving = useRef<{ to: number; animation: Animation } | null>(null)
  useScrollLock(true)
  useLayoutEffect(() => {
    const el = strip.current
    if (el) el.scrollLeft = start * el.clientWidth
  }, [start])
  const go = useCallback(
    (i: number) => {
      const el = strip.current
      const inner = track.current
      if (!el || !inner) return
      const target = Math.max(0, Math.min(images.length - 1, i))
      // The browser's own smooth scrolling takes over half a second, and
      // scrolling step by step from here stutters while large images are
      // decoded. So the strip is at the target at once, and a transform, which
      // runs apart from all that, makes the way there.
      const seen = el.scrollLeft - new DOMMatrix(getComputedStyle(inner).transform).m41
      moving.current?.animation.cancel()
      el.style.scrollSnapType = 'none'
      el.scrollLeft = target * el.clientWidth
      const animation = inner.animate([{ transform: `translateX(${el.scrollLeft - seen}px)` }, { transform: 'translateX(0)' }], {
        duration: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : slide,
        easing: 'cubic-bezier(0.25, 0.25, 0.15, 1)',
      })
      moving.current = { to: target, animation }
      animation.onfinish = () => {
        el.style.scrollSnapType = ''
        moving.current = null
      }
    },
    [images.length],
  )
  // Steps taken in quick succession add up, while the strip is still moving.
  const step = useCallback((by: number) => go((moving.current?.to ?? index) + by), [go, index])
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
      if (event.key === 'ArrowRight') step(1)
      if (event.key === 'ArrowLeft') step(-1)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [step, onClose])
  const image = images[index]
  return createPortal(
    <div className="animate-fade fixed inset-0 z-50 flex flex-col bg-black/92" onClick={onClose} role="dialog" aria-label={t.post.image}>
      <button type="button" aria-label={t.common.close} className="absolute top-4 right-4 z-10 flex size-10 items-center justify-center rounded-full bg-white/10 text-white hover:bg-white/20">
        <X className="size-5" />
      </button>
      <div className="relative min-h-0 flex-1">
        <div
          ref={strip}
          onScroll={(event) => {
            const el = event.currentTarget
            setIndex(Math.max(0, Math.min(images.length - 1, Math.round(el.scrollLeft / el.clientWidth))))
          }}
          className="flex h-full snap-x snap-mandatory overflow-x-auto overscroll-x-contain [scrollbar-width:none]"
        >
          <div ref={track} className="flex h-full w-full will-change-transform">
            {images.map(({ media }, i) => (
              <div key={i} className="flex h-full w-full shrink-0 snap-center snap-always items-center justify-center p-4 [container-type:size]">
                {/* Only what is near: a collection can have hundreds. */}
                {Math.abs(i - index) <= 2 && <FullImage media={media} />}
              </div>
            ))}
          </div>
        </div>
        {index > 0 && <StepButton label={t.post.previousImage} side="left" onClick={() => step(-1)} />}
        {index < images.length - 1 && <StepButton label={t.post.nextImage} side="right" onClick={() => step(1)} />}
      </div>
      {(image.media.alt || image.post || images.length > 1) && (
        <div className="px-6 pb-6 text-center text-sm text-white/80" onClick={(event) => event.stopPropagation()}>
          {image.media.alt}
          {image.post && (
            <div className="mt-1.5" onClick={onClose}>
              <PostLink url={image.post} className="font-medium text-white hover:underline">
                {t.collections.viewPost}
              </PostLink>
            </div>
          )}
          {images.length > 20 && (
            <div className="mt-1.5 tabular-nums">
              {index + 1} / {images.length}
            </div>
          )}
          {images.length > 1 && images.length <= 20 && (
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

// Not where fingers swipe, since it covers part of the image.
function StepButton({ label, side, onClick }: { label: string; side: 'left' | 'right'; onClick: () => void }) {
  const Icon = side === 'left' ? ChevronLeft : ChevronRight
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={(event) => {
        event.stopPropagation()
        onClick()
      }}
      className={cx(
        'absolute top-1/2 z-10 hidden size-11 -translate-y-1/2 items-center justify-center rounded-full bg-black/55 text-white ring-1 ring-white/20 transition-colors hover:bg-black/80 pointer-fine:flex',
        side === 'left' ? 'left-4' : 'right-4',
      )}
    >
      <Icon className="size-6" />
    </button>
  )
}

// The original, over the thumbnail that the reader has just seen until it is
// loaded and decoded. That does not depend on whether the strip is moving:
// changing the image as it comes to rest makes the end of a swipe stutter.
function FullImage({ media }: { media: Media }) {
  const original = useRef<HTMLImageElement>(null)
  const [ready, setReady] = useState(false)
  useEffect(() => {
    original.current?.decode().then(() => setReady(true), () => {})
  }, [])
  const { thumbnail, width, height } = media
  const alt = media.alt ?? ''
  if (!thumbnail || !width || !height) {
    return <img src={media.url} alt={alt} className="max-h-full max-w-full object-contain" onClick={(event) => event.stopPropagation()} />
  }
  return (
    <div
      className="relative"
      style={{ width: `min(100cqw, 100cqh * ${width / height}, ${width}px)`, aspectRatio: `${width} / ${height}` }}
      onClick={(event) => event.stopPropagation()}
    >
      <img src={thumbnail} alt="" className="absolute inset-0 size-full" />
      <img ref={original} src={media.url} alt={alt} className={cx('absolute inset-0 size-full', !ready && 'opacity-0')} />
    </div>
  )
}
