import { describe, expect, it, vi } from 'vitest'

vi.stubGlobal('defineAppConfig', (config: unknown) => config)

describe('notification theme', () => {
  it('uses the shared surface and line tokens for toast cards', async () => {
    const { default: appConfig } = await import('~/app.config')
    const notification = appConfig.ui.notification as unknown as Record<string, string>

    expect(notification.background).toContain('bg-[var(--surface)]')
    expect(notification.background).toContain('text-[var(--ink)]')
    expect(notification.background).not.toContain('dark:bg-gray-900')
    expect(notification.ring).toContain('ring-[var(--line)]')
  })
})
