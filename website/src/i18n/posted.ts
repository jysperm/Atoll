// Apart from the other messages, since only the browser knows what day it is.
const forms: Record<string, string> = {
  en: 'Posted #',
  'zh-CN': '#发帖',
  'zh-TW': '#發文',
  ja: '最終投稿：#',
  ko: '# 게시',
  es: 'Publicó #',
  'pt-BR': 'Publicou #',
  fr: 'A publié #',
  de: 'Letzter Beitrag: #',
  it: 'Ultimo post: #',
  ru: 'Пост: #',
  th: 'โพสต์ล่าสุด #',
}

const midnight = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()

export function postedText(posted: string | undefined, tag: string): string {
  const date = new Date(posted ?? '')
  if (Number.isNaN(date.getTime())) return ''
  const days = Math.max(0, Math.round((midnight(new Date()) - midnight(date)) / 86_400_000))
  const format = new Intl.RelativeTimeFormat(tag, { numeric: 'auto' })
  const time =
    days < 14
      ? format.format(-days, 'day')
      : days < 60
        ? format.format(-Math.floor(days / 7), 'week')
        : days < 730
          ? format.format(-Math.floor(days / 30), 'month')
          : format.format(-Math.floor(days / 365), 'year')
  return forms[tag].replace('#', time)
}
