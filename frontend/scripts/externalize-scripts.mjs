import { createHash } from 'node:crypto'
import { readdir, readFile, mkdir, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const output = path.join(root, '.output', 'public')
const scriptOutput = path.join(output, '_nuxt', 'static-scripts')
const epoch = Number.parseInt(process.env.SOURCE_DATE_EPOCH || '0', 10)
const epochMilliseconds = Number.isFinite(epoch) && epoch >= 0 ? epoch * 1000 : 0
const executableTypes = new Set(['', 'module', 'text/javascript', 'application/javascript', 'text/ecmascript', 'application/ecmascript'])

async function filesWithExtension(directory, extension) {
  const entries = await readdir(directory, { withFileTypes: true })
  const files = []
  for (const entry of entries.sort((a, b) => a.name.localeCompare(b.name))) {
    const target = path.join(directory, entry.name)
    if (entry.isDirectory()) files.push(...await filesWithExtension(target, extension))
    else if (entry.isFile() && entry.name.endsWith(extension)) files.push(target)
  }
  return files
}

function attribute(attributes, name) {
  return attributes.match(new RegExp(`(?:^|\\s)${name}\\s*=\\s*["']([^"']*)["']`, 'i'))?.[1]
}

function dataBootstrap(attributes, content) {
  const values = {}
  for (const match of attributes.matchAll(/([:\w-]+)\s*=\s*["']([^"']*)["']/g)) values[match[1]] = match[2]
  return `(()=>{const current=document.currentScript;const script=document.createElement('script');const attributes=${JSON.stringify(values)};for(const [name,value] of Object.entries(attributes)){script.setAttribute(name,value)}script.textContent=${JSON.stringify(content)};current.replaceWith(script)})()`
}

await mkdir(scriptOutput, { recursive: true })
let externalized = 0
for (const file of await filesWithExtension(output, '.html')) {
  let html = await readFile(file, 'utf8')
  const pending = []
  html = html.replace(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi, (tag, attributes, content) => {
    if (/(?:^|\s)src\s*=/i.test(attributes)) return tag
    const type = attribute(attributes, 'type') || ''
    const id = attribute(attributes, 'id')
    let source = content
    if (id === '__NUXT_DATA__' && type === 'application/json') {
      const payload = JSON.parse(content)
      if (Array.isArray(payload) && typeof payload[1] === 'number') payload[1] = epochMilliseconds
      source = JSON.stringify(payload)
    }
    const executable = executableTypes.has(type.toLowerCase())
    const json = type.toLowerCase().endsWith('json')
    if (!executable && !json) return tag
    if (json) source = dataBootstrap(attributes, source)
    const hash = createHash('sha256').update(source).digest('hex').slice(0, 20)
    const filename = `inline-${hash}.js`
    pending.push({ filename, content: source })
    return executable ? `<script${attributes} src="/_nuxt/static-scripts/${filename}"></script>` : `<script src="/_nuxt/static-scripts/${filename}"></script>`
  })
  if (/<script\b(?![^>]*\ssrc\s*=)[^>]*>[\s\S]*?<\/script>/i.test(html)) {
    throw new Error(`Inline script remains in ${path.relative(output, file)}; all scripts must be external for the application CSP`)
  }
  await Promise.all(pending.map(item => writeFile(path.join(scriptOutput, item.filename), item.content)))
  externalized += pending.length
  await writeFile(file, html)
}

for (const file of await filesWithExtension(path.join(output, '_nuxt', 'builds'), '.json')) {
  const manifest = JSON.parse(await readFile(file, 'utf8'))
  if (typeof manifest.timestamp === 'number') manifest.timestamp = epochMilliseconds
  await writeFile(file, JSON.stringify(manifest))
}

console.log(`Externalized ${externalized} inline scripts and data blocks; timestamps set to ${epochMilliseconds}.`)
