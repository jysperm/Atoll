import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Check, ChevronDown } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { cx } from '../lib/format'
import { chooseAsVisitor, language, languages, t, type Language } from '../lib/i18n'
import type { ReadLanguages } from '../lib/types'
import { Button, ErrorNote, Select, useToast } from './ui'

const options = () =>
  Object.entries(languages).map(([tag, name]) => (
    <option key={tag} value={tag} lang={tag}>
      {name}
    </option>
  ))

export function LanguageSelect({ value, disabled, onChange, className }: { value: Language; disabled?: boolean; onChange: (next: Language) => void; className?: string }) {
  return (
    <Select aria-label={t.nav.language} value={value} disabled={disabled} onChange={(event) => onChange(event.target.value as Language)} className={className}>
      {options()}
    </Select>
  )
}

// What the owner reads: the first is the language of the whole instance and
// what their agent translates to, the others it leaves as they are.
export function ReadingLanguages({ saved }: { saved: ReadLanguages }) {
  const client = useQueryClient()
  const toast = useToast()
  const [first, setFirst] = useState(saved.languages[0])
  const [others, setOthers] = useState(saved.languages.slice(1))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const chosen = [first, ...others.filter((tag) => tag !== first)]
  const changed = !saved.confirmed || chosen.length !== saved.languages.length || chosen[0] !== saved.languages[0] || chosen.some((tag) => !saved.languages.includes(tag))
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const now = await call<ReadLanguages>('languages_set', { languages: chosen })
      if (now.languages[0] !== language) return location.reload()
      setOthers(now.languages.slice(1))
      await Promise.all(['check-in', 'timeline', 'thread', 'person', 'group', 'topics'].map((key) => client.invalidateQueries({ queryKey: [key] })))
      toast(t.settings.saved)
    } catch (err) {
      setError(errorMessage(err))
    }
    setBusy(false)
  }
  return (
    <>
      <LanguageSelect value={first} onChange={setFirst} className="w-60" />
      <h3 className="mt-6 text-sm font-semibold">{t.settings.otherLanguages}</h3>
      <p className="mt-1 text-sm text-muted">{t.settings.otherLanguagesText}</p>
      <div className="mt-3 flex flex-wrap gap-1.5">
        {(Object.keys(languages) as Language[])
          .filter((tag) => tag !== first)
          .map((tag) => {
            const on = others.includes(tag)
            return (
              <button
                key={tag}
                type="button"
                lang={tag}
                aria-pressed={on}
                onClick={() => setOthers(on ? others.filter((other) => other !== tag) : [...others, tag])}
                className={cx(
                  'inline-flex h-8 items-center gap-1 rounded-full border px-3 text-[13px] transition-colors',
                  on ? 'border-accent bg-accent-soft font-medium text-accent' : 'border-line text-soft hover:bg-sunken hover:text-ink',
                )}
              >
                {on && <Check className="size-3.5" aria-hidden />}
                {languages[tag]}
              </button>
            )
          })}
      </div>
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <Button variant="primary" className="mt-4" busy={busy} disabled={!changed} onClick={save}>
        {t.common.save}
      </Button>
    </>
  )
}

// As text among the other text of the footer.
export function VisitorLanguage() {
  return (
    <span className="relative inline-flex hover:text-ink">
      <select
        aria-label={t.nav.language}
        value={language}
        onChange={(event) => chooseAsVisitor(event.target.value as Language)}
        className="field-sizing-content cursor-pointer appearance-none bg-transparent pr-4.5"
      >
        {options()}
      </select>
      <ChevronDown className="pointer-events-none absolute top-1/2 right-0 size-3.5 -translate-y-1/2" aria-hidden />
    </span>
  )
}
