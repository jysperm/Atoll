import { closestCenter, DndContext, KeyboardSensor, MouseSensor, TouchSensor, useSensor, useSensors, type DragEndEvent } from '@dnd-kit/core'
import { restrictToParentElement } from '@dnd-kit/modifiers'
import { arrayMove, rectSortingStrategy, SortableContext, sortableKeyboardCoordinates, useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { X } from 'lucide-react'
import { cx } from '../lib/format'
import { t } from '../lib/i18n'
import type { Media } from '../lib/types'
import { Spinner } from './ui'

export interface Attached {
  key: number
  file?: File
  media?: Media
  preview: string
  alt: string
  uploading: boolean
}

// Escape gives up the drag, and must not also close the dialog around it.
const claimEscape = (event: KeyboardEvent) => {
  if (event.key === 'Escape') event.preventDefault()
}

const startDrag = () => {
  document.body.classList.add('dragging')
  window.addEventListener('keydown', claimEscape, true)
}

const endDrag = () => {
  document.body.classList.remove('dragging')
  window.removeEventListener('keydown', claimEscape, true)
}

// Changes are given as functions of the list, which uploads change meanwhile.
export function Attachments({ items, onChange, onDescribe }: { items: Attached[]; onChange: (change: (list: Attached[]) => Attached[]) => void; onDescribe: (item: Attached) => void }) {
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 4 } }),
    // Held in place first, so that a swipe still scrolls the page.
    useSensor(TouchSensor, { activationConstraint: { delay: 180, tolerance: 8 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
  const drop = ({ active, over }: DragEndEvent) => {
    endDrag()
    if (!over || active.id === over.id) return
    onChange((list) => {
      const from = list.findIndex((a) => a.key === active.id)
      const to = list.findIndex((a) => a.key === over.id)
      return from < 0 || to < 0 ? list : arrayMove(list, from, to)
    })
  }
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCenter}
      modifiers={[restrictToParentElement]}
      onDragStart={startDrag}
      onDragCancel={endDrag}
      onDragEnd={drop}
    >
      <SortableContext items={items.map((a) => a.key)} strategy={rectSortingStrategy} disabled={items.length < 2}>
        <div className="mt-2 flex flex-wrap gap-2">
          {items.map((item) => (
            <Tile
              key={item.key}
              item={item}
              movable={items.length > 1}
              onRemove={() => onChange((list) => list.filter((a) => a.key !== item.key))}
              onDescribe={() => onDescribe(item)}
            />
          ))}
        </div>
      </SortableContext>
    </DndContext>
  )
}

function Tile({ item, movable, onRemove, onDescribe }: { item: Attached; movable: boolean; onRemove: () => void; onDescribe: () => void }) {
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id: item.key })
  const name = item.file?.name ?? item.media?.mime
  return (
    <div
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cx('relative size-24 overflow-hidden rounded-xl border border-line bg-sunken select-none', isDragging && 'z-10 shadow-lg')}
    >
      {item.preview ? (
        <img src={item.preview} alt={item.alt} className="size-full object-cover" />
      ) : (
        <div className="flex size-full items-center justify-center px-2 text-center text-xs text-muted">{name}</div>
      )}
      {item.uploading && (
        <div className="absolute inset-0 flex items-center justify-center bg-surface/70">
          <Spinner />
        </div>
      )}
      {movable && (
        <button
          ref={setActivatorNodeRef}
          type="button"
          {...attributes}
          {...listeners}
          aria-label={t.settings.move(item.alt || name)}
          title={t.settings.dragToMove}
          className="absolute inset-0 cursor-grab rounded-[inherit] ring-accent/50 ring-inset [-webkit-touch-callout:none] hover:ring-2"
        />
      )}
      <button
        type="button"
        aria-label={t.common.remove}
        onClick={onRemove}
        className="absolute top-1 right-1 flex size-6 items-center justify-center rounded-full bg-black/60 text-white hover:bg-black/80"
      >
        <X className="size-3.5" />
      </button>
      {item.media && !item.uploading && (
        <button
          type="button"
          onClick={onDescribe}
          className={cx(
            'absolute bottom-1 left-1 rounded-md px-1.5 py-0.5 text-[10px] font-semibold tracking-wide',
            item.alt ? 'bg-accent text-on-accent' : 'bg-black/60 text-white hover:bg-black/80',
          )}
        >
          ALT
        </button>
      )}
    </div>
  )
}
