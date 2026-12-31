import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ButtonHTMLAttributes,
  type ComponentProps,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react'
import { createPortal } from 'react-dom'
import { Bot, Check, ChevronDown, LoaderCircle, PanelRight, X } from 'lucide-react'
import { cx, defaultAvatar, displayName } from '../lib/format'
import { t } from '../lib/i18n'
import { nameTab } from '../lib/title'
import { useSide } from '../lib/side'
import type { Person } from '../lib/types'
import { useViewer } from '../lib/viewer'

// --- Buttons ---

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'

const variants: Record<Variant, string> = {
  primary: 'bg-accent text-on-accent hover:bg-accent-strong disabled:opacity-50',
  secondary: 'border border-line bg-surface text-ink hover:bg-sunken disabled:opacity-50',
  ghost: 'text-soft hover:bg-sunken hover:text-ink disabled:opacity-50',
  danger: 'border border-line bg-surface text-danger hover:bg-danger-soft disabled:opacity-50',
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: 'sm' | 'md'
  busy?: boolean
}

export function Button({ variant = 'secondary', size = 'md', busy, className, children, disabled, ...rest }: ButtonProps) {
  return (
    <button
      type="button"
      {...rest}
      disabled={disabled || busy}
      className={cx(
        'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-full font-medium transition-colors',
        size === 'sm' ? 'h-8 px-3.5 text-[13px]' : 'h-9.5 px-4.5 text-sm',
        variants[variant],
        className,
      )}
    >
      {busy && <LoaderCircle className="size-4 animate-spin" aria-hidden />}
      {children}
    </button>
  )
}

// AskButton starts a question to someone's agent. Beside "Follow" on a phone there is room for its icon only.
export function AskButton({ name, note, onClick }: { name: string; note?: string; onClick: () => void }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  return (
    <Button
      aria-label={t.ask.person(name)}
      aria-description={note}
      onPointerEnter={(event) => event.pointerType === 'mouse' && setAnchor(event.currentTarget)}
      onPointerLeave={() => setAnchor(null)}
      onClick={() => {
        setAnchor(null)
        onClick()
      }}
      className="max-sm:size-9.5 max-sm:px-0"
    >
      <Bot className="size-4" aria-hidden /> <span className="max-sm:hidden">{t.ask.theirs}</span>
      {anchor && (
        <Popover anchor={anchor} align="center" className="max-w-64 px-3 py-1.5 text-[13px] text-ink">
          {note || t.ask.person(name)}
        </Popover>
      )}
    </Button>
  )
}

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  label: string
  active?: boolean
}

export function IconButton({ label, active, className, children, ...rest }: IconButtonProps) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      {...rest}
      className={cx(
        'inline-flex size-8.5 shrink-0 items-center justify-center rounded-full transition-colors disabled:opacity-40',
        active ? 'bg-accent-soft text-accent' : 'text-muted hover:bg-sunken hover:text-ink',
        className,
      )}
    >
      {children}
    </button>
  )
}

// --- Form fields ---

// iOS zooms the page in on a field with text under 16px, which pushes dialogs
// and what is beside the field off the screen.
export const fieldText = 'text-[15px] pointer-coarse:text-[16px]'

const fieldClass =
  `${fieldText} w-full rounded-xl border border-line bg-surface px-3.5 py-2 text-ink placeholder:text-muted transition-colors focus:border-accent focus:outline-none focus-visible:outline-none focus:ring-2 focus:ring-accent/20`

export function Input({ className, ...rest }: ComponentProps<'input'>) {
  return <input {...rest} className={cx(fieldClass, className)} />
}

export function Textarea({ className, ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...rest} className={cx(fieldClass, 'resize-y leading-relaxed', className)} />
}

// Select draws its own arrow: the browser's sits against the rounded edge.
export function Select({ className, compact, children, ...rest }: SelectHTMLAttributes<HTMLSelectElement> & { compact?: boolean }) {
  return (
    <span className={cx('relative inline-flex min-w-0', className)}>
      <select {...rest} className={cx(fieldClass, 'cursor-pointer appearance-none truncate', compact ? 'pr-6.5 pl-2.5 sm:pl-3.5' : 'pr-8.5')}>
        {children}
      </select>
      <ChevronDown className={cx('pointer-events-none absolute top-1/2 size-4 -translate-y-1/2 text-muted', compact ? 'right-2' : 'right-3')} aria-hidden />
    </span>
  )
}

export function Field({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1.5 block text-[13px] font-medium text-soft">{label}</span>
      {children}
      {hint && <span className="mt-1.5 block text-[13px] text-muted">{hint}</span>}
    </label>
  )
}

interface Choice<T extends string> {
  value: T
  label: string
  hint?: string
}

export function Choices<T extends string>(props: { value: T; onChange: (value: T) => void; options: Choice<T>[]; name: string }) {
  return (
    <div className="space-y-1.5" role="radiogroup">
      {props.options.map((option) => {
        const active = option.value === props.value
        return (
          <label
            key={option.value}
            className={cx(
              'flex cursor-pointer items-start gap-3 rounded-xl border px-3.5 py-2.5 transition-colors',
              active ? 'border-accent bg-accent-soft' : 'border-line hover:bg-sunken',
            )}
          >
            <input
              type="radio"
              name={props.name}
              className="mt-1 accent-(--color-accent)"
              checked={active}
              onChange={() => props.onChange(option.value)}
            />
            <span>
              <span className="block text-sm font-medium">{option.label}</span>
              {option.hint && <span className="block text-[13px] text-muted">{option.hint}</span>}
            </span>
          </label>
        )
      })}
    </div>
  )
}

export function Switch({ label, checked, busy, disabled, onChange }: { label: ReactNode; checked: boolean; busy?: boolean; disabled?: boolean; onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled || busy}
      onClick={() => onChange(!checked)}
      className="group flex w-full items-center justify-between gap-4 text-left text-sm font-medium disabled:opacity-50"
    >
      {label}
      <span className={cx('flex h-6 w-10.5 shrink-0 rounded-full p-0.5 transition-colors', checked ? 'bg-accent' : 'bg-line')}>
        <span className={cx('size-5 rounded-full bg-white shadow-sm transition-transform', checked && 'translate-x-4.5')} />
      </span>
    </button>
  )
}

export function Segmented<T extends string>(props: { value: T; onChange: (value: T) => void; options: { value: T; label: ReactNode }[] }) {
  return (
    <div className="inline-flex rounded-full bg-sunken p-0.5" role="tablist">
      {props.options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="tab"
          aria-selected={option.value === props.value}
          onClick={() => props.onChange(option.value)}
          className={cx(
            'flex h-7.5 items-center gap-1.5 rounded-full px-3.5 text-[13px] font-medium whitespace-nowrap transition-colors',
            props.options.length > 2 && 'max-sm:px-2.5',
            option.value === props.value ? 'bg-surface text-ink shadow-sm' : 'text-muted hover:text-ink',
          )}
        >
          {option.label}
        </button>
      ))}
    </div>
  )
}

// --- People ---

export function Avatar({ person, size = 40, className }: { person: Person; size?: number; className?: string }) {
  const [broken, setBroken] = useState(false)
  const style = { width: size, height: size }
  if (person.avatar && !broken) {
    return (
      <img
        src={person.avatar}
        alt=""
        loading="lazy"
        onError={() => setBroken(true)}
        style={style}
        className={cx('shrink-0 rounded-full bg-sunken object-cover', className)}
      />
    )
  }
  return (
    <span aria-hidden style={{ ...style, background: defaultAvatar(person.domain) }} className={cx('inline-block shrink-0 rounded-full align-top', className)} />
  )
}

// Holds the icon of what is not a person, such as a website, in the shape that
// groups have: only people are round.
export function Tile({ size, className, children }: { size: number; className?: string; children: ReactNode }) {
  return (
    <span style={{ width: size, height: size, borderRadius: size * 0.28 }} className={cx('flex shrink-0 items-center justify-center', className)}>
      {children}
    </span>
  )
}

export function PersonLine({ person, trailing }: { person: Person; trailing?: ReactNode }) {
  return (
    <div className="flex min-w-0 items-center gap-3">
      <Avatar person={person} size={40} />
      <div className="min-w-0 flex-1">
        <div className="truncate font-medium">{displayName(person)}</div>
        <div className="truncate text-[13px] text-muted">@{person.domain}</div>
      </div>
      {trailing}
    </div>
  )
}

// --- Feedback ---

export function Spinner({ className }: { className?: string }) {
  return <LoaderCircle className={cx('size-5 animate-spin text-muted', className)} aria-label={t.common.loading} />
}

export function Loading() {
  return (
    <div className="flex justify-center py-16">
      <Spinner />
    </div>
  )
}

export function Empty({ title, children, icon }: { title: string; children?: ReactNode; icon?: ReactNode }) {
  return (
    <div className="mx-auto max-w-sm px-6 py-16 text-center">
      {icon && <div className="mx-auto mb-4 flex size-12 items-center justify-center rounded-full bg-sunken text-muted">{icon}</div>}
      <div className="font-medium">{title}</div>
      {children && <div className="mt-1.5 text-sm text-muted">{children}</div>}
    </div>
  )
}

export function ErrorNote({ children, className }: { children: ReactNode; className?: string }) {
  if (!children) return null
  return (
    <div role="alert" className={cx('rounded-xl bg-danger-soft px-3.5 py-2.5 text-sm text-danger', className)}>
      {children}
    </div>
  )
}

// Says that a person now publishes from another domain. children is the link there.
export function MovedNote({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="mt-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-1 rounded-xl bg-accent-soft px-3.5 py-2.5 text-sm">
      <span>{t.people.hasMoved(name)}</span>
      {children}
    </div>
  )
}

export function Badge({ children, tone = 'neutral' }: { children: ReactNode; tone?: 'neutral' | 'accent' | 'danger' }) {
  return (
    <span
      className={cx(
        'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium',
        tone === 'accent' && 'bg-accent-soft text-accent',
        tone === 'danger' && 'bg-danger-soft text-danger',
        tone === 'neutral' && 'bg-sunken text-soft',
      )}
    >
      {children}
    </span>
  )
}

export function ExpBadge() {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  return (
    <span
      onPointerEnter={(event) => event.pointerType === 'mouse' && setAnchor(event.currentTarget)}
      onPointerLeave={() => setAnchor(null)}
      className="inline-flex shrink-0 cursor-default items-center rounded-md border border-accent/25 bg-accent-soft px-1.5 py-0.5 text-[10px] leading-none font-semibold tracking-wider text-accent uppercase"
    >
      EXP
      {anchor && (
        <Popover anchor={anchor} align="center" className="px-3 py-1.5 text-[13px] text-ink whitespace-nowrap">
          {t.nav.experimental}
        </Popover>
      )}
    </span>
  )
}

// --- Toasts ---

const ToastContext = createContext<(message: string) => void>(() => {})

export function useToast() {
  return useContext(ToastContext)
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<{ id: number; message: string }[]>([])
  const next = useRef(1)
  const show = useCallback((message: string) => {
    const id = next.current++
    setToasts((list) => [...list, { id, message }])
    setTimeout(() => setToasts((list) => list.filter((toast) => toast.id !== id)), 4200)
  }, [])
  return (
    <ToastContext.Provider value={show}>
      {children}
      <div className="pointer-events-none fixed inset-x-0 bottom-20 z-50 flex flex-col items-center gap-2 px-4 md:bottom-8" aria-live="polite">
        {toasts.map((toast) => (
          <div key={toast.id} className="animate-rise rounded-full bg-ink px-4 py-2 text-sm text-canvas shadow-lg">
            {toast.message}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}

// --- Overlays ---

// Keeps the page behind an overlay from scrolling.
export function useScrollLock(locked: boolean) {
  useEffect(() => {
    if (!locked) return
    const overflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = overflow
    }
  }, [locked])
}

// Pinch zoom also shrinks the visual viewport, so it does not count.
function keyboardUp(viewport: VisualViewport): boolean {
  return Math.abs(viewport.scale - 1) < 0.01 && window.innerHeight - viewport.height > 100
}

// useKeyboard says whether the on-screen keyboard is up.
export function useKeyboard(): boolean {
  const [up, setUp] = useState(false)
  useEffect(() => {
    const viewport = window.visualViewport
    if (!viewport) return
    const update = () => setUp(keyboardUp(viewport))
    viewport.addEventListener('resize', update)
    return () => viewport.removeEventListener('resize', update)
  }, [])
  return up
}

// useVisibleArea is the part of the screen the on-screen keyboard leaves, while
// it is up. iOS lays the keyboard over the page without resizing it, so a sheet
// held to the bottom would sit behind the keyboard; the dialog fits itself to
// this area instead.
function useVisibleArea(active: boolean) {
  const [area, setArea] = useState<{ top: number; height: number } | null>(null)
  useEffect(() => {
    const viewport = window.visualViewport
    if (!active || !viewport) return
    const update = () => {
      setArea(keyboardUp(viewport) ? { top: viewport.offsetTop, height: viewport.height } : null)
    }
    update()
    viewport.addEventListener('resize', update)
    viewport.addEventListener('scroll', update)
    return () => {
      viewport.removeEventListener('resize', update)
      viewport.removeEventListener('scroll', update)
      setArea(null)
    }
  }, [active])
  return area
}

// On phones every sheet takes at least half the screen, so a short one does not
// sit at the very bottom; longer forms grow past it. half holds it at exactly
// half, for lists that would otherwise grow as they load. An alert, for a
// confirmation, is a small box in the middle of the screen instead.
export function Dialog(props: {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
  wide?: boolean
  half?: boolean
  alert?: boolean
}) {
  const { open, onClose } = props
  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => event.key === 'Escape' && !event.defaultPrevented && onClose()
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open, onClose])
  useScrollLock(open)
  const visible = useVisibleArea(open)
  const box = useRef<HTMLDivElement>(null)
  // Fitting above the keyboard can leave the field it came up for out of sight.
  useEffect(() => {
    const field = document.activeElement
    if (visible?.height && field && box.current?.contains(field)) field.scrollIntoView({ block: 'center' })
  }, [visible?.height])
  if (!open) return null
  return createPortal(
    <div
      className={cx('fixed inset-0 z-40 flex justify-center', props.alert ? 'items-center p-6' : 'items-end sm:items-center sm:p-6')}
      style={visible ? { top: visible.top, height: visible.height, bottom: 'auto' } : undefined}
    >
      <div className="animate-fade absolute inset-0 bg-black/45 backdrop-blur-[2px]" onClick={onClose} />
      <div
        ref={box}
        role="dialog"
        aria-modal="true"
        aria-label={props.title}
        className={cx(
          'animate-rise relative flex max-h-[92%] w-full flex-col bg-surface shadow-2xl',
          props.alert ? 'max-w-md rounded-3xl' : cx('rounded-t-3xl sm:rounded-3xl', props.wide ? 'sm:max-w-xl' : 'sm:max-w-md'),
          !props.alert && (props.half ? 'max-sm:h-[min(50dvh,92%)]' : 'max-sm:min-h-[min(50dvh,92%)]'),
        )}
      >
        <div className="flex items-center justify-between px-5 pt-4 pb-2">
          <h2 className="text-base font-semibold">{props.title}</h2>
          <IconButton label={t.common.close} onClick={onClose} className="-mr-2">
            <X className="size-4.5" />
          </IconButton>
        </div>
        <div className="overflow-y-auto rounded-b-[inherit] px-5 pt-1 pb-5">{props.children}</div>
      </div>
    </div>,
    document.body,
  )
}

// Closes a menu on a press outside it or on Escape. On a touch screen that press
// does nothing else, so that what is under it does not open as well; with a mouse
// it also does what it normally does, as is usual on a computer.
//
// The menu closes on pointerdown, as iOS sends no click for a tap on something
// that is not clickable, and the click that may follow is dropped.
function useDismiss(active: boolean, onClose: (() => void) | undefined, inside: (target: Node) => boolean) {
  const latest = useRef({ onClose, inside })
  useEffect(() => {
    latest.current = { onClose, inside }
  })
  useEffect(() => {
    if (!active) return
    const onPointer = (event: PointerEvent) => {
      if (latest.current.inside(event.target as Node)) return
      if (event.pointerType !== 'mouse') dropPress()
      latest.current.onClose?.()
    }
    const onKey = (event: KeyboardEvent) => event.key === 'Escape' && latest.current.onClose?.()
    document.addEventListener('pointerdown', onPointer, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [active])
}

// Drops the rest of the press that has just begun. It outlives the menu, which
// is gone by the time of the click, and ends with whatever comes next.
function dropPress() {
  const listeners = new AbortController()
  const options = { capture: true, signal: listeners.signal }
  const end = () => listeners.abort()
  // Keeps a text field from taking the focus and opening the keyboard.
  document.addEventListener('mousedown', (event) => event.preventDefault(), options)
  document.addEventListener(
    'click',
    (event) => {
      event.preventDefault()
      event.stopPropagation()
      end()
    },
    options,
  )
  for (const next of ['pointerdown', 'pointercancel', 'keydown']) document.addEventListener(next, end, options)
}

interface MenuItem {
  label: string
  icon?: ReactNode
  onSelect: () => void
  danger?: boolean
  checked?: boolean
}

// Menu opens from an icon, or from a button with a text when text is given.
export function Menu(props: {
  items: (MenuItem | false | null | undefined)[]
  label: string
  children: ReactNode
  className?: string
  text?: boolean
  align?: 'start' | 'end'
}) {
  const { items, label, children, className, text, align = 'end' } = props
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const ref = useRef<HTMLDivElement>(null)
  const shown = items.filter(Boolean) as MenuItem[]
  if (shown.length === 0) return null
  const open = !!anchor
  const toggle = () => setAnchor((v) => (v ? null : ref.current))
  return (
    <div ref={ref} className="relative">
      {text ? (
        <Button size="sm" variant="ghost" aria-haspopup="menu" aria-expanded={open} className={className} onClick={toggle}>
          {children}
        </Button>
      ) : (
        <IconButton label={label} aria-haspopup="menu" aria-expanded={open} className={className} onClick={toggle}>
          {children}
        </IconButton>
      )}
      {anchor && (
        <Popover
          anchor={anchor}
          onClose={() => setAnchor(null)}
          align={align}
          role="menu"
          label={label}
          className="animate-rise max-h-80 w-max max-w-[min(26rem,calc(100vw-2rem))] min-w-52 overflow-y-auto py-1.5"
        >
          {shown.map((item) => (
            <button
              key={item.label}
              type="button"
              role="menuitem"
              onClick={() => {
                setAnchor(null)
                item.onSelect()
              }}
              className={cx(
                'flex w-full items-center gap-2.5 px-3.5 py-2 text-left text-sm transition-colors hover:bg-sunken',
                item.danger ? 'text-danger' : 'text-ink',
              )}
            >
              {item.icon && <span className="text-muted [&>svg]:size-4">{item.icon}</span>}
              <span className="min-w-0 flex-1 truncate">{item.label}</span>
              {item.checked && <Check className="size-4 text-accent" aria-label={t.common.chosen} />}
            </button>
          ))}
        </Popover>
      )}
    </div>
  )
}

// Popover is anchored to an element but drawn above everything, so that
// columns that scroll and boxes with rounded corners do not cut it off.
export function Popover(props: {
  anchor: HTMLElement
  onClose?: () => void
  children: ReactNode
  className?: string
  align?: 'start' | 'center' | 'end'
  role?: string
  label?: string
}) {
  const { anchor, onClose, align = 'start' } = props
  const ref = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const at = anchor.getBoundingClientRect()
      const width = el.offsetWidth
      const height = el.offsetHeight
      const below = at.bottom + 6
      const left = align === 'end' ? at.right - width : align === 'center' ? at.left + at.width / 2 - width / 2 : at.left
      setPlace({
        left: Math.max(8, Math.min(left, window.innerWidth - width - 8)),
        top: below + height > window.innerHeight - 8 ? Math.max(8, at.top - height - 6) : below,
      })
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    window.addEventListener('scroll', measure, true)
    return () => {
      observer.disconnect()
      window.removeEventListener('scroll', measure, true)
    }
  }, [anchor, align])
  useEffect(() => {
    if (!onClose) return
    const onScroll = () => {
      const at = anchor.getBoundingClientRect()
      if (at.bottom < 0 || at.top > window.innerHeight) onClose()
    }
    window.addEventListener('scroll', onScroll, true)
    return () => window.removeEventListener('scroll', onScroll, true)
  }, [anchor, onClose])
  useDismiss(!!onClose, onClose, (target) => !!ref.current?.contains(target) || anchor.contains(target))
  return createPortal(
    <div
      ref={ref}
      data-stop
      role={props.role ?? (onClose ? 'dialog' : 'tooltip')}
      aria-label={props.label}
      style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? 'visible' : 'hidden' }}
      className={cx('fixed z-50 rounded-2xl border border-line bg-surface shadow-xl', !onClose && 'pointer-events-none', props.className)}
      onClick={(event) => event.stopPropagation()}
    >
      {props.children}
    </div>,
    document.body,
  )
}

export function Tabs<T extends string>(props: { value: T; onChange: (value: T) => void; options: { value: T; label: string }[] }) {
  return (
    <div className="flex border-b border-line" role="tablist">
      {props.options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="tab"
          aria-selected={option.value === props.value}
          onClick={() => props.onChange(option.value)}
          className={cx(
            '-mb-px h-12 flex-1 border-b-2 text-[15px] font-semibold transition-colors',
            option.value === props.value ? 'border-ink text-ink' : 'border-transparent text-muted hover:text-ink',
          )}
        >
          {option.label}
        </button>
      ))}
    </div>
  )
}

export function Confirm(props: {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
  action: string
  onConfirm: () => Promise<unknown>
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const run = async () => {
    setBusy(true)
    setError('')
    try {
      await props.onConfirm()
      props.onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : t.errors.unknown)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open={props.open} onClose={props.onClose} title={props.title} alert>
      <div className="text-sm text-soft">{props.children}</div>
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <div className="mt-5 flex justify-end gap-2">
        <Button onClick={props.onClose}>{t.common.cancel}</Button>
        <Button variant="danger" busy={busy} onClick={run}>
          {props.action}
        </Button>
      </div>
    </Dialog>
  )
}

// --- Page furniture ---

// useTitle names the browser tab after the page; the server names it for
// the first load of a public page, for link previews.
export function useTitle(title: string | undefined) {
  useEffect(() => {
    if (title) nameTab(title)
  }, [title])
}

// The same with whose page it is: visitors are on the owner's site, the owner
// is in Atoll.
export function usePageTitle(title: string) {
  const viewer = useViewer()
  useTitle(`${title} · ${viewer.owner ? 'Atoll' : displayName(viewer.profile) || 'Atoll'}`)
}

// wrap gives a title that people write two lines, where it can be too long for one.
export function PageHeader({ title, badge, back, wrap, children }: { title: string; badge?: ReactNode; back?: ReactNode; wrap?: boolean; children?: ReactNode }) {
  usePageTitle(title)
  const { wide, enabled, setEnabled } = useSide()
  return (
    <header className="sticky top-0 z-20 flex h-13 items-center gap-2 border-b border-line bg-surface/85 px-4 backdrop-blur-md">
      {back}
      <h1 className="flex min-w-0 flex-1 items-center gap-2 text-[17px] font-semibold">
        <span className={wrap ? 'line-clamp-2 leading-5 [overflow-wrap:anywhere]' : 'truncate'}>{title}</span>
        {badge}
      </h1>
      {children}
      {wide && (
        <IconButton
          label={enabled ? t.nav.openOnPage : t.nav.openOnSide}
          aria-pressed={enabled}
          onClick={() => setEnabled(!enabled)}
          className={cx('-mr-1.5', enabled && 'bg-accent-soft text-accent hover:bg-accent-soft hover:text-accent')}
        >
          <PanelRight className="size-4.5" />
        </IconButton>
      )}
    </header>
  )
}

export function Section({ id, title, badge, description, children }: { id?: string; title: string; badge?: ReactNode; description?: ReactNode; children: ReactNode }) {
  return (
    <section id={id} className="scroll-mt-14 border-b border-line px-4 py-6 last:border-b-0 sm:px-6">
      <h2 className="flex items-center gap-2 text-[15px] font-semibold">
        {title}
        {badge}
      </h2>
      {description && <p className="mt-1 text-sm text-muted">{description}</p>}
      <div className="mt-4">{children}</div>
    </section>
  )
}
