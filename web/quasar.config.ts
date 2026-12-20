import { defineConfig } from '#q-app'

export default defineConfig(() => ({
  css: [
    '~@fontsource-variable/inter/index.css',
    '~@fontsource-variable/jetbrains-mono/index.css',
    'app.sass',
  ],

  build: {
    // Quasar empties the directory it builds into; dist.ts moves the build into dist/.
    distDir: '.quasar/dist',
    target: { browser: ['es2022', 'firefox129', 'chrome137', 'safari17'] },
    typescript: { strict: true, vueShim: true },
    vueRouterMode: 'history',
    vitePlugins: [['vite-plugin-checker', { vueTsc: true }, { server: false }]],
  },

  devServer: {
    proxy: {
      '^/(api|v1)/': { target: process.env.GYROUTER_URL ?? 'http://127.0.0.1:8080', ws: true },
    },
  },

  framework: {
    config: { dark: false, ripple: false, notify: { position: 'bottom-right', timeout: 3000 } },
    iconSet: 'svg-material-symbols-outlined',
    plugins: ['Notify', 'Dialog'],
  },
}))
