<script setup lang="ts">
import type { TableColumn } from '@nuxt/ui'
import type { UpdateStatus, UpdateSummary } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { sourceLabel, statusLabel, statusOptions } from '~/utils/format'

const props = withDefaults(defineProps<{
  updates: UpdateSummary[]
  loading?: boolean
  emptyTitle?: string
  emptyDescription?: string
}>(), {
  loading: false,
  emptyTitle: 'No updates found',
  emptyDescription: 'Clear the filters or subscribe to a product to start tracking updates.'
})

const emit = defineEmits<{ changed: [] }>()
const toast = useToast()
const updating = ref('')
const bumping = ref('')
const slideoverOpen = ref(false)
const slideoverUpdate = ref<UpdateSummary | null>(null)
const selected = ref<string[]>([])
const bulkStatus = ref<UpdateStatus>('in_progress')
const bulkNote = ref('')
const bulkSaving = ref(false)
const bulkBumpSaving = ref(false)

const columns: TableColumn<UpdateSummary>[] = [
  { id: 'select', header: '' },
  { accessorKey: 'product', header: 'Product' },
  { id: 'change', header: 'Change' },
  { id: 'evidence', header: 'Evidence' },
  { accessorKey: 'severity', header: 'Severity' },
  { accessorKey: 'inventory', header: 'Inventory' },
  { accessorKey: 'status', header: 'Status' },
  { id: 'actions', header: 'Open' }
]

const allSelected = computed(() => props.updates.length > 0 && props.updates.every(update => selected.value.includes(update.id)))

watch(() => props.updates, updates => {
  const ids = new Set(updates.map(update => update.id))
  selected.value = selected.value.filter(id => ids.has(id))
})

function toggleSelect(id: string, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  selected.value = checked ? [...new Set([...selected.value, id])] : selected.value.filter(value => value !== id)
}

function toggleAll(event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  selected.value = checked ? props.updates.map(update => update.id) : []
}

async function applyBulk() {
  if (bulkSaving.value || !selected.value.length) return
  if (bulkStatus.value === 'wont_do' && !bulkNote.value.trim()) {
    toast.add({ title: 'Note required', description: 'Add a reason before marking these as Won’t do.', color: 'error' })
    return
  }
  bulkSaving.value = true
  try {
    const result = await apiFetch<{ updated: number; results: Array<{ id: string; status: string; message?: string }> }>('/api/v1/updates/bulk-state', {
      method: 'POST',
      body: { update_ids: selected.value, status: bulkStatus.value, note: bulkNote.value.trim() }
    })
    const failed = result.results.filter(item => item.status === 'error').length
    toast.add({
      title: failed ? 'Some updates could not be saved' : 'Updates saved',
      description: `${result.updated} update${result.updated === 1 ? '' : 's'} marked as ${statusLabel(bulkStatus.value)}${failed ? `; ${failed} failed` : ''}.`,
      color: failed ? 'warning' : 'success'
    })
    selected.value = []
    bulkNote.value = ''
    emit('changed')
  } catch (cause) {
    toast.add({ title: 'Could not save updates', description: cause instanceof ApiError ? cause.message : 'Try again.', color: 'error' })
  } finally {
    bulkSaving.value = false
  }
}

function canBump(update: UpdateSummary) {
  return update.kind === 'release' && !!update.target_version.trim()
}

async function bumpVersion(update: UpdateSummary) {
  const target = update.target_version.trim()
  if (!target || bumping.value) return
  bumping.value = update.id
  try {
    await apiFetch(`/api/v1/products/${update.product.id}/bump`, {
      method: 'POST',
      body: { version: target }
    })
    toast.add({ title: `Bumped to ${target}`, description: `${update.product.name} marked as done; this and all older updates were resolved.`, color: 'success' })
    emit('changed')
  } catch (cause) {
    toast.add({ title: 'Could not bump version', description: cause instanceof ApiError ? cause.message : 'Try again.', color: 'error' })
  } finally {
    bumping.value = ''
  }
}

async function applyBulkBump() {
  if (bulkBumpSaving.value || !selected.value.length) return
  bulkBumpSaving.value = true
  try {
    const result = await apiFetch<{ updated: number; results: Array<{ status: string; message?: string }> }>('/api/v1/updates/bulk-bump', {
      method: 'POST',
      body: { update_ids: selected.value }
    })
    const failed = result.results.filter(item => item.status === 'error').length
    toast.add({
      title: failed ? 'Some products could not be bumped' : 'Versions bumped',
      description: `${result.updated} product${result.updated === 1 ? '' : 's'} bumped; selected and older updates marked as done${failed ? `; ${failed} failed` : ''}.`,
      color: failed ? 'warning' : 'success'
    })
    selected.value = []
    emit('changed')
  } catch (cause) {
    toast.add({ title: 'Could not bump versions', description: cause instanceof ApiError ? cause.message : 'Try again.', color: 'error' })
  } finally {
    bulkBumpSaving.value = false
  }
}

function openDetail(update: UpdateSummary) {
  slideoverUpdate.value = update
  slideoverOpen.value = true
}

async function changeStatus(update: UpdateSummary, status: UpdateStatus) {
  if (status === update.status) return
  if (status === 'wont_do') {
    openDetail(update)
    return
  }
  updating.value = update.id
  try {
    await apiFetch<UpdateSummary>(`/api/v1/updates/${update.id}/state`, {
      method: 'PATCH',
      body: { status, note: '' }
    })
    toast.add({ title: 'Decision saved', description: `${update.product.name} marked as ${statusLabel(status)}.`, color: 'success' })
    emit('changed')
  } catch (cause) {
    toast.add({ title: 'Could not save decision', description: cause instanceof ApiError ? cause.message : 'Try again.', color: 'error' })
  } finally {
    updating.value = ''
  }
}

function evidenceSources(update: UpdateSummary) {
  return [...new Set(update.evidence.map(item => sourceLabel(item.source)))].join(' + ') || 'No source linked'
}

function evidenceIDs(update: UpdateSummary) {
  return update.evidence.map(item => item.source_id).join(', ') || 'No linked evidence'
}
</script>

<template>
  <div>
    <LoadingRows v-if="loading" :rows="4" label="Loading update queue" />
    <EmptyState v-else-if="!updates.length" :title="emptyTitle" :description="emptyDescription" icon="queue">
      <NuxtLink to="/products" class="button button-primary"><AppIcon name="plus" :size="15" />Browse products</NuxtLink>
    </EmptyState>
    <template v-else>
      <div v-if="selected.length" class="panel bulk-bar" role="region" aria-label="Bulk actions">
        <div class="spread">
          <strong class="mono">{{ selected.length }} selected</strong>
          <button type="button" class="text-button" @click="selected = []">Clear selection</button>
        </div>
        <div class="inline bulk-controls">
          <USelect v-model="bulkStatus" :items="statusOptions" aria-label="Bulk status" />
          <div class="field bulk-note">
            <label for="bulk-note" class="sr-only">Bulk decision note</label>
            <input id="bulk-note" v-model="bulkNote" type="text" maxlength="2000" placeholder="Note (required for Won’t do)">
          </div>
          <UButton type="button" :loading="bulkSaving" :disabled="bulkSaving || bulkBumpSaving" @click="applyBulk">{{ bulkSaving ? 'Applying…' : 'Apply to selected' }}</UButton>
          <UButton type="button" color="primary" variant="soft" icon="i-heroicons-check" :loading="bulkBumpSaving" :disabled="bulkSaving || bulkBumpSaving" @click="applyBulkBump">{{ bulkBumpSaving ? 'Bumping…' : 'Done & bump selected' }}</UButton>
        </div>
      </div>
      <div class="panel desktop-table" style="padding: 0; overflow: hidden">
        <UTable :data="updates" :columns="columns" :ui="{ root: 'table-wrap', base: 'data-table', th: 'text-left', td: 'align-middle' }">
          <template #select-header>
            <input type="checkbox" :checked="allSelected" aria-label="Select all updates" @change="toggleAll">
          </template>
          <template #select-cell="{ row: { original: row } }">
            <input type="checkbox" :checked="selected.includes(row.id)" :aria-label="`Select ${row.product.name} ${row.target_version || ''}`" @change="toggleSelect(row.id, $event)">
          </template>
          <template #product-cell="{ row: { original: row } }">
            <NuxtLink :to="`/updates/${row.id}`" class="text-button desktop-only">{{ row.product.name }}</NuxtLink>
            <button type="button" class="text-button mobile-only" @click="openDetail(row)">{{ row.product.name }}</button>
            <span class="cell-sub">{{ row.kind === 'release' ? 'Release update' : row.kind === 'security' ? 'Security update' : 'Review required' }}</span>
          </template>
          <template #change-cell="{ row: { original: row } }">
            <div class="version-change mono">
              <span>{{ row.previous_version || 'Not recorded' }}</span>
              <AppIcon name="arrow" :size="13" />
              <span>{{ row.target_version || 'Review required' }}</span>
            </div>
          </template>
          <template #evidence-cell="{ row: { original: row } }">
            <span>{{ evidenceIDs(row) }}</span>
            <span class="cell-sub">{{ evidenceSources(row) }}</span>
          </template>
          <template #severity-cell="{ row: { original: row } }">
            <StateBadge kind="severity" :value="row.severity" />
          </template>
          <template #inventory-cell="{ row: { original: row } }">
            <template v-if="row.inventory.length">
              <span class="mono">{{ row.inventory[0]?.display_name }}</span>
              <span class="cell-sub">{{ row.inventory.length }} imported {{ row.inventory.length === 1 ? 'snapshot' : 'snapshots' }}</span>
              <StateBadge v-if="row.inventory[0]" kind="applicability" :value="row.inventory[0].applicability_status" />
            </template>
            <span v-else class="muted">No imported match</span>
          </template>
          <template #status-cell="{ row: { original: row } }">
            <USelect
              :model-value="row.status"
              :items="statusOptions"
              :disabled="updating === row.id"
              :aria-label="`Status for ${row.product.name}`"
              @update:model-value="value => changeStatus(row, value as UpdateStatus)"
            />
          </template>
          <template #actions-cell="{ row: { original: row } }">
            <div class="inline" style="flex-wrap: nowrap">
              <button v-if="canBump(row)" type="button" class="icon-button desktop-only" :disabled="bumping === row.id" :aria-label="`Mark ${row.product.name} done and bump to ${row.target_version}`" :title="`Done & bump to ${row.target_version}`" @click="bumpVersion(row)"><AppIcon name="check" :size="15" /></button>
              <NuxtLink :to="`/updates/${row.id}`" class="icon-button desktop-only" :aria-label="`Open ${row.product.name} details`"><AppIcon name="chevron" :size="15" /></NuxtLink>
            </div>
            <button type="button" class="icon-button mobile-only" :aria-label="`Open ${row.product.name} details`" @click="openDetail(row)"><AppIcon name="chevron" :size="15" /></button>
          </template>
        </UTable>
      </div>
      <div class="mobile-records">
        <article v-for="update in updates" :key="update.id" class="record-card">
          <div class="record-row">
            <div class="inline" style="gap: 10px">
              <input type="checkbox" :checked="selected.includes(update.id)" :aria-label="`Select ${update.product.name} ${update.target_version || ''}`" @change="toggleSelect(update.id, $event)">
              <div>
                <button type="button" class="text-button" @click="openDetail(update)">{{ update.product.name }}</button>
                <span class="cell-sub">{{ update.kind }} · {{ evidenceSources(update) }}</span>
              </div>
            </div>
            <StateBadge kind="severity" :value="update.severity" />
          </div>
          <div class="record-row">
            <span class="record-label">Version change</span>
            <span class="record-value mono">{{ update.previous_version || 'Not recorded' }} → {{ update.target_version || 'Review required' }}</span>
          </div>
          <div class="record-row">
            <span class="record-label">Evidence</span>
            <span class="record-value">{{ evidenceIDs(update) }}</span>
          </div>
          <div class="record-row">
            <span class="record-label">Imported inventory</span>
            <span class="record-value">
              <template v-if="update.inventory.length">{{ update.inventory.length }} snapshots · {{ update.inventory[0]?.applicability_status.replaceAll('_', ' ') }}</template>
              <template v-else>No imported match</template>
            </span>
          </div>
          <div class="field" style="margin: 0">
            <label :for="`status-${update.id}`">Workflow status</label>
            <USelect
              :id="`status-${update.id}`"
              :model-value="update.status"
              :items="statusOptions"
              :disabled="updating === update.id"
              @update:model-value="value => changeStatus(update, value as UpdateStatus)"
            />
          </div>
          <button v-if="canBump(update)" type="button" class="button button-primary button-full" :disabled="bumping === update.id" @click="bumpVersion(update)">{{ bumping === update.id ? 'Bumping…' : `Done & bump to ${update.target_version}` }}</button>
          <button type="button" class="button button-secondary button-full" @click="openDetail(update)">Open evidence and decision</button>
        </article>
      </div>
    </template>
    <USlideover v-model:open="slideoverOpen" :close="false" :ui="{ content: 'max-w-3xl' }">
      <template #content>
        <UpdateDetailView v-if="slideoverUpdate" :update-id="slideoverUpdate.id" in-slideover @changed="emit('changed')" @close="slideoverOpen = false" />
      </template>
    </USlideover>
  </div>
</template>
