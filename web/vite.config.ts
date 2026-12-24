import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:18322', changeOrigin: true },
      '/dav': { target: 'http://localhost:18322', changeOrigin: true }
    }
  },
  build: {
    chunkSizeWarningLimit: 1500,
    rollupOptions: {
      output: {
        // 核心仅保留共享 preload/commonjs helper 独立小 chunk，避免入口被重依赖拖慢。
        manualChunks(id) {
          if (id.startsWith('\0') && /preload-helper|commonjsHelpers/.test(id)) return 'cp-helpers'
        }
      }
    }
  }
})
