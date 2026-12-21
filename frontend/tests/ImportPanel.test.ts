import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref, shallowRef } from 'vue'
import ImportPanel from '~/components/ImportPanel.vue'
import type { ImportPreview } from '~/types/radar'
import { ApiError } from '~/composables/useApi'
import { MAX_IMPORT_BYTES } from '~/utils/import'

const mocks = vi.hoisted(() => ({ apiFetch: vi.fn() }))
const apiFetch = mocks.apiFetch
const toastAdd = vi.fn()
const draftFile = shallowRef<File | null>(null)
const preview = ref<ImportPreview | null>(null)
const refreshKey = ref(0)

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

vi.stubGlobal('useToast', () => ({ add: toastAdd }))
vi.stubGlobal('useImportDraft', () => ({
  file: draftFile,
  preview,
  refreshKey,
  setDraft: (file: File, value: ImportPreview) => { draftFile.value = file; preview.value = value },
  clearDraft: () => { draftFile.value = null; preview.value = null },
  markImported: () => { draftFile.value = null; preview.value = null; refreshKey.value++ }
}))

const stubs = {
  UButton: {
    props: ['disabled', 'loading'],
    emits: ['click'],
    template: '<button :disabled="disabled" @click="$emit(\'click\')"><slot /></button>'
  },
  NuxtLink: { template: '<a><slot /></a>' },
  AppIcon: { template: '<svg aria-hidden="true" />' },
  StateBadge: { props: ['value'], template: '<span>{{ value }}</span>' }
}

function mountPanel() {
  return mount(ImportPanel, { global: { stubs } })
}

async function chooseFile(wrapper: VueWrapper, file: File) {
  const input = wrapper.find('input[type="file"]')
  Object.defineProperty(input.element, 'files', { configurable: true, value: [file] })
  await input.trigger('change')
}

async function review(wrapper: VueWrapper) {
  const button = wrapper.findAll('button').find(item => item.text() === 'Review file')
  expect(button).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

function previewResult(overrides: Partial<ImportPreview> = {}): ImportPreview {
  return {
    filename: 'inventory.json',
    content_hash: 'abc123',
    preview_token: 'preview-token',
    schema_version: 'update-radar-inventory/v1',
    report_id: 'report-1',
    generated_at: '2025-01-02T03:04:05Z',
    hostname: 'host-a',
    os: 'debian',
    architecture: 'amd64',
    script_version: '1.0.0',
    package_count: 0,
    matches: [],
    match_summary: { high: 0, medium: 0, low: 0, unmatched: 0 },
    duplicate: false,
    existing_import_id: '',
    hosts: [],
    ...overrides
  }
}

beforeEach(() => {
  apiFetch.mockReset()
  toastAdd.mockReset()
  draftFile.value = null
  preview.value = null
})

describe('ImportPanel validation states', () => {
  it('does not upload an oversized file', async () => {
    const wrapper = mountPanel()
    await chooseFile(wrapper, new File([new Uint8Array(MAX_IMPORT_BYTES + 1)], 'large.json'))
    expect(wrapper.text()).toContain('2 MiB')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('shows a server schema error without offering confirmation', async () => {
    apiFetch.mockRejectedValue(new ApiError(400, 'Invalid inventory schema.', {}))
    const wrapper = mountPanel()
    await chooseFile(wrapper, new File(['{}'], 'invalid.json'))
    await review(wrapper)
    expect(wrapper.text()).toContain('Invalid inventory schema.')
    expect(wrapper.text()).not.toContain('Confirm manual import')
    expect(apiFetch).toHaveBeenCalledTimes(1)
  })

  it('blocks confirmation for an exact duplicate', async () => {
    apiFetch.mockResolvedValue(previewResult({ duplicate: true, existing_import_id: 'import-1' }))
    const wrapper = mountPanel()
    await chooseFile(wrapper, new File(['{}'], 'duplicate.json'))
    await review(wrapper)
    expect(wrapper.text()).toContain('Duplicate import')
    const confirm = wrapper.findAll('button').find(item => item.text() === 'Confirm manual import')
    expect(confirm?.attributes('disabled')).toBeDefined()
    expect(apiFetch).toHaveBeenCalledTimes(1)
  })

  it('keeps unmatched packages visible without a subscription choice', async () => {
    apiFetch.mockResolvedValue(previewResult({
      package_count: 1,
      matches: [{ package: { name: 'unknown-package', version: '1.0', manager: 'dpkg' }, product_id: '', product_name: '', confidence: 'unmatched', subscribable: false, selected: false }],
      match_summary: { high: 0, medium: 0, low: 0, unmatched: 1 }
    }))
    const wrapper = mountPanel()
    await chooseFile(wrapper, new File(['{}'], 'unmatched.json'))
    await review(wrapper)
    expect(wrapper.text()).toContain('Review 1 unmatched package')
    expect(wrapper.text()).toContain('unknown-package')
    expect(wrapper.text()).toContain('No high-confidence product matches')
  })
})
