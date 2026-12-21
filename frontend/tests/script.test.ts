import { describe, expect, it } from 'vitest'
import { inventoryCurlCommand } from '~/utils/script'

describe('inventory script download command', () => {
  it('uses the configured origin and the authenticated same-origin script route', () => {
    const command = inventoryCurlCommand('https://radar.example.com/some/path')
    expect(command).toContain("export UPDATE_RADAR_URL='https://radar.example.com'")
    expect(command).toContain('"$UPDATE_RADAR_URL/api/v1/scripts/update-radar-inventory.sh"')
    expect(command).toContain('read -rsp "Update Radar token: " UPDATE_RADAR_TOKEN')
    expect(command).toContain('unset UPDATE_RADAR_TOKEN')
    expect(command).not.toContain('/some/path')
  })

  it('rejects non-HTTP origins and embedded credentials', () => {
    expect(() => inventoryCurlCommand('file:///tmp/radar')).toThrow('valid HTTP(S) origin')
    expect(() => inventoryCurlCommand('https://user:secret@radar.example.com')).toThrow('valid HTTP(S) origin')
    expect(() => inventoryCurlCommand('not a URL')).toThrow()
  })
})
