import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import UpdateDetailView from '~/components/UpdateDetailView.vue'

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

const detail = {
  update: {
    id: 'update-1',
    product: { name: 'OpenSSL' },
    title: 'OpenSSL 3.1.0',
    previous_version: '3.0.0',
    target_version: '3.1.0',
    kind: 'security',
    severity: 'high',
    status: 'to_check',
    note: '',
    status_updated: '2026-01-02T00:00:00Z',
    inventory: []
  },
  release: null,
  vulnerabilities: [],
  debian: [],
  history: [],
  assessment: {
    urgency: 'medium',
    confidence: 'high',
    rationale: 'Review the evidence.',
    recommended_action: 'Review before maintenance.',
    evidence_refs: [],
    model: 'test-model',
    prompt_version: 'test-prompt',
    timestamp: '2026-01-02T00:00:00Z'
  }
}

const stubs = {
  UButton: { props: ['disabled', 'loading'], template: '<button :disabled="disabled"><slot /></button>' },
  AppIcon: { template: '<svg aria-hidden="true" />' },
  StateBadge: { props: ['value'], template: '<span>{{ value }}</span>' },
  LoadingRows: { template: '<div>Loading</div>' },
  ErrorAlert: { template: '<div />' },
  EmptyState: { template: '<div />' },
  NuxtLink: { template: '<a><slot /></a>' }
}

beforeEach(() => {
  mocks.apiFetch.mockReset()
  mocks.apiFetch.mockImplementation(async (path: string, options: { method?: string; body?: any } = {}) => {
    const method = (options.method || 'GET').toUpperCase()
    if (path === '/api/v1/updates/update-1' && method === 'GET') return detail
    if (path === '/api/v1/preferences' && method === 'GET') {
      return { ai_provider: 'mistral', server_provider_configured: true }
    }
    if (path === '/api/v1/updates/update-1/questions' && method === 'GET') return { questions: [] }
    if (path === '/api/v1/updates/update-1/questions' && method === 'POST') {
      return {
        id: 'question-1',
        question: options.body.question,
        answer: 'Current answer.',
        model: 'test-model',
        timestamp: '2026-01-02T00:00:00Z',
        internet_search: options.body.search_internet,
        references: [{ title: 'Vendor advisory', url: 'https://example.com/advisory', source: 'brave' }]
      }
    }
    throw new Error(`Unexpected request: ${method} ${path}`)
  })
})

describe('UpdateDetailView AI internet search', () => {
  it('opts in per question and renders returned citations', async () => {
    const wrapper = mount(UpdateDetailView, { props: { updateId: 'update-1' }, global: { stubs } })
    await flushPromises()
    await flushPromises()

    const checkbox = wrapper.find('#ai-search-internet')
    expect(checkbox.exists()).toBe(true)
    await checkbox.setValue(true)
    await wrapper.find('#ai-question').setValue('Current advice?')
    await wrapper.find('form.inline').trigger('submit')
    await flushPromises()

    const post = mocks.apiFetch.mock.calls.find(([path, options]) => path === '/api/v1/updates/update-1/questions' && options?.method === 'POST')
    expect(post).toBeDefined()
    expect(post![1].body).toEqual({ question: 'Current advice?', search_internet: true })
    expect(wrapper.text()).toContain('Vendor advisory')
    expect(wrapper.text()).toContain('Internet search enabled')
    expect((checkbox.element as HTMLInputElement).checked).toBe(false)
  })
})
