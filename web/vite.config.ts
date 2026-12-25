import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { readFileSync, writeFileSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

/** 构建时给 public/sw.js 注入唯一版本号：新构建部署后 SW 能识别更新并清理旧静态缓存 */
function stampServiceWorker() {
  return {
    name: 'cp-stamp-sw',
    apply: 'build' as const,
    closeBundle() {
      const file = fileURLToPath(new URL('./dist/sw.js', import.meta.url))
      if (!existsSync(file)) return
      const stamp = Date.now().toString(36)
      writeFileSync(file, readFileSync(file, 'utf8').replaceAll('__CP_SW_VERSION__', stamp))
    }
  }
}

export default defineConfig({
  plugins: [vue(), stampServiceWorker()],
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
