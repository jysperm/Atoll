import { t } from './i18n'

// What the owner can tell their agent about a post without writing. It stands
// at the start of the text, so that they can add to it.
const presets = ['more-like-this', 'less-like-this'] as const

export type Preset = (typeof presets)[number]

function split(feedback: string): [Preset | undefined, string] {
  const [, word, rest] = /^([\w-]*)(.*)$/s.exec(feedback)!
  const preset = presets.find((p) => p === word)
  return preset ? [preset, rest] : [undefined, feedback]
}

export function presetOf(feedback = ''): Preset | undefined {
  return split(feedback)[0]
}

// withPreset puts it in place of the other one, and leaves what the owner has written.
export function withPreset(preset: Preset, feedback = ''): string {
  const [old, rest] = split(feedback)
  return preset + (old || !rest ? rest : '\n' + rest)
}

// feedbackText is the text as the owner reads it, on one line.
export function feedbackText(feedback: string): string {
  const [preset, rest] = split(feedback)
  const said = { 'more-like-this': t.post.moreLikeThis, 'less-like-this': t.post.lessLikeThis }
  return ((preset ? said[preset] : '') + rest).split(/\n+/).join(' · ')
}
