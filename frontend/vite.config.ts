import { defineConfig } from 'vitest/config'
import { readFileSync } from 'node:fs'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [
    vue(),
    {
      name: 'bundle-quickjs-license',
      generateBundle() {
        this.emitFile({
          type: 'asset', fileName: 'assets/brython/QuickJS-LICENSE.txt',
          source: readFileSync(new URL('./node_modules/@jitl/quickjs-singlefile-browser-release-asyncify/LICENSE', import.meta.url), 'utf8'),
        })
      },
    },
  ],
  worker: { format: 'es' },
  build: {
    // WebView2 109 / Chrome 109 is the minimum browser.
    target: 'chrome109',
    license: { fileName: 'assets/Frontend-LICENSES.md' },
    outDir: '../backend/internal/webui/dist',
    emptyOutDir: true,
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.spec.ts'],
  },
})
