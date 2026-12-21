import type { Severity, UpdateStatus } from '~/types/radar'

export const statusOptions: Array<{ label: string; value: UpdateStatus }> = [
  { label: 'To check', value: 'to_check' },
  { label: 'In progress', value: 'in_progress' },
  { label: 'Done', value: 'done' },
  { label: "Won't do", value: 'wont_do' }
]

export function statusLabel(value: string): string {
  return statusOptions.find(option => option.value === value)?.label ?? value.replaceAll('_', ' ')
}

export function severityLabel(value: Severity | string): string {
  if (value === 'unknown') return 'Unknown'
  return value.charAt(0).toUpperCase() + value.slice(1)
}

export function confidenceLabel(value: string): string {
  const labels: Record<string, string> = {
    high: 'High confidence',
    medium: 'Review mapping',
    low: 'Keyword only',
    unmatched: 'Unmatched',
    unknown: 'Unknown'
  }
  return labels[value] ?? value
}

export function sourceLabel(value: string): string {
  const labels: Record<string, string> = {
    github: 'GitHub releases',
    nvd: 'NVD',
    debian: 'Debian tracker',
    digest: 'Notification digest',
    manual: 'Manual check'
  }
  return labels[value] ?? value
}

export function formatDate(value: string | undefined, locale?: string): string {
  if (!value) return 'Not recorded'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return 'Invalid date'
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date)
}

export function relativeTime(value: string | undefined, now = new Date(), locale?: string): string {
  if (!value) return 'Not checked'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return 'Unknown time'
  const seconds = Math.round((date.getTime() - now.getTime()) / 1000)
  const divisions: Array<{ amount: number; unit: Intl.RelativeTimeFormatUnit }> = [
    { amount: 60, unit: 'second' },
    { amount: 60, unit: 'minute' },
    { amount: 24, unit: 'hour' },
    { amount: 7, unit: 'day' },
    { amount: 4.348, unit: 'week' },
    { amount: 12, unit: 'month' },
    { amount: Number.POSITIVE_INFINITY, unit: 'year' }
  ]
  let duration = seconds
  for (const division of divisions) {
    if (Math.abs(duration) < division.amount) {
      return new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(Math.round(duration), division.unit)
    }
    duration /= division.amount
  }
  return formatDate(value, locale)
}

export function shortHash(value: string): string {
  return value ? `${value.slice(0, 12)}…` : 'Not recorded'
}

export function severityRank(value: Severity): number {
  return { unknown: 0, low: 1, medium: 2, high: 3, critical: 4 }[value] ?? 0
}
