import { createContext, useContext, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { DndContext, DragOverlay, MouseSensor, TouchSensor, useDraggable, useSensor, useSensors, type DragStartEvent } from '@dnd-kit/core'
import { Images, X } from 'lucide-react'
import { cx, headlineText } from '../lib/format'
import { t } from '../lib/i18n'
import type { Post } from '../lib/types'

interface Arranging {
  posts: Post[]
  dragged?: string
  // A post with several places that the pointer or the focus is on.
  pointed?: string
  onPoint: (url?: string) => void
  onStep: (url: string, by: number) => void
  onRemove: (url: string) => void
}

const ArrangeContext = createContext<Arranging | null>(null)

// How high what is dragged may be, so that it does not hide where it is going.
const maxDragged = 200

const sheet = 'overflow-hidden rounded-xl bg-surface shadow-xl ring-1 ring-line'

const slots = (root: HTMLElement | null) => [...(root?.querySelectorAll<HTMLElement>('[data-slot]') ?? [])]

const contentOf = (slot: HTMLElement) => slot.querySelector('[data-content]')?.innerHTML ?? ''

// Arrange lets posts be dragged where they are, in any layout made of Slots.
// Their sizes differ, so instead of computing where things would go, the order
// changes while dragging and the browser lays it out.
export function Arrange({
  posts,
  onChange,
  onStart,
  onCancel,
  children,
}: {
  posts?: Post[]
  onChange: (posts: Post[]) => void
  // A drag that is given up is undone by whoever holds the posts.
  onStart: () => void
  onCancel: () => void
  children: ReactNode
}) {
  const root = useRef<HTMLDivElement>(null)
  const before = useRef(new Map<HTMLElement, DOMRect>())
  const focused = useRef<HTMLElement | null>(null)
  const pointer = useRef<{ x: number; y: number } | null>(null)
  const last = useRef<{ over?: string; x: number; y: number }>({ x: 0, y: 0 })
  const [dragged, setDragged] = useState<{ url: string; html: string; others: string[]; parts: number; style: CSSProperties }>()
  const [pointed, setPointed] = useState<string>()
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 4 } }),
    // Held in place first, so that a swipe still scrolls the page.
    useSensor(TouchSensor, { activationConstraint: { delay: 180, tolerance: 8 } }),
  )

  const remember = () => {
    before.current = new Map(slots(root.current).map((slot) => [slot, slot.getBoundingClientRect()]))
  }
  const change = (next: Post[]) => {
    remember()
    onChange(next)
  }
  const move = (url: string, to: number) => {
    if (!posts || to < 0 || to >= posts.length) return
    const next = posts.filter((p) => p.url !== url)
    next.splice(to, 0, posts.find((p) => p.url === url)!)
    change(next)
  }

  // What has moved glides to its new place.
  useLayoutEffect(() => {
    for (const [slot, from] of before.current) {
      if (!slot.isConnected) continue
      const to = slot.getBoundingClientRect()
      const x = from.left - to.left
      const y = from.top - to.top
      if (x || y) slot.animate([{ transform: `translate(${x}px, ${y}px)` }, { transform: 'none' }], { duration: 160, easing: 'ease-out' })
    }
    before.current.clear()
    // Moving an element in the document takes the focus from it.
    focused.current?.focus()
    focused.current = null
  }, [posts])

  const onDragMove = () => {
    const at = pointer.current
    if (!posts || !dragged || !at) return
    // Links in the picture of what is dragged can be on top.
    const over = document
      .elementsFromPoint(at.x, at.y)
      .map((el) => el.closest<HTMLElement>('[data-slot]')?.dataset.slot)
      .find(Boolean)
    if (!over || over === dragged.url) {
      last.current.over = undefined
      return
    }
    // After a move, the pointer can be over the same post still or over
    // another one that slid under it. Neither is a wish to move again.
    // The page can scroll below a pointer that rests at its edge.
    const y = at.y + window.scrollY
    if (over === last.current.over || Math.hypot(at.x - last.current.x, y - last.current.y) < 8) return
    last.current = { over, x: at.x, y }
    move(
      dragged.url,
      posts.findIndex((p) => p.url === over),
    )
  }
  const end = () => {
    document.body.classList.remove('dragging')
    setDragged(undefined)
  }

  const context: Arranging | null = posts
    ? {
        posts,
        dragged: dragged?.url,
        pointed,
        onPoint: setPointed,
        onStep: (url, by) => {
          focused.current = document.activeElement as HTMLElement
          move(url, posts.findIndex((p) => p.url === url) + by)
        },
        onRemove: (url) => change(posts.filter((p) => p.url !== url)),
      }
    : null

  return (
    <ArrangeContext.Provider value={context}>
      <DndContext
        sensors={sensors}
        // Only for the position of the pointer; see onDragMove.
        collisionDetection={({ pointerCoordinates }) => {
          pointer.current = pointerCoordinates
          return []
        }}
        // Slower than the default, which races past posts on a phone.
        autoScroll={{ acceleration: 5 }}
        onDragStart={({ active, activatorEvent }: DragStartEvent) => {
          const url = active.data.current!.url as string
          const places = slots(root.current).filter((el) => el.dataset.slot === url)
          const slot = places.find((el) => el.dataset.key === active.id)
          document.body.classList.add('dragging')
          onStart()
          last.current = { x: 0, y: 0 }
          if (!slot) return
          const rect = slot.getBoundingClientRect()
          const from = 'touches' in activatorEvent ? (activatorEvent as TouchEvent).touches[0] : (activatorEvent as MouseEvent)
          setDragged({
            url,
            html: contentOf(slot),
            others: places.filter((el) => el !== slot).slice(0, 2).map(contentOf),
            parts: places.length,
            // It shrinks towards the pointer, to stay under it.
            style: { scale: Math.min(1, Math.max(0.35, maxDragged / rect.height)), transformOrigin: `${from.clientX - rect.left}px ${from.clientY - rect.top}px` },
          })
        }}
        onDragMove={onDragMove}
        onDragEnd={end}
        onDragCancel={() => {
          remember()
          onCancel()
          end()
        }}
      >
        <div ref={root}>{children}</div>
        {createPortal(
          <DragOverlay dropAnimation={null} style={{ pointerEvents: 'none' }}>
            {dragged && (
              // A picture of what is dragged, not another live copy of it. With
              // several places it is a pile, as they move together.
              <div style={dragged.style} className="relative size-full">
                {dragged.others.map((html, i) => (
                  <div key={i} className={cx(sheet, 'absolute inset-0', i ? '-rotate-6' : 'rotate-6')} dangerouslySetInnerHTML={{ __html: html }} />
                ))}
                <div className={cx(sheet, 'relative size-full opacity-95')} dangerouslySetInnerHTML={{ __html: dragged.html }} />
                {dragged.parts > 1 && (
                  <span className="absolute -top-2.5 -right-2.5 flex h-6 min-w-6 items-center justify-center rounded-full bg-accent px-1.5 text-[13px] font-semibold text-on-accent tabular-nums shadow">
                    {dragged.parts}
                  </span>
                )}
              </div>
            )}
          </DragOverlay>,
          document.body,
        )}
      </DndContext>
    </ArrangeContext.Provider>
  )
}

// Slot is the place of a post in a layout, or one of its places when it has
// several, which move together. part tells those apart, and parts is their number.
export function Slot({ post, part = 0, parts = 1, className, removeClassName = 'top-2 right-2', style, children }: { post: Post; part?: number; parts?: number; className?: string; removeClassName?: string; style?: CSSProperties; children: ReactNode }) {
  const arranging = useContext(ArrangeContext)
  const key = `${part} ${post.url}`
  const { listeners, setNodeRef } = useDraggable({ id: key, data: { url: post.url }, disabled: !arranging })
  const dragged = arranging?.dragged === post.url
  const together = parts > 1 && !!arranging && (dragged || (!arranging.dragged && arranging.pointed === post.url))
  const point = (on: boolean) => () => parts > 1 && arranging!.onPoint(on ? post.url : undefined)
  const onKeyDown = (event: KeyboardEvent) => {
    const by = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 }[event.key]
    if (!by) return
    event.preventDefault()
    arranging!.onStep(post.url, by)
  }
  return (
    <div ref={setNodeRef} data-slot={post.url} data-key={key} style={style} className={cx('group/slot relative', arranging && 'arranging select-none', className)}>
      <div data-content className={cx('h-full', dragged && 'opacity-35')} inert={!!arranging}>
        {children}
      </div>
      {arranging && (
        <>
          <button
            type="button"
            {...listeners}
            onKeyDown={onKeyDown}
            onPointerEnter={point(true)}
            onPointerLeave={point(false)}
            onFocus={point(true)}
            onBlur={point(false)}
            aria-label={t.collections.move(headlineText(post))}
            title={t.settings.dragToMove}
            className={cx(
              'absolute inset-0 z-10 cursor-grab rounded-[inherit] ring-inset [-webkit-touch-callout:none]',
              together ? 'ring-3 ring-accent' : 'ring-accent/50 hover:ring-2',
            )}
          />
          {parts > 1 && (
            <span
              className={cx(
                'pointer-events-none absolute bottom-1.5 left-1.5 z-10 flex h-5.5 items-center gap-1 rounded-full px-2 text-[12px] font-medium tabular-nums',
                together ? 'bg-accent text-on-accent' : 'bg-black/60 text-white',
              )}
              aria-hidden
            >
              <Images className="size-3.5" />
              {part + 1}/{parts}
            </span>
          )}
          {part === 0 && (
            <button
              type="button"
              aria-label={t.common.remove}
              title={t.common.remove}
              onClick={() => arranging.onRemove(post.url)}
              // The area to touch is larger than what is seen.
              className={cx(
                'absolute z-10 flex size-7 items-center justify-center rounded-full bg-neutral-600 text-white transition-colors after:absolute after:-inset-2 hover:bg-neutral-800',
                removeClassName,
              )}
            >
              <X className="size-4" />
            </button>
          )}
        </>
      )}
    </div>
  )
}
