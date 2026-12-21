import { computed } from 'vue'
import { get, parseConfigValue } from '#ui/utils'
import colors from '#tailwind-config/theme/colors'

export default defineNuxtPlugin(() => {
  const appConfig = useAppConfig()
  const root = computed(() => {
    const primary = get(colors, appConfig.ui.primary) as Record<string, string> | undefined
    const gray = get(colors, appConfig.ui.gray) as Record<string, string> | undefined
    if (!primary) console.warn(`[@nuxt/ui] Primary color '${appConfig.ui.primary}' not found in Tailwind config`)
    if (!gray) console.warn(`[@nuxt/ui] Gray color '${appConfig.ui.gray}' not found in Tailwind config`)
    return `:root {
${Object.entries(primary || colors.green).map(([key, value]) => `--color-primary-${key}: ${parseConfigValue(value)};`).join('\n')}
--color-primary-DEFAULT: var(--color-primary-500);

${Object.entries(gray || colors.cool).map(([key, value]) => `--color-gray-${key}: ${parseConfigValue(value)};`).join('\n')}
}

.dark {
  --color-primary-DEFAULT: var(--color-primary-400);
}
`
  })
  useHead({ style: [{ innerHTML: () => root.value, tagPriority: -2, id: 'nuxt-ui-colors' }] })
})
