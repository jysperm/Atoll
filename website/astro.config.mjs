import mdx from '@astrojs/mdx'
import { defineConfig } from 'astro/config'

export default defineConfig({
  // Used for absolute addresses, such as the one of the preview picture.
  site: 'https://atoll.land',
  integrations: [mdx()],
  // Everything the pages load is under /site, so that atoll.land, which is an
  // instance as well, needs only one route for it.
  build: { format: 'file', assets: 'site' },
  markdown: { shikiConfig: { themes: { light: 'github-light', dark: 'github-dark' } } },
})
