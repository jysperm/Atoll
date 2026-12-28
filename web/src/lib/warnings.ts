// The warnings that the protocol defines, the one without a reason first. They
// are said in the language of the reader; any other is the author's own words.
export const warnings = ['sensitive', 'spoiler', 'nudity', 'violence'] as const

export type Warning = (typeof warnings)[number]

export function warningText(warning: string, defined: Record<Warning, string>): string {
  return (warnings as readonly string[]).includes(warning) ? defined[warning as Warning] : warning
}
