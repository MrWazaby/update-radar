<script setup lang="ts">
import type { Product, Subscription, Vulnerability } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { formatDate } from '~/utils/format'

useHead({ title: 'Products · Update Radar' })
const toast = useToast()
const products = ref<Product[]>([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const filter = ref<'all' | 'subscribed' | 'custom' | 'review'>('all')
const updatingId = ref('')
const checkingId = ref('')
const customOpen = ref(false)
const editingId = ref('')
const formError = ref('')
const savingProduct = ref(false)
const reviewOpen = ref(false)
const reviewProduct = ref<Product | null>(null)
const reviews = ref<Vulnerability[]>([])
const reviewLoading = ref(false)
const reviewError = ref('')
const confirmAction = ref<{ type: 'unsubscribe' | 'delete'; product: Product } | null>(null)
const confirmLoading = ref(false)

interface GitHubCandidate {
  owner: string
  name: string
  full_name: string
  description: string
  homepage: string
  url: string
  latest_version?: string
  release_date?: string
}
interface DebianVersion {
  version: string
  suites: string[]
}
interface DebianCandidate {
  name: string
  url: string
  versions: DebianVersion[]
}
interface DiscoverSource<T> {
  results: T[]
  error?: string
}
interface DiscoverResponse {
  github: DiscoverSource<GitHubCandidate>
  debian: DiscoverSource<DebianCandidate>
  total: number
}
const discoverQuery = ref('')
const discoverGithub = ref<GitHubCandidate[]>([])
const discoverDebian = ref<DebianCandidate[]>([])
const discoverGithubError = ref('')
const discoverDebianError = ref('')
const discoverLoading = ref(false)
const discoverError = ref('')
const discoverSearched = ref(false)
const debianVersionDrafts = ref<Record<string, string>>({})

interface ProductForm {
  name: string
  vendor: string
  description: string
  homepage: string
  repository_owner: string
  repository_name: string
  package_names: string
  debian_source_package: string
  cpe: string
  purl: string
  ecosystem: 'semver' | 'debian'
  cve_ids: string
  baseline_version: string
  debian_release: string
}

function blankForm(): ProductForm {
  return { name: '', vendor: '', description: '', homepage: '', repository_owner: '', repository_name: '', package_names: '', debian_source_package: '', cpe: '', purl: '', ecosystem: 'semver', cve_ids: '', baseline_version: '', debian_release: '' }
}

const form = ref<ProductForm>(blankForm())
const baselineDrafts = ref<Record<string, string>>({})
const currentVersionDrafts = ref<Record<string, string>>({})
const ignoreTermsDrafts = ref<Record<string, string>>({})
const debianReleaseDrafts = ref<Record<string, string>>({})
const filteredProducts = computed(() => {
  const needle = q.value.trim().toLowerCase()
  return products.value.filter(item => {
    if (filter.value === 'subscribed' && !item.subscription?.enabled) return false
    if (filter.value === 'custom' && !item.custom) return false
    if (filter.value === 'review' && !item.review_count) return false
    if (!needle) return true
    return [item.name, item.vendor, item.description, item.repository_owner, item.repository_name, item.package_names.join(' '), item.debian_source_package].join(' ').toLowerCase().includes(needle)
  })
})
const subscribedCount = computed(() => products.value.filter(item => item.subscription?.enabled).length)
const reviewCount = computed(() => products.value.reduce((total, item) => total + (item.review_count || 0), 0))
const productActionPending = computed(() => Boolean(updatingId.value || checkingId.value))

function setFilter(value: string) {
  if (value === 'all' || value === 'subscribed' || value === 'custom' || value === 'review') filter.value = value
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const result = await apiFetch<{ products: Product[] }>('/api/v1/products')
    products.value = result.products
    baselineDrafts.value = Object.fromEntries(result.products.map(item => [item.id, item.subscription?.baseline_version || '']))
    currentVersionDrafts.value = Object.fromEntries(result.products.map(item => [item.id, item.subscription?.current_version || '']))
    ignoreTermsDrafts.value = Object.fromEntries(result.products.map(item => [item.id, item.subscription?.ignore_terms || '']))
    debianReleaseDrafts.value = Object.fromEntries(result.products.map(item => [item.id, item.subscription?.debian_release || '']))
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The product catalog could not be loaded.'
  } finally {
    loading.value = false
  }
}

function replaceProduct(updated: Product) {
  const index = products.value.findIndex(item => item.id === updated.id)
  if (index >= 0) products.value[index] = { ...updated, review_count: products.value[index]?.review_count || 0 }
}

async function subscribe(item: Product) {
  if (updatingId.value || checkingId.value) return
  updatingId.value = item.id
  error.value = ''
  try {
    const result = await apiFetch<{ product: Product; subscription: Subscription }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { enabled: true } })
    replaceProduct(result.product)
    toast.add({ title: `Now tracking ${item.name}`, description: 'Existing releases and security fixes were added to your queue.', color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The subscription could not be changed.'
  } finally {
    updatingId.value = ''
  }
}

async function setEnabled(item: Product, event: Event) {
  if (updatingId.value || checkingId.value || !item.subscription) return
  const enabled = (event.target as HTMLInputElement).checked
  updatingId.value = item.id
  try {
    const result = await apiFetch<{ product: Product }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { ...item.subscription, enabled } })
    replaceProduct(result.product)
    toast.add({ title: enabled ? 'Subscription enabled' : 'Subscription paused', description: `${item.name} policies were preserved.`, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The subscription could not be changed.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function updatePolicy(item: Product, field: 'include_prereleases' | 'release_notifications' | 'security_notifications', event: Event) {
  if (updatingId.value || checkingId.value || !item.subscription) return
  const value = (event.target as HTMLInputElement).checked
  updatingId.value = item.id
  error.value = ''
  try {
    const result = await apiFetch<{ product: Product }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { ...item.subscription, [field]: value } })
    replaceProduct(result.product)
    toast.add({ title: 'Subscription policy saved', description: `${item.name} notification policy updated.`, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The subscription policy could not be saved.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function saveBaseline(item: Product) {
  if (updatingId.value || checkingId.value || !item.subscription) return
  updatingId.value = item.id
  error.value = ''
  const baseline = (baselineDrafts.value[item.id] || '').trim()
  try {
    const result = await apiFetch<{ product: Product }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { ...item.subscription, baseline_version: baseline } })
    replaceProduct(result.product)
    baselineDrafts.value[item.id] = result.product.subscription?.baseline_version || ''
    toast.add({ title: 'Baseline saved', description: baseline ? `${item.name} now shows releases and security fixes newer than ${baseline}.` : `${item.name} now shows all releases and security fixes.`, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The baseline could not be saved.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function saveCurrentVersion(item: Product) {
  if (updatingId.value || checkingId.value || !item.subscription) return
  updatingId.value = item.id
  error.value = ''
  const version = (currentVersionDrafts.value[item.id] || '').trim()
  try {
    const result = await apiFetch<{ product: Product }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { ...item.subscription, current_version: version } })
    replaceProduct(result.product)
    currentVersionDrafts.value[item.id] = result.product.subscription?.current_version || ''
    toast.add({ title: 'Current version saved', description: version ? `${item.name} is running ${version}.` : `${item.name} current version cleared.`, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The current version could not be saved.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function saveIgnoreTerms(item: Product) {
  if (updatingId.value || checkingId.value || !item.subscription) return
  updatingId.value = item.id
  error.value = ''
  const terms = (ignoreTermsDrafts.value[item.id] || '').trim()
  try {
    const result = await apiFetch<{ product: Product }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { ...item.subscription, ignore_terms: terms } })
    replaceProduct(result.product)
    ignoreTermsDrafts.value[item.id] = result.product.subscription?.ignore_terms || ''
    toast.add({ title: 'Ignore terms saved', description: terms ? `${item.name} hides releases matching: ${terms}.` : `${item.name} no longer ignores any releases.`, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The ignore terms could not be saved.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function saveDebianRelease(item: Product) {
  if (updatingId.value || checkingId.value || !item.subscription) return
  updatingId.value = item.id
  error.value = ''
  const release = (debianReleaseDrafts.value[item.id] || '').trim()
  try {
    const result = await apiFetch<{ product: Product }>(`/api/v1/products/${item.id}/subscription`, { method: 'PUT', body: { ...item.subscription, debian_release: release } })
    replaceProduct(result.product)
    debianReleaseDrafts.value[item.id] = result.product.subscription?.debian_release || ''
    toast.add({ title: 'Debian release saved', description: release ? `${item.name} only shows ${release} security findings.` : `${item.name} shows security findings from all releases.`, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The Debian release could not be saved.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function checkProduct(item: Product) {
  if (checkingId.value || updatingId.value) return
  checkingId.value = item.id
  error.value = ''
  try {
    const result = await apiFetch<{ results: Array<{ status: string; message: string }> }>('/api/v1/checks', { method: 'POST', body: { product_id: item.id } })
    const check = result.results[0]
    if (check?.status === 'failed') error.value = `${item.name}: ${check.message}`
    else toast.add({ title: check?.status === 'cooldown' ? 'Manual check cooldown' : 'Manual check complete', description: check?.message, color: check?.status === 'cooldown' ? 'warning' : 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The manual check could not be started.'
  } finally {
    checkingId.value = ''
  }
}

function openCreate() {
  editingId.value = ''
  form.value = blankForm()
  formError.value = ''
  customOpen.value = true
}

function openEdit(item: Product) {
  editingId.value = item.id
  form.value = { name: item.name, vendor: item.vendor, description: item.description, homepage: item.homepage, repository_owner: item.repository_owner, repository_name: item.repository_name, package_names: item.package_names.join(', '), debian_source_package: item.debian_source_package, cpe: item.cpe, purl: item.purl, ecosystem: item.ecosystem, cve_ids: item.cve_ids.join(', '), baseline_version: item.subscription?.baseline_version || '', debian_release: item.subscription?.debian_release || '' }
  formError.value = ''
  customOpen.value = true
}

async function searchDiscover() {
  if (discoverLoading.value) return
  const query = discoverQuery.value.trim()
  if (!query) {
    discoverError.value = 'Enter a package or repository name to search.'
    return
  }
  discoverLoading.value = true
  discoverError.value = ''
  discoverGithubError.value = ''
  discoverDebianError.value = ''
  discoverSearched.value = true
  try {
    const result = await apiFetch<DiscoverResponse>(`/api/v1/products/discover?q=${encodeURIComponent(query)}`)
    discoverGithub.value = result.github?.results || []
    discoverDebian.value = result.debian?.results || []
    debianVersionDrafts.value = Object.fromEntries(discoverDebian.value.map(candidate => [candidate.name, candidate.versions?.[0]?.version || '']))
    discoverGithubError.value = result.github?.error || ''
    discoverDebianError.value = result.debian?.error || ''
  } catch (cause) {
    discoverGithub.value = []
    discoverDebian.value = []
    debianVersionDrafts.value = {}
    discoverError.value = cause instanceof ApiError ? cause.message : 'Live product search is unavailable right now.'
  } finally {
    discoverLoading.value = false
  }
}

function addGitHubCandidate(candidate: GitHubCandidate) {
  editingId.value = ''
  form.value = {
    ...blankForm(),
    name: candidate.name,
    description: candidate.description,
    homepage: candidate.homepage || candidate.url,
    repository_owner: candidate.owner,
    repository_name: candidate.name,
    baseline_version: candidate.latest_version || ''
  }
  formError.value = ''
  customOpen.value = true
}

function debianVersionOptions(candidate: DebianCandidate): DebianVersion[] {
  const versions = new Map<string, DebianVersion>()
  for (const entry of candidate.versions || []) {
    const current = versions.get(entry.version)
    if (current) current.suites = Array.from(new Set([...current.suites, ...entry.suites]))
    else versions.set(entry.version, { version: entry.version, suites: [...entry.suites] })
  }
  return Array.from(versions.values())
}

function addDebianCandidate(candidate: DebianCandidate) {
  editingId.value = ''
  const selected = debianVersionDrafts.value[candidate.name] || candidate.versions?.[0]?.version || ''
  const selectedEntry = (candidate.versions || []).find(entry => entry.version === selected)
  const release = selectedEntry?.suites?.[0] || ''
  form.value = {
    ...blankForm(),
    name: candidate.name,
    homepage: candidate.url,
    package_names: candidate.name,
    debian_source_package: candidate.name,
    ecosystem: 'debian',
    baseline_version: selected,
    debian_release: release
  }
  formError.value = ''
  customOpen.value = true
}

async function saveProduct() {
  if (savingProduct.value) return
  formError.value = ''
  if (!form.value.name.trim()) {
    formError.value = 'Product name is required.'
    return
  }
  savingProduct.value = true
  const body = { ...form.value, package_names: form.value.package_names.split(',').map(value => value.trim()).filter(Boolean), cve_ids: form.value.cve_ids.split(',').map(value => value.trim().toUpperCase()).filter(Boolean) }
  try {
    const result = await apiFetch<Product>(editingId.value ? `/api/v1/products/${editingId.value}` : '/api/v1/products', { method: editingId.value ? 'PATCH' : 'POST', body })
    if (editingId.value) replaceProduct(result)
    customOpen.value = false
    toast.add({ title: editingId.value ? 'Custom product updated' : 'Custom product created', description: 'Only your account can access this custom catalog entry.', color: 'success' })
    await load()
  } catch (cause) {
    formError.value = cause instanceof ApiError ? cause.message : 'The custom product could not be saved.'
  } finally {
    savingProduct.value = false
  }
}

async function openReview(item: Product) {
  reviewProduct.value = item
  reviewOpen.value = true
  reviewLoading.value = true
  reviewError.value = ''
  reviews.value = []
  try {
    const result = await apiFetch<{ reviews: Vulnerability[] }>(`/api/v1/products/${item.id}/review`)
    reviews.value = result.reviews
  } catch (cause) {
    reviewError.value = cause instanceof ApiError ? cause.message : 'Review matches could not be loaded.'
  } finally {
    reviewLoading.value = false
  }
}

async function runConfirmedAction() {
  if (confirmLoading.value || !confirmAction.value) return
  confirmLoading.value = true
  const { type, product } = confirmAction.value
  try {
    if (type === 'delete') await apiFetch(`/api/v1/products/${product.id}`, { method: 'DELETE' })
    else await apiFetch(`/api/v1/products/${product.id}/subscription`, { method: 'DELETE' })
    confirmAction.value = null
    toast.add({ title: type === 'delete' ? 'Custom product deleted' : 'Subscription removed', description: type === 'delete' ? 'Its imported package matches were returned to unmatched for review.' : 'Existing update decisions were not deleted.', color: 'success' })
    await load()
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The requested change could not be completed.'
    confirmAction.value = null
  } finally {
    confirmLoading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Product catalog" description="Track the software you care about. Subscribe to a product to see its releases and security fixes, or add a private custom product.">
      <template #actions><UButton type="button" color="neutral" variant="soft" icon="i-heroicons-arrow-path" :loading="loading" @click="load">Refresh</UButton><UButton type="button" icon="i-heroicons-plus" @click="openCreate">Add custom product</UButton></template>
    </PageHeader>
    <ErrorAlert v-if="error" title="Product action needs attention" :message="error" retry-label="Reload catalog" @retry="load" />
    <nav class="summary-strip" aria-label="Catalog filters">
      <button type="button" class="summary-item" @click="setFilter('all')"><strong class="mono">{{ products.length }}</strong><span>Visible products</span></button>
      <button type="button" class="summary-item" @click="setFilter('subscribed')"><strong class="mono">{{ subscribedCount }}</strong><span>Enabled subscriptions</span></button>
      <button type="button" class="summary-item" @click="setFilter('custom')"><strong class="mono">{{ products.filter(item => item.custom).length }}</strong><span>Your custom products</span></button>
      <button type="button" class="summary-item" @click="setFilter('review')"><strong class="mono">{{ reviewCount }}</strong><span>Low-confidence reviews</span></button>
    </nav>
    <div class="panel catalog-controls">
      <div class="field filter-search"><label for="product-search">Search catalog</label><input id="product-search" v-model="q" type="search" placeholder="Name, vendor, package, repository…"></div>
      <div class="tabs" role="tablist" aria-label="Catalog filters"><button v-for="value in ['all', 'subscribed', 'custom', 'review']" :key="value" type="button" role="tab" class="tab" :class="{ active: filter === value }" :aria-selected="filter === value" @click="setFilter(value)">{{ value === 'all' ? 'All' : value === 'subscribed' ? 'Subscribed' : value === 'custom' ? 'Custom' : 'Needs review' }}</button></div>
    </div>
    <section class="panel" aria-labelledby="discover-title">
      <div class="section-heading"><span class="section-icon"><AppIcon name="search" :size="20" /></span><div><h2 id="discover-title">Discover products</h2><p>Search GitHub repositories and Debian packages, then add one to your catalog.</p></div></div>
      <form class="inline" @submit.prevent="searchDiscover">
        <div class="field filter-search" style="margin:0;flex:1 1 280px"><label for="discover-search" class="sr-only">Search GitHub and Debian packages</label><input id="discover-search" v-model="discoverQuery" type="search" placeholder="Search GitHub repos and Debian packages, e.g. caddy or openssl…"></div>
        <UButton type="submit" :loading="discoverLoading" :disabled="discoverLoading || !discoverQuery.trim()">{{ discoverLoading ? 'Searching…' : 'Search' }}</UButton>
      </form>
      <p v-if="discoverError" class="field-error" role="alert" style="margin-top:12px">{{ discoverError }}</p>
      <div v-if="discoverLoading" class="field-hint" style="margin-top:12px">Searching GitHub and Debian…</div>
      <template v-else-if="discoverSearched">
        <p v-if="!discoverGithub.length && !discoverDebian.length && !discoverGithubError && !discoverDebianError && !discoverError" class="field-hint" style="margin-top:12px">No packages or repositories matched. Try a different name or keyword.</p>
        <div v-if="discoverGithubError" class="notice notice-warning" style="margin-top:12px"><AppIcon name="alert" :size="16" /><p>GitHub: {{ discoverGithubError }}</p></div>
        <div v-if="discoverDebianError" class="notice notice-warning" style="margin-top:12px"><AppIcon name="alert" :size="16" /><p>Debian: {{ discoverDebianError }}</p></div>
        <div v-if="discoverGithub.length" style="margin-top:12px">
          <h3 style="font-size:13px;margin-bottom:6px">GitHub repositories</h3>
          <ul class="review-list">
            <li v-for="candidate in discoverGithub" :key="candidate.full_name" class="review-item">
              <div class="spread">
                <div><h3 class="mono">{{ candidate.full_name }}</h3><p>{{ candidate.description || 'No description supplied.' }}</p><p v-if="candidate.latest_version" class="mono">Latest {{ candidate.latest_version }}<span v-if="candidate.release_date"> · released {{ formatDate(candidate.release_date) }}</span></p><p v-else class="field-hint">No published release found.</p></div>
                <UButton type="button" size="sm" @click="addGitHubCandidate(candidate)">Add product</UButton>
              </div>
            </li>
          </ul>
        </div>
        <div v-if="discoverDebian.length" style="margin-top:12px">
          <h3 style="font-size:13px;margin-bottom:6px">Debian source packages</h3>
          <ul class="review-list">
            <li v-for="candidate in discoverDebian" :key="candidate.name" class="review-item">
              <div class="spread">
                <div style="flex:1;min-width:0">
                  <h3 class="mono">{{ candidate.name }}</h3>
                  <div v-if="candidate.versions?.length" class="field" style="margin-top:8px;max-width:520px">
                    <label :for="`debian-version-${candidate.name}`">Debian version</label>
                    <select :id="`debian-version-${candidate.name}`" v-model="debianVersionDrafts[candidate.name]" class="input mono">
                      <option v-for="entry in debianVersionOptions(candidate)" :key="entry.version" :value="entry.version">{{ entry.version + (entry.suites.length ? ' · ' + entry.suites.join(', ') : '') }}</option>
                    </select>
                    <p class="field-hint">Quick-pick a version to prefill the baseline in the add-product form.</p>
                  </div>
                  <p v-else class="field-hint">Debian source package</p>
                </div>
                <UButton type="button" size="sm" @click="addDebianCandidate(candidate)">Add product</UButton>
              </div>
            </li>
          </ul>
        </div>
      </template>
    </section>
    <LoadingRows v-if="loading" :rows="5" label="Loading product catalog" />
    <EmptyState v-else-if="!filteredProducts.length" title="No products found" description="Try a different search, or add a custom product to start tracking software." icon="products"><UButton type="button" @click="openCreate">Add custom product</UButton></EmptyState>
    <div v-else class="product-list">
      <article v-for="item in filteredProducts" :key="item.id" class="panel product-row">
        <div class="product-main">
          <div class="spread product-title-line">
            <div><h2>{{ item.name }}</h2><p>{{ item.vendor || 'Independent vendor' }} <span v-if="item.custom" class="badge badge-neutral">Custom / private</span></p></div>
            <div class="inline"><span v-if="item.subscription?.enabled" class="badge badge-not_affected">Subscribed</span><span v-else-if="item.subscription" class="badge badge-neutral">Paused</span><span v-if="item.subscription?.current_version" class="badge badge-neutral mono">v{{ item.subscription.current_version }}</span><span class="badge badge-neutral">{{ item.ecosystem }}</span></div>
          </div>
          <p>{{ item.description || 'No description supplied.' }}</p>
          <dl class="product-facts">
            <div v-if="item.repository_owner"><dt>GitHub</dt><dd class="mono"><a :href="`https://github.com/${item.repository_owner}/${item.repository_name}`" target="_blank" rel="noopener noreferrer nofollow">{{ item.repository_owner }}/{{ item.repository_name }}</a></dd></div>
            <div v-if="item.package_names.length"><dt>Packages</dt><dd class="mono">{{ item.package_names.join(', ') }}</dd></div>
            <div v-if="item.debian_source_package"><dt>Debian source</dt><dd class="mono">{{ item.debian_source_package }}</dd></div>
            <div v-if="item.cpe"><dt>CPE</dt><dd class="mono break-anywhere">{{ item.cpe }}</dd></div>
            <div v-if="item.purl"><dt>PURL</dt><dd class="mono break-anywhere">{{ item.purl }}</dd></div>
          </dl>
          <div class="inline product-links"><a v-if="item.homepage" :href="item.homepage" target="_blank" rel="noopener noreferrer nofollow" class="text-link">Vendor homepage <AppIcon name="external" :size="12" /></a><button v-if="item.review_count" type="button" class="text-button warning-text" @click="openReview(item)">{{ item.review_count }} low-confidence CVE match{{ item.review_count === 1 ? '' : 'es' }} to review</button></div>
          <div v-if="item.subscription" class="version-bar">
            <div class="field version-field"><label :for="`current-version-${item.id}`">Current version</label><div class="inline"><input :id="`current-version-${item.id}`" v-model="currentVersionDrafts[item.id]" type="text" class="mono" maxlength="255" placeholder="Not set"><UButton type="button" size="sm" color="neutral" variant="soft" :loading="updatingId === item.id" :disabled="productActionPending" @click="saveCurrentVersion(item)">{{ updatingId === item.id ? 'Saving…' : 'Save' }}</UButton></div></div>
            <div class="field version-field"><label :for="`ignore-terms-${item.id}`">Ignore terms</label><div class="inline"><input :id="`ignore-terms-${item.id}`" v-model="ignoreTermsDrafts[item.id]" type="text" class="mono" maxlength="500" placeholder="rc, dev, beta"><UButton type="button" size="sm" color="neutral" variant="soft" :loading="updatingId === item.id" :disabled="productActionPending" @click="saveIgnoreTerms(item)">{{ updatingId === item.id ? 'Saving…' : 'Save' }}</UButton></div></div>
            <div v-if="item.ecosystem === 'debian'" class="field version-field"><label :for="`debian-release-${item.id}`">Debian release</label><div class="inline"><input :id="`debian-release-${item.id}`" v-model="debianReleaseDrafts[item.id]" type="text" class="mono" maxlength="100" placeholder="trixie, bookworm…"><UButton type="button" size="sm" color="neutral" variant="soft" :loading="updatingId === item.id" :disabled="productActionPending" @click="saveDebianRelease(item)">{{ updatingId === item.id ? 'Saving…' : 'Save' }}</UButton></div><p class="field-hint">Only security findings for this release appear in your feed. Leave empty to see all releases.</p></div>
          </div>
        </div>
        <div class="product-actions">
          <UButton v-if="!item.subscription?.enabled" type="button" size="sm" :loading="updatingId === item.id" :disabled="productActionPending" @click="subscribe(item)">{{ updatingId === item.id ? 'Subscribing…' : 'Subscribe' }}</UButton>
          <label v-else class="check-row"><input type="checkbox" :checked="item.subscription.enabled" :disabled="productActionPending" @change="setEnabled(item, $event)"><span>Enabled</span></label>
          <UButton v-if="item.subscription?.enabled" type="button" size="sm" color="neutral" variant="soft" :loading="checkingId === item.id" :disabled="productActionPending" @click="checkProduct(item)">{{ checkingId === item.id ? 'Checking…' : 'Check now' }}</UButton>
          <UButton v-if="item.custom" type="button" size="sm" color="neutral" variant="ghost" :disabled="productActionPending" @click="openEdit(item)">Edit</UButton>
          <UButton v-if="item.subscription" type="button" size="sm" color="neutral" variant="ghost" :disabled="productActionPending" @click="() => { confirmAction = { type: 'unsubscribe', product: item } }">Unsubscribe</UButton>
          <UButton v-if="item.custom" type="button" size="sm" color="error" variant="ghost" :disabled="productActionPending" @click="() => { confirmAction = { type: 'delete', product: item } }">Delete</UButton>
        </div>
        <details v-if="item.subscription" class="policy-details">
          <summary>Subscription and notification policies</summary>
          <div class="policy-grid">
            <div class="field policy-baseline"><label :for="`baseline-${item.id}`">Baseline version</label><div class="inline"><input :id="`baseline-${item.id}`" v-model="baselineDrafts[item.id]" type="text" class="mono" maxlength="255" placeholder="Track all releases"><UButton type="button" size="sm" color="neutral" variant="soft" :loading="updatingId === item.id" :disabled="productActionPending" @click="saveBaseline(item)">{{ updatingId === item.id ? 'Saving…' : 'Save' }}</UButton></div><p class="field-hint">Only releases and security fixes newer than this version appear in your queue. Leave empty to see everything.</p></div>
            <label class="check-row"><input type="checkbox" :checked="item.subscription.include_prereleases" :disabled="productActionPending" @change="updatePolicy(item, 'include_prereleases', $event)"><span>Include prereleases<small>Drafts remain excluded.</small></span></label>
            <label class="check-row"><input type="checkbox" :checked="item.subscription.release_notifications" :disabled="productActionPending" @change="updatePolicy(item, 'release_notifications', $event)"><span>Release notifications<small>Respect channel event policies.</small></span></label>
            <label class="check-row"><input type="checkbox" :checked="item.subscription.security_notifications" :disabled="productActionPending" @change="updatePolicy(item, 'security_notifications', $event)"><span>Security notifications<small>CVE and Debian findings.</small></span></label>
          </div>
        </details>
      </article>
    </div>

    <UModal v-model:open="customOpen" :close="false" :ui="{ content: 'max-w-3xl overflow-y-auto' }">
      <template #content>
        <form class="panel modal-panel" @submit.prevent="saveProduct">
          <div class="spread"><div><h2>{{ editingId ? 'Edit custom product' : 'Add custom product' }}</h2><p>Private to your account. Provide only the source data you need.</p></div><button type="button" class="icon-button" aria-label="Close custom product form" :disabled="savingProduct" @click="customOpen = false"><AppIcon name="x" :size="18" /></button></div>
          <div class="form-grid">
            <div class="field"><label for="product-name">Name *</label><input id="product-name" v-model="form.name" maxlength="120" required></div>
            <div class="field"><label for="product-vendor">Vendor</label><input id="product-vendor" v-model="form.vendor" maxlength="120"></div>
            <div class="field form-grid-full"><label for="product-description">Description</label><textarea id="product-description" v-model="form.description" maxlength="5000" /></div>
            <div class="field form-grid-full"><label for="product-homepage">Homepage URL</label><input id="product-homepage" v-model="form.homepage" type="url" placeholder="https://vendor.example/product"></div>
            <div class="field"><label for="repository-owner">GitHub owner</label><input id="repository-owner" v-model="form.repository_owner" placeholder="owner"></div>
            <div class="field"><label for="repository-name">GitHub repository</label><input id="repository-name" v-model="form.repository_name" placeholder="repository"></div>
            <div class="field form-grid-full"><label for="package-names">Linux package names</label><input id="package-names" v-model="form.package_names" placeholder="package-one, package-two"><p class="field-hint">Comma-separated, up to 50. Exact names produce high-confidence import matches.</p></div>
            <div class="field"><label for="debian-source">Debian source package</label><input id="debian-source" v-model="form.debian_source_package" class="mono"></div>
            <div class="field"><label for="product-ecosystem">Version ecosystem</label><select id="product-ecosystem" v-model="form.ecosystem" class="input"><option value="semver">Semantic version</option><option value="debian">Debian version</option></select></div>
            <div v-if="!editingId" class="field form-grid-full"><label for="product-baseline">Baseline version</label><input id="product-baseline" v-model="form.baseline_version" class="mono" maxlength="255" placeholder="e.g. 1.2.3"><p class="field-hint">Only releases and security fixes newer than this version appear in your queue. Pre-filled with the latest known version; leave empty to see everything.</p></div>
            <div class="field form-grid-full"><label for="product-cpe">CPE match data</label><input id="product-cpe" v-model="form.cpe" class="mono" maxlength="1000"></div>
            <div class="field form-grid-full"><label for="product-purl">PURL match data</label><input id="product-purl" v-model="form.purl" class="mono" maxlength="1000"></div>
            <div class="field form-grid-full"><label for="product-cves">Explicit CVE mappings</label><textarea id="product-cves" v-model="form.cve_ids" class="mono" placeholder="CVE-2025-0001, CVE-2025-0002" /><p class="field-hint">Comma-separated, up to 100 explicit identifiers.</p></div>
          </div>
          <p v-if="formError" class="field-error" role="alert">{{ formError }}</p>
          <div class="inline modal-actions"><UButton type="submit" :loading="savingProduct" :disabled="savingProduct">{{ savingProduct ? 'Saving…' : editingId ? 'Save custom product' : 'Create and subscribe' }}</UButton><UButton type="button" color="neutral" variant="ghost" :disabled="savingProduct" @click="() => { customOpen = false }">Cancel</UButton></div>
        </form>
      </template>
    </UModal>

    <USlideover v-model:open="reviewOpen" :close="false" :ui="{ content: 'max-w-2xl' }">
      <template #content>
        <div class="panel slideover-panel">
          <div class="spread"><div><h2>Low-confidence CVE review</h2><p>{{ reviewProduct?.name }}</p></div><button type="button" class="icon-button" aria-label="Close review" @click="reviewOpen = false"><AppIcon name="x" :size="18" /></button></div>
          <div class="notice notice-warning"><AppIcon name="alert" :size="17" /><p>Keyword-only matches are not confirmed applicability. They do not silently create subscriptions or confirmed updates.</p></div>
          <LoadingRows v-if="reviewLoading" :rows="3" label="Loading low-confidence matches" />
          <ErrorAlert v-else-if="reviewError" title="Review unavailable" :message="reviewError" />
          <EmptyState v-else-if="!reviews.length" title="No low-confidence matches" description="This product has no keyword-only CVE mappings waiting for review." icon="check" />
          <div v-else class="stack">
            <article v-for="item in reviews" :key="item.mapping_id" class="review-item"><div class="spread"><h3 class="mono">{{ item.cve_id }}</h3><StateBadge kind="severity" :value="item.severity" /></div><p>{{ item.summary }}</p><p v-if="item.affected_range" class="mono">Range: {{ item.affected_range }}</p><p v-if="item.fixed_version" class="mono">Fixed: {{ item.fixed_version }}</p><StateBadge kind="confidence" value="low" /><p v-if="item.source_reference" class="mono break-anywhere">{{ item.source_reference }}</p></article>
          </div>
        </div>
      </template>
    </USlideover>

    <UModal :open="confirmAction !== null" :close="false" @update:open="value => { if (!value && !confirmLoading) confirmAction = null }">
      <template #content>
        <div v-if="confirmAction" class="panel modal-panel modal-small">
          <span class="empty-state-icon"><AppIcon name="alert" :size="22" /></span>
          <h2>{{ confirmAction.type === 'delete' ? 'Delete custom product?' : 'Remove subscription?' }}</h2>
          <p>{{ confirmAction.type === 'delete' ? `${confirmAction.product.name} and its private matching data, updates, and decision history will be removed. Imported packages become unmatched.` : `${confirmAction.product.name} will no longer receive new queue entries or notifications. Existing decisions are not deleted.` }}</p>
          <div class="inline modal-actions"><UButton type="button" :color="confirmAction.type === 'delete' ? 'error' : 'primary'" :loading="confirmLoading" :disabled="confirmLoading" @click="runConfirmedAction">{{ confirmLoading ? 'Working…' : confirmAction.type === 'delete' ? 'Delete product' : 'Remove subscription' }}</UButton><UButton type="button" color="neutral" variant="ghost" :disabled="confirmLoading" @click="() => { confirmAction = null }">Cancel</UButton></div>
        </div>
      </template>
    </UModal>
  </div>
</template>
