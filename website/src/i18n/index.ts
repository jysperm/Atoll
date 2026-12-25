import { account, repo } from '../lib/links'
import { de } from './de'
import { en, type Messages } from './en'
import { es } from './es'
import { fr } from './fr'
import { it } from './it'
import { ja } from './ja'
import { ko } from './ko'
import { pt } from './pt'
import { ru } from './ru'
import { th } from './th'
import { zh } from './zh'
import { zhTW } from './zh-tw'

// Every language has the same addresses. The pages of the others than English
// are built below their code, where worker.ts gets them for a visitor who chose
// one. So links leave the language out.
export const languages = {
  en: { name: 'English', tag: 'en', messages: en },
  zh: { name: '简体中文', tag: 'zh-CN', messages: zh },
  'zh-tw': { name: '繁體中文', tag: 'zh-TW', messages: zhTW },
  ja: { name: '日本語', tag: 'ja', messages: ja },
  ko: { name: '한국어', tag: 'ko', messages: ko },
  th: { name: 'ไทย', tag: 'th', messages: th },
  es: { name: 'Español', tag: 'es', messages: es },
  pt: { name: 'Português (Brasil)', tag: 'pt-BR', messages: pt },
  fr: { name: 'Français', tag: 'fr', messages: fr },
  de: { name: 'Deutsch', tag: 'de', messages: de },
  it: { name: 'Italiano', tag: 'it', messages: it },
  ru: { name: 'Русский', tag: 'ru', messages: ru },
} satisfies Record<string, { name: string; tag: string; messages: Messages }>

export type Language = keyof typeof languages

export const codes = Object.keys(languages) as Language[]

// Splits the place where a page is built into its language and its address.
function locate(url: URL): { lang: Language; path: string } {
  const path = url.pathname.replace(/\.html$/, '').replace(/^\/index$/, '/')
  const [, first, rest] = /^\/([^/]*)(.*)$/.exec(path)!
  return first !== 'en' && first in languages ? { lang: first as Language, path: rest || '/' } : { lang: 'en', path }
}

// What a page or component needs to speak its language.
export function useLanguage(url: URL) {
  const { lang, path } = locate(url)
  const messages: Messages = languages[lang].messages
  // Turns [text](/path) in a message into links. {repo} and {account} stand
  // for the project's addresses.
  const linked = (text: string) =>
    text.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, label, to) => {
      const target = to.replace('{repo}', repo).replace('{account}', account)
      return `<a href="${target}">${label}</a>`
    })
  return { lang, path, tag: languages[lang].tag, t: messages, linked }
}

// For pages that are the same file in every language, src/pages/[...lang].
export const languagePaths = () => codes.map((lang) => ({ params: { lang: lang === 'en' ? undefined : lang } }))
