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
        // Not precached: only a font that somebody chose is downloaded, then kept for the times without network.
        runtimeCaching: [{ urlPattern: /\/assets\/.*\.woff2$/, handler: 'CacheFirst', options: { cacheName: 'fonts' } }],
        navigateFallbackDenylist: [/^\/api\//, /^\/mcp$/, /^\/healthz/, /^\/third-party-licences\.txt$/],
      },
    }),
  ],
  test: { include: ['src/**/*.test.ts'] },
})
