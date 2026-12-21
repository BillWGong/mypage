import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  base: '/',
  define: { __VUE_OPTIONS_API__: false },
  build: {
    target: ['chrome70', 'es2019'],
    cssTarget: ['chrome70', 'edge111', 'firefox114', 'safari16.4', 'ios16.4'],
  },
  server: {
    port: 5174,
    proxy: { '/api': 'http://127.0.0.1:8790' },
  },
  plugins: [vue()],
})
