// Numbers as a language writes them. plural takes the forms of a noun in the
// order one, other, or for Russian one, few, many.
export function numbers(tag: string) {
  const format = new Intl.NumberFormat(tag)
  const rules = new Intl.PluralRules(tag)
  const num = (n: number) => format.format(n)
  const form = (n: number, ...forms: [string, string, string?]) => {
    const category = rules.select(n)
    if (category === 'one') return forms[0]
    return (category === 'few' ? undefined : forms[2]) ?? forms[1]
  }
  return { num, form, plural: (n: number, ...forms: [string, string, string?]) => `${num(n)} ${form(n, ...forms)}` }
}

// joiner writes a list of names as "Hana, Mara and Eli".
export function joiner(comma: string, and: string) {
  return (items: string[]) => (items.length < 2 ? items.join('') : items.slice(0, -1).join(comma) + and + items[items.length - 1])
}
