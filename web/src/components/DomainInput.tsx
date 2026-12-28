import { useLayoutEffect, useRef, useState } from 'react'
import type { Person } from '../lib/types'
import { matchPeople, useFollowing, usePeopleSuggestions } from './PeopleSuggestions'
import { Field, Input } from './ui'

const separator = /[\s,，、]+/

export function parseDomains(value: string): string[] {
  return value
    .split(separator)
    .map((part) => part.replace(/^@/, '').replace(/^https?:\/\//, '').replace(/\/.*$/, '').toLowerCase())
    .filter(Boolean)
}

interface Props {
  label: string
  // Only for screen readers, where the label is not shown.
  hideLabel?: boolean
  hint?: string
  placeholder?: string
  autoFocus?: boolean
  // Takes a list of domains rather than one.
  several?: boolean
  // Domains not to suggest.
  exclude?: string[]
  value: string
  onChange: (value: string) => void
  onPick?: (person: Person) => void
  onEnter?: () => void
}

// DomainInput takes the domains of people, and suggests those the owner follows
// by domain or name.
export function DomainInput({ label, hideLabel, hint, placeholder, autoFocus, several, exclude = [], value, onChange, onPick, onEnter }: Props) {
  const input = useRef<HTMLInputElement>(null)
  // Where the caret goes once the person picked is in the text.
  const picked = useRef<number | null>(null)
  const [caret, setCaret] = useState(value.length)
  const { start, end, people } = suggest(useFollowing(), value, caret, exclude, several)

  // Before the next key can arrive, which would otherwise land in the wrong place.
  useLayoutEffect(() => {
    if (picked.current === null) return
    input.current?.setSelectionRange(picked.current, picked.current)
    picked.current = null
  }, [value])

  const suggestions = usePeopleSuggestions(people, value.slice(start, end), (person) => {
    const before = value.slice(0, start) + person.domain
    const after = value.slice(end)
    const next = several && !after.trim() ? before + ', ' : before
    onChange(next + after.trimStart())
    setCaret(next.length)
    picked.current = next.length
    onPick?.(person)
  })

  const field = (
    <Input
      ref={input}
      value={value}
      onChange={(event) => {
        onChange(event.target.value)
        // Not the start: an input method selects what it is composing.
        setCaret(event.target.selectionEnd ?? event.target.value.length)
        suggestions.reopen(event)
      }}
      onKeyDown={(event) => {
        if (!suggestions.onKeyDown(event) && event.key === 'Enter' && !event.nativeEvent.isComposing) onEnter?.()
      }}
      placeholder={placeholder}
      autoFocus={autoFocus}
      autoCapitalize="none"
      autoComplete="off"
      autoCorrect="off"
      spellCheck={false}
      aria-label={hideLabel ? label : undefined}
      role="combobox"
      aria-expanded={suggestions.open}
      {...suggestions.inputProps}
    />
  )

  return (
    <div className="min-w-0 flex-1">
      {hideLabel ? (
        field
      ) : (
        <Field label={label} hint={suggestions.open ? undefined : hint}>
          {field}
        </Field>
      )}
      {suggestions.list}
    </div>
  )
}

// suggest finds people for the part of the text the caret is in, from start to
// end. In a list that is all between two commas, since names have spaces, or
// else the word, since domains can be separated by spaces too.
function suggest(following: Person[], value: string, caret: number, exclude: string[], several?: boolean) {
  const whole = { start: 0, end: value.length }
  const parts = several ? [partAt(value, caret, /[,，、]/), partAt(value, caret, separator)] : [whole]
  for (const part of parts) {
    const others = parseDomains(value.slice(0, part.start) + ' ' + value.slice(part.end))
    const people = matchPeople(following, value.slice(part.start, part.end), new Set([...exclude, ...others]))
    if (people.length > 0) return { ...part, people }
  }
  return { ...whole, people: [] }
}

function partAt(value: string, caret: number, pattern: RegExp) {
  let start = caret
  while (start > 0 && !pattern.test(value[start - 1])) start--
  while (start < caret && value[start] === ' ') start++
  let end = caret
  while (end < value.length && !pattern.test(value[end])) end++
  return { start, end }
}
