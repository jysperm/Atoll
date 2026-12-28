import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { call } from '../lib/api'
import { cx, displayName } from '../lib/format'
import { t } from '../lib/i18n'
import type { Connection, Person } from '../lib/types'
import { Avatar } from './ui'

// useFollowing shares the People page's cache.
export function useFollowing(enabled = true): Connection[] {
  const following = useQuery({
    queryKey: ['person', 'following'],
    queryFn: () => call<{ people: Connection[] }>('following_list'),
    enabled,
  })
  return (following.data?.people ?? []).filter((p) => !p.self)
}

// matchPeople finds people by domain or name. Those whose domain or a word
// of whose name starts with what has been typed come first, then the order
// given; four people fit above a phone's keyboard.
export function matchPeople(people: Person[], typed: string, taken: Set<string>): Person[] {
  const query = typed.trim().replace(/^@/, '').toLowerCase()
  if (!query) return []
  const found = new Map<string, Person>()
  for (const p of people) {
    if (found.has(p.domain) || taken.has(p.domain)) continue
    if (p.domain.toLowerCase().includes(query) || (p.name ?? '').toLowerCase().includes(query)) found.set(p.domain, p)
  }
  if (found.size === 1 && found.has(query)) return []
  const starts = (p: Person) => p.domain.toLowerCase().startsWith(query) || ` ${p.name ?? ''}`.toLowerCase().includes(' ' + query)
  const rank = (p: Person) => (p.domain === query ? 0 : starts(p) ? 1 : 2)
  return [...found.values()].sort((a, b) => rank(a) - rank(b)).slice(0, 4)
}

// The part of the screen a phone's keyboard leaves, in the coordinates of
// getBoundingClientRect. With the keyboard up on a scrolled page, offsetTop is
// not in those on iOS.
function visibleArea(): { top: number; bottom: number } {
  const viewport = window.visualViewport
  if (!viewport) return { top: 0, bottom: window.innerHeight }
  const top = viewport.pageTop - window.scrollY
  return { top, bottom: top + viewport.height }
}

// usePeopleSuggestions is the list under a text field, and the keys that work it
// from there. It stays closed until reopened by typing.
//
// It pushes down what is below it, as a list laid over the page lost track of
// the field when a phone's keyboard moved it. In a text of many lines that can
// be far from the caret, behind the keyboard: with line, which says where the
// line being written is on the screen, the list lies next to that line, in the
// nearest positioned element, so that it still moves with the text.
export function usePeopleSuggestions(people: Person[], typed: string, onPick: (person: Person) => void, line?: () => { top: number; bottom: number }) {
  const id = useId()
  const element = useRef<HTMLDivElement>(null)
  const composing = useRef(false)
  const [dismissed, setDismissed] = useState(true)
  // null until the owner moves it.
  const [moved, setMoved] = useState<number | null>(null)
  const open = !dismissed && people.length > 0
  // Enter takes the first person, except from what may be the whole domain of
  // someone who is not in the list.
  const highlight = moved ?? (typed.includes('.') ? -1 : 0)

  useLayoutEffect(() => {
    if (!open || line || !element.current) return
    element.current.scrollIntoView({ block: 'nearest' })
    // The browser does not count what a phone's keyboard covers.
    const covered = element.current.getBoundingClientRect().bottom + 8 - visibleArea().bottom
    if (covered > 0) window.scrollBy(0, covered)
  }, [open, !line, people.length])
  useLayoutEffect(() => {
    const el = element.current
    const parent = el?.offsetParent?.getBoundingClientRect()
    if (!el || !line || !parent) return
    const { top, bottom } = line()
    const area = visibleArea()
    const above = top - area.top
    const below = area.bottom - bottom
    const over = below < el.offsetHeight + 16 && above > below
    el.style.top = over ? 'auto' : `${bottom - parent.top}px`
    el.style.bottom = over ? `${parent.bottom - top}px` : 'auto'
  })

  const reopen = (event: React.ChangeEvent) => {
    composing.current = (event.nativeEvent as InputEvent).isComposing
    setMoved(null)
    setDismissed(false)
  }
  const close = () => setDismissed(true)
  const pick = (person: Person) => {
    close()
    const field = document.activeElement
    if (!composing.current || !(field instanceof HTMLElement)) return onPick(person)
    // An input method left composing goes on with the text that is replaced
    // here, and loses what is typed next. Leaving the field ends that, but iOS
    // does not notice when the focus is back at once.
    composing.current = false
    field.blur()
    setTimeout(() => {
      onPick(person)
      field.focus({ preventScroll: true })
    }, 60)
  }

  // Says whether the key was for the list.
  const onKeyDown = (event: React.KeyboardEvent): boolean => {
    // Enter and the arrows also choose among the candidates of an input method.
    if (!open || event.nativeEvent.isComposing || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return false
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      const next = event.key === 'ArrowDown' ? highlight + 1 : highlight < 1 ? people.length - 1 : highlight - 1
      setMoved(next % people.length)
    } else if (event.key === 'Escape') {
      // Closes only the suggestions, not the dialog around them.
      event.stopPropagation()
      close()
    } else if ((event.key === 'Enter' || event.key === 'Tab') && highlight >= 0) {
      pick(people[highlight])
    } else {
      return false
    }
    event.preventDefault()
    return true
  }

  const list: ReactNode = open && (
    <div ref={element} id={id} role="listbox" aria-label={t.nav.people} className={cx('overflow-hidden rounded-xl border border-line bg-surface py-1', line ? 'absolute inset-x-0 z-10 my-1 shadow-lg' : 'mt-1.5')}>
      {people.map((person, i) => (
        <button
          key={person.domain}
          id={`${id}-${i}`}
          type="button"
          role="option"
          aria-selected={i === highlight}
          tabIndex={-1}
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => pick(person)}
          // Not on entering: the list can open under a mouse that is not used.
          onMouseMove={() => setMoved(i)}
          className={cx('flex w-full items-center gap-2.5 px-3.5 py-2 text-left text-sm transition-colors', i === highlight && 'bg-sunken')}
        >
          <Avatar person={person} size={28} />
          <span className="min-w-0 flex-1 truncate">
            <span className="font-medium">{displayName(person)}</span> <span className="text-muted">@{person.domain}</span>
          </span>
        </button>
      ))}
    </div>
  )

  const inputProps = {
    'aria-autocomplete': 'list',
    'aria-controls': id,
    'aria-activedescendant': open && highlight >= 0 ? `${id}-${highlight}` : undefined,
  } as const

  return { open, list, inputProps, onKeyDown, reopen, close }
}
