import { VitePWA } from 'vite-plugin-pwa'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [
    VitePWA({
      registerType: 'prompt',
      includeManifestIcons: false, // already matched by globPatterns
      manifest: {
        name: 'Talent',
        short_name: 'Talent',
        lang: 'fr',
        display: 'standalone',
        theme_color: '#0f5c4d',
        background_color: '#0f5c4d',
        icons: [
          { src: 'icon.svg', sizes: 'any', type: 'image/svg+xml' },
          { src: 'icon-192.png', sizes: '192x192', type: 'image/png' },
          { src: 'icon-512.png', sizes: '512x512', type: 'image/png' },
          { src: 'icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
      },
      workbox: {
        globPatterns: ['**/*.{js,css,html,svg,png}', 'banks.csv'],
        // Not precached: only a font that somebody chose, or the reader of bills once used, is downloaded, then
        // kept for the times without network.
        globIgnores: ['assets/readFile-*.js'],
        runtimeCaching: [
          { urlPattern: /\/assets\/.*\.woff2$/, handler: 'CacheFirst', options: { cacheName: 'fonts' } },
          {
            urlPattern: /\/assets\/(readFile-.*\.js|.*\.(mjs|wasm))$/,
            handler: 'CacheFirst',
            // Its three files, and those of the version before.
            options: { cacheName: 'bills', expiration: { maxEntries: 6 } },
          },
        ],
        navigateFallbackDenylist: [/^\/api\//, /^\/mcp$/, /^\/healthz/, /^\/third-party-licences\.txt$/],
      },
    }),
  ],
  test: { include: ['src/**/*.test.ts'] },
})
