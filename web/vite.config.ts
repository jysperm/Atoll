import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// During development the interface runs here and talks to an instance started
// with `atoll --debug-localhost --domain localhost:8081 --listen 127.0.0.1:8081`.
// For a release it is built into dist/, which the Go binary embeds.
const instance = process.env.ATOLL_INSTANCE ?? 'http://localhost:8081'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: Object.fromEntries(
      ['/api', '/feed.json', '/webmention', '^/(posts|groups)/[^/]+\\.json$', '/media', '/mcp', '/.well-known'].map((path) => [
        path,
        { target: instance, changeOrigin: false },
      ]),
    ),
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
