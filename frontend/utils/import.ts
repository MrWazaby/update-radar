import type { ImportMatch } from '~/types/radar'

export const MAX_IMPORT_BYTES = 2 * 1024 * 1024

export function inventoryFileError(file: File): string {
  if (file.size > MAX_IMPORT_BYTES) return `${file.name} exceeds the 2 MiB import limit. Choose a smaller JSON report.`
  if (file.size === 0) return `${file.name} is empty. Choose an Update Radar inventory report.`
  return ''
}

export function selectedProductIDs(matches: ImportMatch[]): string[] {
  return [...new Set(matches.filter(match => match.selected && match.subscribable && match.confidence === 'high' && match.product_id).map(match => match.product_id))]
}
