import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import UpdateQueue from '~/components/UpdateQueue.vue'
import type { UpdateSummary } from '~/types/radar'

const mocks = vi.hoisted(() => ({ apiFetch: vi.fn() }))

vi.mock('~/composables/useApi', () => {
  class MockApiError extends Error {
    status: number
    data: unknown
    code: string

    constructor(status: number, message: string, data: unknown, code = '') {
      super(message)
      this.status = status
      this.data = data
      this.code = code
    }
  }
  return { apiFetch: mocks.apiFetch, ApiError: MockApiError }
})

vi.stubGlobal('useToast', () => ({ add: vi.fn() }))

const updates: UpdateSummary[] = [
  {
    id: 'update-1',
    product: { id: 'prod-1', name: 'OpenSSL', vendor: '', ecosystem: 'semver' },
    title: 'OpenSSL 3.1.0',
    previous_version: '3.0.0',
    target_version: '3.1.0',
    kind: 'release',
    severity: 'high',
    first_seen: '2026-01-01T00:00:00Z',
    last_seen: '2026-01-02T00:00:00Z',
    status: 'to_check',
    note: '',
    status_updated: '',
    evidence: [],
    inventory: []
  },
  {
    id: 'update-2',
    product: { id: 'prod-2', name: 'Caddy', vendor: '', ecosystem: 'semver' },
    title: 'CVE-2026-0001',
    previous_version: '',
    target_version: '2.8.4',
    kind: 'security',
    severity: 'critical',
    first_seen: '2026-01-01T00:00:00Z',
    last_seen: '2026-01-02T00:00:00Z',
    status: 'to_check',
    note: '',
    status_updated: '',
    evidence: [],
    inventory: []
  }
]

const stubs = {
  UButton: { props: ['disabled', 'loading'], template: '<button :disabled="disabled"><slot /></button>' },
  USelect: { template: '<div />' },
  UTable: { template: '<div />' },
  USlideover: { template: '<div />' },
  AppIcon: { template: '<svg aria-hidden="true" />' },
  StateBadge: { props: ['value'], template: '<span>{{ value }}</span>' },
  LoadingRows: { template: '<div>Loading</div>' },
  EmptyState: { template: '<div />' },
  NuxtLink: { template: '<a><slot /></a>' },
  UpdateDetailView: { template: '<div />' }
}

beforeEach(() => {
  mocks.apiFetch.mockReset()
  mocks.apiFetch.mockResolvedValue({ updated: 1, results: [{ status: 'ok' }] })
})

describe('UpdateQueue done & bump', () => {
  it('bumps a release update from its row and emits changed', async () => {
    const wrapper = mount(UpdateQueue, { props: { updates }, global: { stubs } })
    const buttons = wrapper.findAll('button')
    const bumpButton = buttons.find(button => button.text().includes('Done & bump to 3.1.0'))
    expect(bumpButton).toBeDefined()
    expect(buttons.some(button => button.text().includes('Done & bump to 2.8.4'))).toBe(false)

    await bumpButton!.trigger('click')
    await flushPromises()

    expect(mocks.apiFetch).toHaveBeenCalledWith('/api/v1/products/prod-1/bump', { method: 'POST', body: { version: '3.1.0' } })
    expect(wrapper.emitted('changed')).toHaveLength(1)
  })

  it('bumps every selected product in batch and emits changed', async () => {
    const wrapper = mount(UpdateQueue, { props: { updates }, global: { stubs } })
    const checkboxes = wrapper.findAll('.mobile-records input[type="checkbox"]')
    expect(checkboxes).toHaveLength(2)
    await checkboxes[0]!.setValue(true)
    await checkboxes[1]!.setValue(true)

    const bulkButton = wrapper.findAll('button').find(button => button.text().includes('Done & bump selected'))
    expect(bulkButton).toBeDefined()
    await bulkButton!.trigger('click')
    await flushPromises()

    expect(mocks.apiFetch).toHaveBeenCalledWith('/api/v1/updates/bulk-bump', { method: 'POST', body: { update_ids: ['update-1', 'update-2'] } })
    expect(wrapper.emitted('changed')).toHaveLength(1)
  })
})
