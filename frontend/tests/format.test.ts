import { describe, expect, it } from 'vitest'
import { formatDate, relativeTime, severityRank, shortHash, statusLabel } from '~/utils/format'

describe('operations formatting', () => {
  it('labels workflow states and orders deterministic severity', () => {
    expect(statusLabel('to_check')).toBe('To check')
    expect(statusLabel('wont_do')).toBe("Won't do")
    expect(severityRank('critical')).toBeGreaterThan(severityRank('high'))
    expect(severityRank('high')).toBeGreaterThan(severityRank('medium'))
    expect(severityRank('unknown')).toBe(0)
  })

  it('formats UTC timestamps for a locale and handles missing or invalid values', () => {
    const formatted = formatDate('2025-01-02T03:04:05Z', 'en-US')
    expect(formatted).toContain('Jan 2, 2025')
    expect(formatDate('')).toBe('Not recorded')
    expect(formatDate('not-a-date')).toBe('Invalid date')
  })

  it('uses relative time for source freshness and abbreviates hashes', () => {
    const now = new Date('2025-01-02T03:04:05Z')
    expect(relativeTime('2025-01-02T03:03:05Z', now, 'en')).toBe('1 minute ago')
    expect(relativeTime('', now)).toBe('Not checked')
    expect(shortHash('0123456789abcdef')).toBe('0123456789ab…')
  })
})
