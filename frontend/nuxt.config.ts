import { fileURLToPath } from 'node:url'
import type { NuxtModule } from '@nuxt/schema'

const replaceNuxtUIColorPlugin: NuxtModule = (_, nuxt) => {
  for (const plugin of nuxt.options.plugins) {
    if (typeof plugin !== 'string' && plugin.src.includes('/@nuxt/ui/dist/runtime/plugins/colors')) {
      plugin.src = fileURLToPath(new URL('./plugins/nuxt-ui-colors.ts', import.meta.url))
    }
  }
}

export default defineNuxtConfig({
  ssr: false,
  buildId: process.env.NUXT_BUILD_ID || 'update-radar-0.1.0',
  devtools: { enabled: false },
  telemetry: false,
  modules: ['@nuxt/ui', replaceNuxtUIColorPlugin],
  css: ['~/assets/css/main.css'],
  compatibilityDate: '2025-01-01',
  typescript: { typeCheck: true },
  features: { inlineStyles: false },
  experimental: { payloadExtraction: false },
  app: {
    head: {
      htmlAttrs: { lang: 'en', 'data-type': 'software', 'data-radius': 'soft', 'data-buttons': 'solid' },
      title: 'Update Radar: software update triage',
      meta: [
        { name: 'description', content: 'Track releases, security evidence, and manual Linux inventory snapshots with human-controlled update decisions.' },
        { name: 'page-type', content: 'software' },
        { name: 'site-kind', content: 'software' },
        { name: 'theme-color', content: '#F4F6F5' },
        { name: 'color-scheme', content: 'light dark' }
      ],
      link: [{ rel: 'icon', type: 'image/svg+xml', href: '/favicon.svg' }]
    }
  },
  colorMode: {
    preference: 'system',
    fallback: 'light',
    classSuffix: '',
    storageKey: 'update-radar-theme'
  },
  icon: {
    provider: 'none',
    fallbackToApi: false,
    serverBundle: false,
    clientBundle: {
      scan: true,
      icons: [
        'heroicons:arrow-path',
        'heroicons:arrow-path-rounded-square',
        'heroicons:arrow-path-20-solid',
        'heroicons:chevron-right',
        'heroicons:chevron-down-20-solid',
        'heroicons:x-mark-20-solid',
        'heroicons:plus',
        'heroicons:arrows-up-down-20-solid',
        'heroicons:check-20-solid'
      ]
    }
  },
  routeRules: {
    '/': { prerender: true },
    '/login': { prerender: true },
    '/updates': { prerender: true },
    '/updates/**': { ssr: false },
    '/products': { prerender: true },
    '/hosts': { prerender: true },
    '/settings/notifications': { prerender: true },
    '/settings/integrations': { prerender: true }
  },
  vite: {
    build: { cssCodeSplit: true }
  }
})
