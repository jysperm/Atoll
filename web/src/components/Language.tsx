import { useState } from 'react'
import { ChevronDown } from 'lucide-react'
import { errorMessage, request } from '../lib/api'
import { chooseAsVisitor, language, languages, t, type Language } from '../lib/i18n'
import { ErrorNote, Select } from './ui'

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

// The owner's choice, for the whole instance.
export function InstanceLanguage() {
  const [chosen, setChosen] = useState(language)
  const [error, setError] = useState('')
  const choose = async (next: Language) => {
    setChosen(next)
    setError('')
    try {
      await request('PUT', '/api/language', { language: next })
      location.reload()
    } catch (err) {
      setChosen(language)
      setError(errorMessage(err))
    }
  }
  return (
    <>
      <LanguageSelect value={chosen} disabled={chosen !== language} onChange={choose} className="w-60" />
      <ErrorNote className="mt-3">{error}</ErrorNote>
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
