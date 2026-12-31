<script setup lang="ts">
import type { ImportMatch, ImportPreview } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { formatDate } from '~/utils/format'
import { inventoryFileError } from '~/utils/import'

const props = withDefaults(defineProps<{ compact?: boolean }>(), { compact: false })
const emit = defineEmits<{ confirmed: [] }>()
const { file, preview, setDraft, clearDraft, markImported } = useImportDraft()
const toast = useToast()
const fileInput = ref<HTMLInputElement | null>(null)
const previewLoading = ref(false)
const importing = ref(false)
const error = ref('')
const resultMessage = ref('')
const target = ref<'new' | 'replace'>('new')
const selectedHostId = ref('')
const displayName = ref('')
const selectedProductIds = ref<string[]>([])
const confirmed = ref(false)

const selectableProducts = computed(() => {
  if (!preview.value) return []
  const products = new Map<string, string>()
  for (const match of preview.value.matches) {
    if (match.confidence === 'high' && match.product_id) products.set(match.product_id, match.product_name)
  }
  return Array.from(products, ([id, name]) => ({ id, name }))
})

const matchedGroups = computed(() => {
  if (!preview.value) return []
  const groups = new Map<string, { title: string; confidence: string; packages: ImportMatch[] }>()
  for (const match of preview.value.matches) {
    if (match.confidence === 'unmatched') continue
    const key = `${match.product_id}-${match.confidence}`
    const group = groups.get(key) || { title: match.product_name || 'Unknown product', confidence: match.confidence, packages: [] }
    group.packages.push(match)
    groups.set(key, group)
  }
  return Array.from(groups.values())
})

const unmatchedPackages = computed(() => preview.value?.matches.filter(match => match.confidence === 'unmatched') || [])
const visibleMatches = computed(() => props.compact ? preview.value?.matches.slice(0, 8) || [] : preview.value?.matches || [])

function formatBytes(bytes: number) {
  return bytes < 1024 ? `${bytes} B` : `${(bytes / 1024).toFixed(1)} KiB`
}

function chooseFile(event: Event) {
  error.value = ''
  resultMessage.value = ''
  clearDraft()
  const input = event.target as HTMLInputElement
  const selected = input.files?.[0]
  if (!selected) return
  const validationError = inventoryFileError(selected)
  if (validationError) {
    error.value = validationError
    input.value = ''
    return
  }
  file.value = selected
}

async function reviewFile() {
  if (previewLoading.value || importing.value) return
  error.value = ''
  resultMessage.value = ''
  if (!file.value) {
    error.value = 'Choose an inventory JSON file first.'
    return
  }
  const validationError = inventoryFileError(file.value)
  if (validationError) {
    error.value = validationError
    return
  }
  previewLoading.value = true
  const body = new FormData()
  body.append('file', file.value, file.value.name)
  try {
    const result = await apiFetch<ImportPreview>('/api/v1/imports/preview', { method: 'POST', body })
    setDraft(file.value, result)
    displayName.value = result.hostname
    target.value = 'new'
    selectedHostId.value = result.hosts[0]?.id || ''
    selectedProductIds.value = result.duplicate ? [] : selectableProducts.value.map(product => product.id)
    confirmed.value = false
  } catch (cause) {
    clearDraft()
    error.value = cause instanceof ApiError ? cause.message : 'Could not validate this file. No data was written.'
  } finally {
    previewLoading.value = false
  }
}

async function confirmImport() {
  if (importing.value || previewLoading.value) return
  error.value = ''
  if (!file.value || !preview.value || !confirmed.value || preview.value.duplicate) return
  if (target.value === 'replace' && !selectedHostId.value) {
    error.value = 'Choose one of your snapshots to replace.'
    return
  }
  importing.value = true
  const body = new FormData()
  body.append('file', file.value, file.value.name)
  body.append('confirmed', 'true')
  body.append('preview_hash', preview.value.content_hash)
  body.append('preview_token', preview.value.preview_token)
  body.append('target', target.value)
  body.append('host_id', selectedHostId.value)
  body.append('display_name', displayName.value.trim())
  body.append('product_ids', JSON.stringify(selectedProductIds.value))
  try {
    await apiFetch('/api/v1/imports/confirm', { method: 'POST', body })
    const count = selectedProductIds.value.length
    resultMessage.value = `Snapshot imported. ${count} product${count === 1 ? '' : 's'} subscribed; no connection to the host was made.`
    markImported()
    emit('confirmed')
    toast.add({ title: 'Inventory imported', description: 'Snapshot and selected subscriptions saved.', color: 'success' })
    if (fileInput.value) fileInput.value.value = ''
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'Import failed. No partial changes were kept.'
  } finally {
    importing.value = false
  }
}

function reset() {
  if (previewLoading.value || importing.value) return
  clearDraft()
  error.value = ''
  resultMessage.value = ''
  confirmed.value = false
  selectedProductIds.value = []
  if (fileInput.value) fileInput.value.value = ''
}
</script>

<template>
  <section id="import-inventory" class="panel import-panel" aria-labelledby="import-title">
    <div class="section-heading">
      <span class="section-icon"><AppIcon name="upload" :size="20" /></span>
      <div>
        <h2 id="import-title">Import host inventory</h2>
        <p>Upload a JSON report generated by the offline script. No agent or live connection involved.</p>
      </div>
      <NuxtLink v-if="compact" to="/hosts#import-inventory" class="text-link desktop-only">Full review</NuxtLink>
    </div>
    <div v-if="resultMessage" class="notice notice-success" role="status"><AppIcon name="check" :size="18" /><div><strong>Import complete</strong><p>{{ resultMessage }}</p></div></div>
    <div v-if="error" class="notice notice-error" role="alert"><AppIcon name="alert" :size="18" /><div><strong>Import not completed</strong><p>{{ error }}</p></div></div>
    <template v-if="!preview">
      <div class="field">
        <label :for="compact ? 'dashboard-inventory-file' : 'hosts-inventory-file'">Inventory JSON report</label>
        <input :id="compact ? 'dashboard-inventory-file' : 'hosts-inventory-file'" ref="fileInput" class="file-input" type="file" accept=".json,application/json" @change="chooseFile">
        <p class="field-hint">Maximum 2 MiB and 5,000 packages. The server validates schema and content; the extension is not trusted.</p>
      </div>
      <div v-if="file" class="selected-file"><AppIcon name="file" :size="18" /><span class="mono">{{ file.name }}</span><span>{{ formatBytes(file.size) }}</span></div>
      <div class="inline">
        <UButton type="button" :loading="previewLoading" :disabled="previewLoading || !file" @click="reviewFile">{{ previewLoading ? 'Reviewing…' : 'Review file' }}</UButton>
        <UButton v-if="file" type="button" color="neutral" variant="ghost" :disabled="previewLoading || importing" @click="reset">Clear</UButton>
      </div>
      <p class="privacy-note"><AppIcon name="shield" :size="15" /> Preview performs validation and matching without writing a host, import, or subscription.</p>
    </template>
    <div v-else class="import-review view-enter">
      <div v-if="preview.duplicate" class="notice notice-warning" role="alert"><AppIcon name="alert" :size="18" /><div><strong>Duplicate import</strong><p>This exact SHA-256 content was already imported. No changes can be made from this file.</p></div></div>
      <dl class="import-facts">
        <div><dt>Hostname</dt><dd class="mono">{{ preview.hostname }}</dd></div>
        <div><dt>Operating system</dt><dd>{{ preview.os }} / {{ preview.architecture }}</dd></div>
        <div><dt>Report generated</dt><dd>{{ formatDate(preview.generated_at) }}</dd></div>
        <div><dt>Packages</dt><dd class="mono">{{ preview.package_count }}</dd></div>
        <div><dt>Schema / script</dt><dd class="mono">{{ preview.schema_version }} / {{ preview.script_version }}</dd></div>
        <div><dt>Content SHA-256</dt><dd class="mono break-anywhere">{{ preview.content_hash }}</dd></div>
      </dl>
      <div class="inline" aria-label="Match summary">
        <StateBadge kind="confidence" value="high" /><span class="mono">{{ preview.match_summary.high || 0 }}</span>
        <StateBadge kind="confidence" value="medium" /><span class="mono">{{ preview.match_summary.medium || 0 }}</span>
        <StateBadge kind="confidence" value="low" /><span class="mono">{{ preview.match_summary.low || 0 }}</span>
        <StateBadge kind="confidence" value="unmatched" /><span class="mono">{{ preview.match_summary.unmatched || 0 }}</span>
      </div>
      <div v-if="!compact || matchedGroups.length" class="match-review">
        <h3>Product matches</h3>
        <p>Only exact package-name matches are high confidence. Source-package and unknown matches remain visible for review.</p>
        <div v-for="group in matchedGroups" :key="`${group.title}-${group.confidence}`" class="match-group">
          <div class="spread"><strong>{{ group.title }}</strong><StateBadge kind="confidence" :value="group.confidence" /></div>
          <p class="mono">{{ group.packages.map(match => `${match.package.name} ${match.package.version}`).join(', ') }}</p>
        </div>
        <details v-if="unmatchedPackages.length" class="unmatched-list">
          <summary>Review {{ unmatchedPackages.length }} unmatched package{{ unmatchedPackages.length === 1 ? '' : 's' }}</summary>
          <div class="scroll-records">
            <p v-for="match in unmatchedPackages" :key="`${match.package.manager}-${match.package.name}-${match.package.version}`" class="mono">{{ match.package.name }} {{ match.package.version }} ({{ match.package.manager }})</p>
          </div>
        </details>
        <details v-if="compact && preview.matches.length > 8" class="unmatched-list"><summary>All {{ preview.matches.length }} package matches are available in the full review</summary><NuxtLink to="/hosts#import-inventory" class="text-link">Open full review at /hosts</NuxtLink></details>
      </div>
      <fieldset class="subscription-choices" :disabled="preview.duplicate || importing">
        <legend>Subscriptions to create</legend>
        <p>Only selected high-confidence matches can be subscribed. Existing subscription policies are not overwritten.</p>
        <label v-for="product in selectableProducts" :key="product.id" class="check-row"><input v-model="selectedProductIds" type="checkbox" :value="product.id"><span>{{ product.name }}</span></label>
        <p v-if="!selectableProducts.length" class="field-hint">No high-confidence product matches. The snapshot can still be imported with every package unmatched or held for review.</p>
      </fieldset>
      <fieldset class="snapshot-choices" :disabled="preview.duplicate || importing">
        <legend>Snapshot destination</legend>
        <label class="radio-row" :class="{ selected: target === 'new' }"><input v-model="target" type="radio" value="new"><span>Create a new manual server snapshot<small>Keep all existing snapshots unchanged</small></span></label>
        <label class="radio-row" :class="{ selected: target === 'replace' }"><input v-model="target" type="radio" value="replace" :disabled="!preview.hosts.length"><span>Replace an existing snapshot<small>Only snapshots owned by your account are listed</small></span></label>
        <div v-if="target === 'replace'" class="field nested-field">
          <label for="replace-host">Owned snapshot</label>
          <select id="replace-host" v-model="selectedHostId" class="input" required><option v-for="host in preview.hosts" :key="host.id" :value="host.id">{{ host.display_name }} ({{ host.hostname }})</option></select>
        </div>
        <div class="field nested-field">
          <label for="snapshot-display-name">Display name</label>
          <input id="snapshot-display-name" v-model="displayName" class="input" maxlength="255" required>
        </div>
      </fieldset>
      <label class="check-row confirmation-check"><input v-model="confirmed" type="checkbox" :disabled="preview.duplicate || importing"><span>I reviewed this user-provided snapshot and confirm the selected destination and subscriptions.</span></label>
      <p v-if="visibleMatches.length === 0" class="field-hint">No package entries were present in this report.</p>
      <div class="inline">
        <UButton type="button" :loading="importing" :disabled="importing || !confirmed || preview.duplicate || !displayName.trim()" @click="confirmImport">{{ importing ? 'Importing…' : 'Confirm manual import' }}</UButton>
        <UButton type="button" color="neutral" variant="ghost" :disabled="importing" @click="reset">Cancel</UButton>
      </div>
      <p class="privacy-note"><AppIcon name="shield" :size="15" /> Confirmation writes one transaction. Invalid, oversized, and duplicate files cause no writes.</p>
    </div>
  </section>
</template>
