import { describe, expect, it, vi } from 'vitest'

vi.stubGlobal('defineAppConfig', (config: unknown) => config)

describe('toast theme', () => {
  it('uses the shared surface and line tokens for toast cards', async () => {
    const { default: appConfig } = await import('~/app.config')
    const slots = appConfig.ui?.toast?.slots as Record<string, string> | undefined

    expect(slots?.root).toContain('bg-[var(--surface)]')
    expect(slots?.root).toContain('text-[var(--ink)]')
    expect(slots?.root).not.toContain('dark:bg-gray-900')
    expect(slots?.root).toContain('ring-[var(--line)]')
  })
})

describe('loading icon', () => {
  it('uses a bundled heroicons icon instead of the default lucide icon', async () => {
    const { default: appConfig } = await import('~/app.config')
    const loading = (appConfig.ui as Record<string, unknown>)?.icons as Record<string, string> | undefined

    expect(loading?.loading).toBe('i-heroicons-arrow-path-20-solid')
    expect(loading?.loading).not.toContain('lucide')
  })
})
