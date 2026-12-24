import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

// 独立于 vite.config.ts：测试配置不污染生产构建（build.sh 只走 vite build）
export default defineConfig({
  plugins: [vue()],
  test: {
    environment: 'node',
    setupFiles: ['src/test/setup.ts'],
    include: ['src/**/*.spec.ts'],
    // crypto-js 是纯 JS 实现：PBKDF2 10 万轮 ×2（派生+验证）在慢机器上单测可超默认 5s，
    // E2E 加密相关用例显式放宽（2026-12-14 生产服务器实测超时）
    testTimeout: 60000
  }
})