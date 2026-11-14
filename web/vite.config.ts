import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

// During development the Go backend (`make dev` starts it) owns /api; Vite only renders the UI. In production the
// built files in dist/ are embedded in the Go binary, which serves both.
const backend = process.env.PROXYGEN_API ?? 'http://127.0.0.1:8787';

export default defineConfig({
  plugins: [react(), tailwindcss()],
  base: './',
  // The build is embedded into the Go binary (internal/webui); Vite only empties a directory outside the project when told to.
  build: { outDir: fileURLToPath(new URL('../internal/webui/dist', import.meta.url)), emptyOutDir: true },
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    proxy: { '/api': { target: backend } },
  },
  test: {
    include: ['src/**/*.test.ts'],
  },
});
