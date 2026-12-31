import type { Language } from '../../lib/languages'
import type { Warning } from '../../lib/warnings'
import { de } from './de'
import { en } from './en'
import { es } from './es'
import { fr } from './fr'
import { it } from './it'
import { ja } from './ja'
import { ko } from './ko'
import { pt } from './pt'
import { ru } from './ru'
import { th } from './th'
import { zh } from './zh'
import { zhTW } from './zh-TW'

type With<A extends string> = `${string}{${A}}${string}`
type WithBoth<A extends string, B extends string> = With<A> & With<B>

// What notifications say. They are apart from the other messages, and plain
// text, because the service worker shows them too: it has no page to take the
// language from and carries all of them.
export interface Sentences {
  aGroup: string
  aPage: string
  replied: With<'who'>
  mentioned: With<'who'>
  // Instead of the two above, for posts that say so.
  askedAgent: With<'who'>
  wantsYou: With<'who'>
  drafted: With<'who'>
  quoted: With<'who'>
  // By one person. The page puts together everyone who reacted.
  reacted: With<'who'>
  followed: With<'who'>
  moved: WithBoth<'who', 'domain'>
  invited: WithBoth<'who', 'group'>
  askedToJoin: WithBoth<'who', 'group'>
  joined: WithBoth<'who', 'group'>
  left: WithBoth<'who', 'group'>
  youJoined: With<'group'>
  // who is the site.
  linked: With<'who'>
  // For kinds that this version does not know.
  other: string
  // What stands for the text of a post with one of the warnings the protocol defines.
  warnings: Record<Warning, string>
}

export const sentences: Record<Language, Sentences> = {
  en,
  'zh-CN': zh,
  'zh-TW': zhTW,
  ja,
  ko,
  th,
  es,
  'pt-BR': pt,
  fr,
  de,
  it,
  ru,
}
