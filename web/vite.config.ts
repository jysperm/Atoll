import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// During development the interface runs here and talks to an instance started
// with `atoll --dev --listen :8081`. For a release it is built into dist/,
// which the Go binary embeds.
const instance = process.env.ATOLL_INSTANCE ?? 'http://localhost:8081'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: Object.fromEntries(
      ['/api', '/atoll', '/media', '/mcp', '/oauth/token', '/oauth/register', '/.well-known'].map((path) => [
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
