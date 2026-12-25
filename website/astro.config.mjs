import { satteri } from '@astrojs/markdown-satteri'
import mdx from '@astrojs/mdx'
import { defineConfig } from 'astro/config'

// Sets part of a code block in bold: ```ini strong="alice.example"
const strong = {
  preprocess(code, options) {
    const text = options.meta?.__raw?.match(/strong="([^"]+)"/)?.[1]
    if (!text) return
    options.decorations ??= []
    for (let i = code.indexOf(text); i >= 0; i = code.indexOf(text, i + text.length)) {
      options.decorations.push({ start: i, end: i + text.length, tagName: 'strong', alwaysWrap: true })
    }
  },
}

export default defineConfig({
  // Used for absolute addresses, such as the one of the preview picture.
  site: 'https://atoll.land',
  integrations: [mdx()],
  // Everything the pages load is under /site, so that atoll.land, which is an
  // instance as well, needs only one route for it.
  build: { format: 'file', assets: 'site' },
  // headingAttributes lets translated headings keep the English anchors.
  markdown: { processor: satteri({ features: { headingAttributes: true } }), shikiConfig: { themes: { light: 'github-light', dark: 'github-dark' }, transformers: [strong] } },
})
