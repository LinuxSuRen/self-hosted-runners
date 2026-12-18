import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

const frontendPort = Number(process.env.FRONTEND_PORT || 5190)
const backendUrl = process.env.BACKEND_URL || 'http://127.0.0.1:8090'

export default defineConfig({
  plugins: [vue()],
  build: {
    // Element Plus 全量引入，放宽单 chunk 体积告警阈值，避免每次构建出现误导性警告。
    chunkSizeWarningLimit: 1500,
  },
  server: {
    host: '127.0.0.1',
    port: frontendPort,
    strictPort: true,
    proxy: {
      // SSE 长连接：关闭代理超时，避免心跳间隔被代理掐断；普通 /api 请求保持默认。
      '/api/v1/events': { target: backendUrl, changeOrigin: true, timeout: 0, proxyTimeout: 0 },
      '/api': { target: backendUrl, changeOrigin: true },
      '/healthz': { target: backendUrl, changeOrigin: true },
    },
  },
  preview: {
    host: '127.0.0.1',
    port: frontendPort,
    strictPort: true,
  },
  test: {
    environment: 'node',
    include: ['src/**/*.test.js'],
  },
})
