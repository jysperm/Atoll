import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// During development the interface runs here and talks to an instance started
// with `atoll --debug-localhost --domain localhost:8081 --listen 127.0.0.1:8081`.
// For a release it is built into dist/, which the Go binary embeds.
const instance = process.env.ATOLL_INSTANCE ?? 'http://localhost:8081'
const require = createRequire(import.meta.url)

function licenseText(name: string, filename: string) {
  const directory = dirname(require.resolve(`${name}/package.json`))
  return readFileSync(join(directory, filename), 'utf8').trim()
}

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'atoll:frontend-licenses',
      enforce: 'post',
      generateBundle: {
        order: 'post',
        handler(_options, bundle) {
          const report = bundle['licenses.txt']
          if (report?.type !== 'asset' || typeof report.source !== 'string') {
            this.error('Vite did not produce the frontend license report')
          }
          const { version } = require('tailwindcss/package.json')
          const tailwind = licenseText('tailwindcss', 'LICENSE')
          const vite = licenseText('vite', 'LICENSE.md').split('\n# Licenses of bundled dependencies', 1)[0].trim()
          report.source += `\n## Tailwind CSS - ${version}\n\n${tailwind}\n\n## Vite browser runtime\n\n${vite}\n`
        },
      },
    },
  ],
  server: {
    proxy: Object.fromEntries(
      ['/api', '/assets/sw.js', '/assets/manifest.webmanifest', '/feed.json', '/webmention', '/collections.json', '^/(posts|groups|collections)/[^/]+\\.json$', '/media', '/mcp', '/.well-known'].map((path) => [
        path,
        { target: instance, changeOrigin: false },
      ]),
    ),
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    license: { fileName: 'licenses.txt' },
  },
})
