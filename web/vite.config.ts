import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  // In development, Vite serves the page and the Go server answers /api.
  server: { proxy: { '/api': 'http://localhost:8080' } },
})
