import mdx from '@astrojs/mdx'
import { defineConfig } from 'astro/config'

export default defineConfig({
  // Used for absolute addresses, such as the one of the preview picture.
  site: 'https://atoll.land',
  integrations: [mdx()],
  build: { format: 'file' },
  markdown: { shikiConfig: { themes: { light: 'github-light', dark: 'github-dark' } } },
})
