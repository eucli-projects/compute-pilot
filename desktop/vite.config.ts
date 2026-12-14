import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { devServerPort } from './scripts/lib/launch-config.mjs'

// 开发期只读桥接：仅当侧车 URL 与令牌同时存在时注册，供浏览器开发模式读取连接信息。
function devBridgePlugin(): Plugin {
  return {
    name: 'compute-pilot-desktop-dev-bridge',
    apply: 'serve',
    configureServer(server) {
      const url = process.env.COMPUTE_PILOT_DESKTOP_DEV_BACKEND_URL
      const token = process.env.COMPUTE_PILOT_DESKTOP_DEV_BACKEND_TOKEN
      if (!url || !token) return
      const httpUrl =
        process.env.COMPUTE_PILOT_DESKTOP_DEV_BACKEND_HTTP_URL ||
        url.replace(/^ws:/, 'http:').replace(/\/ws$/, '')
      const serverVersion = process.env.COMPUTE_PILOT_DESKTOP_DEV_BACKEND_VERSION || '0.3.0'
      const dataDir = process.env.COMPUTE_PILOT_DESKTOP_DEV_DATA_DIR || ''
      const route = '/__compute_pilot_desktop_dev_endpoint'
      server.middlewares.use((request, response, next) => {
        if (request.method !== 'GET' || request.url?.split('?')[0] !== route) {
          next()
          return
        }
        response.statusCode = 200
        response.setHeader('Content-Type', 'application/json; charset=utf-8')
        response.setHeader('Cache-Control', 'no-store')
        response.end(JSON.stringify({ url, httpUrl, serverVersion, token, dataDir }))
      })
    },
  }
}

export default defineConfig({
  clearScreen: false,
  plugins: [react(), devBridgePlugin()],
  server: {
    host: '127.0.0.1',
    // 端口取自启动配置（launch/launch.local.json 的 devServerPort），缺省 1448。
    port: devServerPort(),
    strictPort: true,
    watch: {
      ignored: [
        '**/src-tauri/**',
        '**/dist/**',
        '**/dist-app/**',
        '**/.tmp/**',
      ],
    },
  },
  envPrefix: ['VITE_', 'TAURI_'],
  build: {
    target: process.env.TAURI_PLATFORM === 'windows' ? 'chrome105' : 'safari13',
    minify: !process.env.TAURI_DEBUG ? 'esbuild' : false,
    sourcemap: !!process.env.TAURI_DEBUG,
  },
})
