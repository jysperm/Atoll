import { defineConfig } from 'vite'

// The service worker is built on its own, after the interface: it has to be
// one file at a fixed address, without imports.
export default defineConfig({
  publicDir: false,
  build: {
    outDir: 'dist',
    emptyOutDir: false,
    rollupOptions: {
      input: 'src/worker.ts',
      output: { format: 'iife', entryFileNames: 'assets/sw.js' },
    },
  },
})
