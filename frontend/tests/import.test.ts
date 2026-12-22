import { describe, expect, it } from 'vitest'
import type { ImportMatch } from '~/types/radar'
import { inventoryFileError, MAX_IMPORT_BYTES, selectedProductIDs } from '~/utils/import'

function match(productID: string, confidence: ImportMatch['confidence'], selected = true, subscribable = true): ImportMatch {
  return {
    package: { name: 'openssl', version: '3.0.0', manager: 'dpkg' },
    product_id: productID,
    product_name: productID,
    confidence,
    selected,
    subscribable
  }
}

describe('manual inventory rules', () => {
  it('rejects empty and oversized files before upload', () => {
    expect(inventoryFileError(new File([], 'empty.json'))).toContain('empty')
    const oversized = new File([new Uint8Array(MAX_IMPORT_BYTES + 1)], 'large.json')
    expect(inventoryFileError(oversized)).toContain('2 MiB')
    expect(inventoryFileError(new File(['{}'], 'valid.json'))).toBe('')
  })

  it('selects only unique, selected, high-confidence subscribable products', () => {
    const selected = selectedProductIDs([
      match('product-a', 'high'),
      match('product-a', 'high'),
      match('product-b', 'medium'),
      match('product-c', 'high', false),
      match('product-d', 'high', true, false),
      match('', 'high')
    ])
    expect(selected).toEqual(['product-a'])
  })
})
