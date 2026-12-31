import { useEffect, useRef } from 'react'
import type { AudienceKind, Collection, Media, PostLocation } from './types'

// What is being written, kept in this browser until it is published.
export interface Draft {
  content: string
  title: string
  withTitle: boolean
  media: Media[]
  quotes: string[]
  asQuote: boolean
  // Restored with the text, so that something meant for a few people does not
  // come back as a public post.
  audience: AudienceKind
  to: string
  audienceGroup: string
  chosenGroup: string
  assisted: string | null
  // Missing in drafts from before they existed.
  location?: PostLocation | null
  warning?: string
  agents?: '' | 'ask' | 'none'
  collections: Pick<Collection, 'url' | 'name'>[]
}

interface Stored {
  // The version of the post being edited.
  base?: string
  draft: Draft
}

const prefix = 'atoll.draft.'

// A draft of an edit counts only for the version it started from: saving it
// over a later one would undo what was changed since, by an agent for example.
export function loadDraft(key: string, base?: string): Draft | null {
  try {
    const stored = JSON.parse(localStorage.getItem(prefix + key) ?? 'null') as Stored | null
    return stored && stored.base === base ? stored.draft : null
  } catch {
    return null
  }
}

export function clearDraft(key: string) {
  try {
    localStorage.removeItem(prefix + key)
  } catch {
    // Without storage there are no drafts.
  }
}

export function clearDrafts() {
  try {
    for (const key of Object.keys(localStorage)) {
      if (key.startsWith(prefix)) localStorage.removeItem(key)
    }
  } catch {
    // Without storage there are no drafts.
  }
}

// useSavedDraft keeps the draft as it changes; null means nothing worth
// keeping. The same post can have two composers on screen, so one that was not
// touched leaves the other's draft alone.
export function useSavedDraft(key: string, base: string | undefined, draft: Draft | null) {
  const value = draft && JSON.stringify({ base, draft } satisfies Stored)
  const last = useRef(value)
  useEffect(() => {
    if (value === last.current) return
    last.current = value
    if (value === null) return clearDraft(key)
    try {
      localStorage.setItem(prefix + key, value)
    } catch {
      // Storage is off or full: the text lasts as long as the page.
    }
  }, [key, value])
}
