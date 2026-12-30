<script setup lang="ts">
import type { Product, QueueResponse } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { statusOptions } from '~/utils/format'

useHead({ title: 'All updates · Update Radar' })
const route = useRoute()
const data = ref<QueueResponse>({ updates: [], total: 0, sources: [] })
const products = ref<Product[]>([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const status = ref('')
const severity = ref('')
const product = ref('')
const source = ref('')
const inventory = ref('')

function queryValue(key: string) {
  const value = route.query[key]
  return typeof value === 'string' ? value : ''
}

q.value = queryValue('q')
status.value = queryValue('status')
severity.value = queryValue('severity')
product.value = queryValue('product')
source.value = queryValue('source')
inventory.value = queryValue('inventory')

const activeFilters = computed(() => [q.value, status.value, severity.value, product.value, source.value, inventory.value].filter(Boolean).length)

async function load() {
  loading.value = true
  error.value = ''
  const params = new URLSearchParams()
  const filters: Record<string, string> = { q: q.value.trim(), status: status.value, severity: severity.value, product: product.value, source: source.value, inventory: inventory.value }
  for (const [key, value] of Object.entries(filters)) if (value) params.set(key, value)
  try {
    data.value = await apiFetch<QueueResponse>(`/api/v1/queue?${params.toString()}`)
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'Updates could not be loaded.'
  } finally {
    loading.value = false
  }
}

async function loadProducts() {
  try {
    const result = await apiFetch<{ products: Product[] }>('/api/v1/products')
    products.value = result.products
  } catch {
    products.value = []
  }
}

function reset() {
  q.value = ''
  status.value = ''
  severity.value = ''
  product.value = ''
  source.value = ''
  inventory.value = ''
  load()
}

onMounted(() => {
  load()
  loadProducts()
})
</script>

<template>
  <div class="page-stack">
    <PageHeader title="All updates" description="Search release and security evidence, then filter by decision, severity, product, source, or manual inventory impact.">
      <template #actions><UButton type="button" color="neutral" variant="soft" icon="i-heroicons-arrow-path" :loading="loading" @click="load">Refresh</UButton></template>
    </PageHeader>
    <form class="panel filter-panel" aria-label="Update filters" @submit.prevent="load">
      <div class="field filter-search">
        <label for="update-search">Search updates</label>
        <input id="update-search" v-model="q" type="search" placeholder="Product, version, CVE, release…">
      </div>
      <div class="field"><label for="filter-status">Status</label><select id="filter-status" v-model="status" class="input"><option value="">All statuses</option><option v-for="option in statusOptions" :key="option.value" :value="option.value">{{ option.label }}</option></select></div>
      <div class="field"><label for="filter-severity">Severity</label><select id="filter-severity" v-model="severity" class="input"><option value="">All severities</option><option v-for="value in ['critical', 'high', 'medium', 'low', 'unknown']" :key="value" :value="value">{{ value }}</option></select></div>
      <div class="field"><label for="filter-product">Product</label><select id="filter-product" v-model="product" class="input"><option value="">All products</option><option v-for="item in products" :key="item.id" :value="item.id">{{ item.name }}</option></select></div>
      <div class="field"><label for="filter-source">Source</label><select id="filter-source" v-model="source" class="input"><option value="">All sources</option><option value="github">GitHub releases</option><option value="nvd">NVD</option><option value="debian">Debian tracker</option></select></div>
      <div class="field"><label for="filter-inventory">Imported inventory</label><select id="filter-inventory" v-model="inventory" class="input"><option value="">Any inventory impact</option><option value="affected">Affected snapshot</option><option value="matched">Any matched snapshot</option><option value="none">No matched snapshot</option></select></div>
      <div class="filter-actions"><UButton type="submit" :loading="loading">Apply filters</UButton><UButton type="button" color="neutral" variant="ghost" :disabled="!activeFilters" @click="reset">Clear{{ activeFilters ? ` (${activeFilters})` : '' }}</UButton></div>
    </form>
    <ErrorAlert v-if="error" title="Updates unavailable" :message="error" retry-label="Try again" @retry="load" />
    <div class="spread queue-meta"><p><strong>{{ data.total }}</strong> update{{ data.total === 1 ? '' : 's' }} in this view</p><p class="field-hint">Select a row for complete evidence and reversible decisions.</p></div>
    <UpdateQueue :updates="data.updates" :loading="loading" empty-title="No updates match" empty-description="Clear one or more filters, or subscribe to another catalog product." @changed="load" />
    <details class="panel source-details"><summary>Source health for this workspace</summary><SourceHealth :sources="data.sources" :products="data.products" show-digest /></details>
  </div>
</template>
