// Apart from the other messages, since the browser needs it too.
const forms: Record<string, Partial<Record<Intl.LDMLPluralRule, string>> & { other: string }> = {
  en: { one: '# follower', other: '# followers' },
  'zh-CN': { other: '# 位关注者' },
  'zh-TW': { other: '# 位追蹤者' },
  ja: { other: 'フォロワー#人' },
  ko: { other: '팔로워 #명' },
  es: { one: '# seguidor', other: '# seguidores' },
  'pt-BR': { one: '# seguidor', other: '# seguidores' },
  fr: { one: '# abonné', other: '# abonnés' },
  de: { other: '# Follower' },
  it: { other: '# follower' },
  ru: { one: '# подписчик', few: '# подписчика', other: '# подписчиков' },
  th: { other: 'ผู้ติดตาม # คน' },
}

export function followerText(followers: number | undefined, tag: string): string {
  if (followers === undefined) return ''
  const form = forms[tag][new Intl.PluralRules(tag).select(followers)] ?? forms[tag].other
  return form.replace('#', followers.toLocaleString(tag))
}
