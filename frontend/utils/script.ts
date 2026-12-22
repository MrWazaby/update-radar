function shellQuote(value: string): string {
  return `'${value.replaceAll("'", `'"'"'`)}'`
}

export function inventoryCurlCommand(origin: string): string {
  const parsed = new URL(origin)
  if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:' || parsed.username || parsed.password) {
    throw new Error('A valid HTTP(S) origin is required')
  }
  const base = parsed.origin
  return [
    `export UPDATE_RADAR_URL=${shellQuote(base)}`,
    'curl -fsSL "$UPDATE_RADAR_URL/api/v1/scripts/update-radar-inventory.sh" -o update-radar-inventory.sh',
    'chmod 700 update-radar-inventory.sh',
    './update-radar-inventory.sh --output update-radar-inventory.json'
  ].join('\n')
}
