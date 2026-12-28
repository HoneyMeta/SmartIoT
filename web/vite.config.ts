import { fileURLToPath } from 'node:url'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

const api = process.env.SMARTIOT_API || 'http://127.0.0.1:12080'

export default defineConfig({
  plugins: [vue()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  build: { outDir: 'dist', target: 'es2022', chunkSizeWarningLimit: 1600, reportCompressedSize: false },
  server: { proxy: { '/api': api, '/ws': { target: api, ws: true } } },
})
