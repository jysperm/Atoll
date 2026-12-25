import { en, type Messages } from '../locales/en'

export type Language = keyof typeof languages

// By the tag that dates and numbers follow, and that the page is marked with.
export const languages = {
  en: 'English',
  'zh-CN': '简体中文',
  'zh-TW': '繁體中文',
  ja: '日本語',
  ko: '한국어',
  th: 'ไทย',
  es: 'Español',
  'pt-BR': 'Português (Brasil)',
  fr: 'Français',
  de: 'Deutsch',
  it: 'Italiano',
  ru: 'Русский',
}

// English is always there; the others are loaded when needed.
const load: Record<Exclude<Language, 'en'>, () => Promise<Messages>> = {
  'zh-CN': () => import('../locales/zh').then((m) => m.zh),
  'zh-TW': () => import('../locales/zh-TW').then((m) => m.zhTW),
  ja: () => import('../locales/ja').then((m) => m.ja),
  ko: () => import('../locales/ko').then((m) => m.ko),
  th: () => import('../locales/th').then((m) => m.th),
  es: () => import('../locales/es').then((m) => m.es),
  'pt-BR': () => import('../locales/pt').then((m) => m.pt),
  fr: () => import('../locales/fr').then((m) => m.fr),
  de: () => import('../locales/de').then((m) => m.de),
  it: () => import('../locales/it').then((m) => m.it),
  ru: () => import('../locales/ru').then((m) => m.ru),
}

// The messages of the current language. They are in place before anything is
// drawn and usually change only with a reload, so components read them like
// constants. At the top level of a module they are not in place yet.
export let t: Messages = en
export let language: Language = 'en'

// The owner's choice is kept on the instance, which marks the page with it.
const instance = known(document.documentElement.lang) ?? 'en'

// A visitor can choose another one for their own browser.
const storageKey = 'atoll.language'

function known(tag: string | null): Language | undefined {
  return tag && Object.hasOwn(languages, tag) ? (tag as Language) : undefined
}

function visitorChoice(): Language | undefined {
  try {
    return known(localStorage.getItem(storageKey))
  } catch {
    return undefined
  }
}

// Only for a page that draws itself again afterwards.
export async function switchLanguage(next: Language) {
  t = next === 'en' ? en : await load[next]()
  language = next
  document.documentElement.lang = next
}

export async function loadLanguage() {
  try {
    await switchLanguage(visitorChoice() ?? instance)
  } catch (err) {
    console.error(err)
  }
}

export function chooseAsVisitor(next: Language) {
  try {
    localStorage.setItem(storageKey, next)
  } catch {
    return
  }
  location.reload()
}

// Drops what the owner chose in this browser before signing in.
export function followInstance() {
  if (!visitorChoice()) return
  localStorage.removeItem(storageKey)
  if (language !== instance) location.reload()
}
