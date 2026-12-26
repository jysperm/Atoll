import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { closestCenter, DndContext, MouseSensor, TouchSensor, useSensor, useSensors, type DragEndEvent } from '@dnd-kit/core'
import { restrictToHorizontalAxis } from '@dnd-kit/modifiers'
import { arrayMove, horizontalListSortingStrategy, SortableContext, useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { Check, GalleryHorizontalEnd, Images, LayoutGrid, List, Plus, Rows3 } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { collectionPath, cx } from '../lib/format'
import { t } from '../lib/i18n'
import type { Collection, CollectionLayout } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Button, Dialog, ErrorNote, Field, IconButton, Input, Loading, Textarea, useToast } from './ui'

const ownKey = ['collections', 'own']

// The owner's collections, as far as the viewer may see them.
export function useCollections() {
  const { owner } = useViewer()
  return useQuery({
    queryKey: owner ? ownKey : ['collections', 'public'],
    queryFn: () => call<{ collections: Collection[] }>(owner ? 'collection_list' : 'public_collections').then((r) => r.collections),
  })
}

// small is too small for words.
export function Cover({ collection, small, className }: { collection: Collection; small?: boolean; className?: string }) {
  const images = collection.images ?? []
  const titles = small ? [] : (collection.titles ?? [])
  const shown = images.slice(0, images.length >= 4 ? 4 : images.length >= 2 ? 2 : 1)
  const frame = cx('overflow-hidden rounded-xl border border-line bg-sunken', className)
  if (shown.length > 0) {
    return (
      <span className={cx('grid gap-px', shown.length > 1 && 'grid-cols-2', shown.length > 2 && 'grid-rows-2', frame)}>
        {shown.map((src, i) => (
          <img key={i} src={src} alt="" loading="lazy" draggable={false} referrerPolicy="no-referrer" className="size-full min-h-0 min-w-0 object-cover" />
        ))}
      </span>
    )
  }
  if (titles.length > 0) {
    return (
      <span className={cx('flex flex-col gap-1.5 p-2.5 text-[11.5px] leading-[15px] text-soft', frame)}>
        {titles.map((title, i) => (
          <span key={i} className={cx('shrink-0', i === 0 ? 'line-clamp-2 font-medium text-ink' : 'truncate')}>
            {title}
          </span>
        ))}
      </span>
    )
  }
  return (
    <span className={cx('flex items-center justify-center text-muted', frame)}>
      <GalleryHorizontalEnd className={small ? 'size-4.5' : 'size-6'} strokeWidth={1.6} />
    </span>
  )
}

function ShelfCard({ collection }: { collection: Collection }) {
  const viewer = useViewer()
  return (
    <Link to={collectionPath(collection.url, viewer.baseURL)} draggable={false} className="group block">
      <Cover collection={collection} className="h-26 w-full" />
      <span className="mt-1.5 block truncate text-[14px] leading-5 font-semibold group-hover:underline">{collection.name}</span>
      <span className="block truncate text-[13px] leading-[18px] text-muted">{t.collections.posts(collection.count)}</span>
    </Link>
  )
}

const slot = 'w-35 shrink-0'

function SortableCard({ collection }: { collection: Collection }) {
  const { listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: collection.url })
  return (
    <li ref={setNodeRef} {...listeners} style={{ transform: CSS.Translate.toString(transform), transition }} className={cx(slot, isDragging && 'relative z-10 opacity-85')}>
      <ShelfCard collection={collection} />
    </li>
  )
}

// CollectionShelf is the row of collections on someone's page, which scrolls
// by itself when there are more than fit. The owner drags them into order.
export function CollectionShelf({ collections, onCreate, inset = 'px-5', className }: { collections?: Collection[]; onCreate?: () => void; inset?: string; className?: string }) {
  const client = useQueryClient()
  const toast = useToast()
  const sensors = useSensors(
    // Movement first, so that a click opens the collection, and a touch held in
    // place, so that a swipe scrolls the row.
    useSensor(MouseSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 250, tolerance: 6 } }),
  )
  if (!collections?.length) return null

  const endDrag = () => {
    document.body.classList.remove('dragging')
    // dnd-kit keeps the click that ends a drag from React, but not from the
    // browser, which would follow the link.
    const stop = (event: Event) => event.preventDefault()
    window.addEventListener('click', stop, { capture: true })
    setTimeout(() => window.removeEventListener('click', stop, { capture: true }), 50)
  }
  const drop = async ({ active, over }: DragEndEvent) => {
    endDrag()
    if (!over || active.id === over.id) return
    const index = (url: unknown) => collections.findIndex((c) => c.url === url)
    const next = arrayMove(collections, index(active.id), index(over.id))
    client.setQueryData(ownKey, next)
    try {
      await call('collection_arrange', { collections: next.map((c) => c.url) })
    } catch (err) {
      toast(errorMessage(err))
      client.invalidateQueries({ queryKey: ownKey })
    }
  }

  return (
    <section className={cx('pb-2', className)} aria-label={t.collections.title}>
      <div className={cx('mb-1.5 flex h-8 items-center justify-between', inset)}>
        <h2 className="text-[15px] font-semibold">{t.collections.title}</h2>
        {onCreate && (
          <IconButton label={t.collections.new} onClick={onCreate} className="-mr-2">
            <Plus className="size-4.5" />
          </IconButton>
        )}
      </div>
      {onCreate ? (
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          modifiers={[restrictToHorizontalAxis]}
          onDragStart={() => document.body.classList.add('dragging')}
          onDragCancel={endDrag}
          onDragEnd={drop}
        >
          <SortableContext items={collections.map((c) => c.url)} strategy={horizontalListSortingStrategy}>
            <ul className={cx('shelf flex gap-3 overflow-x-auto overscroll-x-contain pb-2.5', inset)}>
              {collections.map((c) => (
                <SortableCard key={c.url} collection={c} />
              ))}
            </ul>
          </SortableContext>
        </DndContext>
      ) : (
        <ul className={cx('shelf flex gap-3 overflow-x-auto overscroll-x-contain pb-2.5', inset)}>
          {collections.map((c) => (
            <li key={c.url} className={slot}>
              <ShelfCard collection={c} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

const layoutIcons: Record<CollectionLayout, typeof List> = { photos: Images, cards: LayoutGrid, list: List, timeline: Rows3 }

// posts: what a new collection starts with.
export function CollectionForm({
  collection,
  posts,
  onClose,
  onSaved,
  onDelete,
}: {
  collection?: Collection
  posts?: string[]
  onClose: () => void
  onSaved?: (collection: Collection) => void
  onDelete?: () => void
}) {
  const refresh = useRefresh()
  const [name, setName] = useState(collection?.name ?? '')
  const [summary, setSummary] = useState(collection?.summary ?? '')
  const [layout, setLayout] = useState<CollectionLayout>(collection?.layout ?? 'list')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const input = { name: name.trim(), summary: summary.trim(), layout }
      const saved = collection
        ? await call<Collection>('collection_update', { url: collection.url, ...input })
        : await call<Collection>('collection_create', { ...input, posts })
      onClose()
      onSaved?.(saved)
      void refresh('collections')
    } catch (err) {
      setError(errorMessage(err))
      setBusy(false)
    }
  }

  return (
    <Dialog open onClose={onClose} title={collection ? t.collections.settings : t.collections.new} wide>
      <div className="space-y-4">
        <Field label={t.collections.name}>
          <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={100} autoFocus={!collection} placeholder={t.collections.namePlaceholder} />
        </Field>
        <Field label={t.collections.summary}>
          <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} rows={2} maxLength={500} />
        </Field>
        <div>
          <div className="mb-1.5 text-[13px] font-medium text-soft">{t.collections.layout}</div>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" role="radiogroup" aria-label={t.collections.layout}>
            {(Object.keys(layoutIcons) as CollectionLayout[]).map((value) => {
              const Icon = layoutIcons[value]
              const active = value === layout
              return (
                <button
                  key={value}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  onClick={() => setLayout(value)}
                  className={cx(
                    'flex min-w-0 flex-col items-center gap-1.5 rounded-xl border px-2 py-3 text-center text-[13px] leading-tight font-medium transition-colors',
                    active ? 'border-accent bg-accent-soft' : 'border-line hover:bg-sunken',
                  )}
                >
                  <Icon className={cx('size-5', active ? 'text-accent' : 'text-muted')} strokeWidth={1.8} />
                  {t.collections.layouts[value]}
                </button>
              )
            })}
          </div>
        </div>
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          {onDelete && (
            <Button variant="danger" className="mr-auto" onClick={onDelete}>
              {t.post.delete}
            </Button>
          )}
          <Button onClick={onClose}>{t.common.cancel}</Button>
          <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={save}>
            {collection ? t.common.save : t.collections.create}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

// CollectionPicker chooses among the owner's collections, or a new one.
export function CollectionPicker({
  collections,
  chosen,
  onToggle,
  onClose,
}: {
  // Left out, it loads them itself.
  collections?: Collection[]
  chosen: (collection: Collection) => boolean
  onToggle: (collection: Collection, on: boolean) => void
  onClose: () => void
}) {
  const own = useCollections()
  const [creating, setCreating] = useState(false)
  const list = collections ?? own.data
  if (creating) return <CollectionForm onClose={() => setCreating(false)} onSaved={(c) => onToggle(c, true)} />
  return (
    <Dialog open onClose={onClose} title={t.collections.addTo}>
      {!list ? (
        own.isError ? <ErrorNote>{errorMessage(own.error)}</ErrorNote> : <Loading />
      ) : list.length === 0 ? (
        <p className="text-sm text-soft">{t.collections.none}</p>
      ) : (
        <div className="-mx-2">
          {list.map((c) => {
            const on = chosen(c)
            return (
              <button
                key={c.url}
                type="button"
                role="checkbox"
                aria-checked={on}
                onClick={() => onToggle(c, !on)}
                className="flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left transition-colors hover:bg-sunken"
              >
                <Cover collection={c} className="h-11 w-14 shrink-0" small />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[15px] font-medium">{c.name}</span>
                  <span className="block text-[13px] text-muted">{t.collections.posts(c.count)}</span>
                </span>
                <Tick on={on} />
              </button>
            )
          })}
        </div>
      )}
      <div className="mt-4 flex justify-between gap-2">
        <Button onClick={() => setCreating(true)}>
          <Plus className="size-4" /> {t.collections.new}
        </Button>
        <Button variant="primary" onClick={onClose}>
          {t.common.done}
        </Button>
      </div>
    </Dialog>
  )
}

export function Tick({ on }: { on: boolean }) {
  return (
    <span className={cx('flex size-5.5 shrink-0 items-center justify-center rounded-full border', on ? 'border-accent bg-accent text-on-accent' : 'border-muted/50')}>
      {on && <Check className="size-3.5" strokeWidth={3} />}
    </span>
  )
}

// AddToCollection puts a post in collections and takes it out, right away.
export function AddToCollection({ post, onClose }: { post: string; onClose: () => void }) {
  const client = useQueryClient()
  const refresh = useRefresh()
  const toast = useToast()
  const key = ['collections', 'with', post]
  const list = useQuery({ queryKey: key, queryFn: () => call<{ collections: Collection[] }>('collection_list', { post }).then((r) => r.collections) })
  const toggle = async (collection: Collection, on: boolean) => {
    client.setQueryData<Collection[]>(key, (old) => old?.map((c) => (c.url === collection.url ? { ...c, contains: on } : c)))
    try {
      await call(on ? 'collection_add' : 'collection_remove', { url: collection.url, posts: [post] })
      toast(on ? t.collections.added(collection.name) : t.collections.removed(collection.name))
    } catch (err) {
      toast(errorMessage(err))
    }
    await refresh('collections')
  }
  if (!list.data) return null
  return <CollectionPicker collections={list.data} chosen={(c) => !!c.contains} onToggle={toggle} onClose={onClose} />
}
