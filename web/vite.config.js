import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  build: {
    outDir: process.env.TOOLS_BUILD_DIR || '../backend/dist',
    emptyOutDir: !process.env.TOOLS_BUILD_DIR,
    rollupOptions: {
      output: {
        assetFileNames: asset => asset.names.includes('eng.traineddata.gz')
          ? 'assets/ocr-[hash]/[name][extname]'
          : 'assets/[name]-[hash][extname]',
      },
    },
    license: { fileName: 'third-party-licenses.md' },
  },
})
