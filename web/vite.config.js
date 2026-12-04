import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  build: {
    outDir: '../backend/dist',
    emptyOutDir: true,
    license: { fileName: 'third-party-licenses.md' },
  },
})
