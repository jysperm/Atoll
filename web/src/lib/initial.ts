// What stands for a group without an icon. On its own because the service
// worker draws it too, and should not carry the texts that format.ts brings.

export function tint(seed: string): string {
  let hash = 0
  for (let i = 0; i < seed.length; i++) hash = (hash * 31 + seed.charCodeAt(i)) | 0
  return `hsl(${Math.abs(hash) % 360} 42% 46%)`
}

// The slug, the end of the address, stands in for a name that is not known.
export function initial(group: { url: string; name?: string }): string {
  return ((group.name || group.url.slice(group.url.lastIndexOf('/') + 1)).match(/\p{L}|\p{N}/u)?.[0] ?? '#').toUpperCase()
}
