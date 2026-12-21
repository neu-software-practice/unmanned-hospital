import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { middleware } from './mock/server.js'
export default defineConfig(({ mode }) => ({
  plugins: [
    vue(),
    mode === 'demo' && {
      name: 'offline-hospital',
      configureServer(server) {
        server.middlewares.use(middleware())
      },
    },
  ],
  server: {
    host: '127.0.0.1',
    proxy: mode === 'demo' ? {} : { '/v1': process.env.GATEWAY || 'http://127.0.0.1:8080' },
  },
}))
