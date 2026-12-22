<script setup lang="ts">
import type { UpdateStatus, UpdateSummary } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { sourceLabel, statusLabel, statusOptions } from '~/utils/format'

withDefaults(defineProps<{
  updates: UpdateSummary[]
  loading?: boolean
  emptyTitle?: string
  emptyDescription?: string
}>(), {
  loading: false,
  emptyTitle: 'No updates match',
  emptyDescription: 'Clear the filters or subscribe to a product to start building your queue.'
})

const emit = defineEmits<{ changed: [] }>()
const toast = useToast()
const updating = ref('')
const slideoverOpen = ref(false)
const slideoverUpdate = ref<UpdateSummary | null>(null)

const columns = [
  { key: 'product', label: 'Product' },
  { key: 'change', label: 'Change' },
  { key: 'evidence', label: 'Evidence' },
  { key: 'severity', label: 'Severity' },
  { key: 'inventory', label: 'Inventory' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: 'Open' }
]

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
    toast.add({ title: 'Decision saved', description: `${update.product.name} is now ${statusLabel(status)}.`, color: 'green' })
    emit('changed')
  } catch (cause) {
    toast.add({ title: 'Decision not saved', description: cause instanceof ApiError ? cause.message : 'Try again.', color: 'red' })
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
      <div class="panel desktop-table" style="padding: 0; overflow: hidden">
        <UTable :rows="updates" :columns="columns" :ui="{ wrapper: 'table-wrap', table: 'data-table', th: { base: 'text-left' }, td: { base: 'align-middle' } }">
          <template #product-data="{ row }">
            <NuxtLink :to="`/updates/${row.id}`" class="text-button desktop-only">{{ row.product.name }}</NuxtLink>
            <button type="button" class="text-button mobile-only" @click="openDetail(row)">{{ row.product.name }}</button>
            <span class="cell-sub">{{ row.kind === 'release' ? 'Release update' : row.kind === 'security' ? 'Security update' : 'Review required' }}</span>
          </template>
          <template #change-data="{ row }">
            <div class="version-change mono">
              <span>{{ row.previous_version || 'Not recorded' }}</span>
              <AppIcon name="arrow" :size="13" />
              <span>{{ row.target_version || 'Review required' }}</span>
            </div>
          </template>
          <template #evidence-data="{ row }">
            <span>{{ evidenceIDs(row) }}</span>
            <span class="cell-sub">{{ evidenceSources(row) }}</span>
          </template>
          <template #severity-data="{ row }">
            <StateBadge kind="severity" :value="row.severity" />
          </template>
          <template #inventory-data="{ row }">
            <template v-if="row.inventory.length">
              <span class="mono">{{ row.inventory[0]?.display_name }}</span>
              <span class="cell-sub">{{ row.inventory.length }} imported {{ row.inventory.length === 1 ? 'snapshot' : 'snapshots' }}</span>
              <StateBadge v-if="row.inventory[0]" kind="applicability" :value="row.inventory[0].applicability_status" />
            </template>
            <span v-else class="muted">No imported match</span>
          </template>
          <template #status-data="{ row }">
            <USelect
              :model-value="row.status"
              :options="statusOptions"
              :disabled="updating === row.id"
              :aria-label="`Status for ${row.product.name}`"
              @update:model-value="value => changeStatus(row, value as UpdateStatus)"
            />
          </template>
          <template #actions-data="{ row }">
            <NuxtLink :to="`/updates/${row.id}`" class="icon-button desktop-only" :aria-label="`Open ${row.product.name} details`"><AppIcon name="chevron" :size="15" /></NuxtLink>
            <button type="button" class="icon-button mobile-only" :aria-label="`Open ${row.product.name} details`" @click="openDetail(row)"><AppIcon name="chevron" :size="15" /></button>
          </template>
        </UTable>
      </div>
      <div class="mobile-records">
        <article v-for="update in updates" :key="update.id" class="record-card">
          <div class="record-row">
            <div>
              <button type="button" class="text-button" @click="openDetail(update)">{{ update.product.name }}</button>
              <span class="cell-sub">{{ update.kind }} · {{ evidenceSources(update) }}</span>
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
              :options="statusOptions"
              :disabled="updating === update.id"
              @update:model-value="value => changeStatus(update, value as UpdateStatus)"
            />
          </div>
          <button type="button" class="button button-secondary button-full" @click="openDetail(update)">Open evidence and decision</button>
        </article>
      </div>
    </template>
    <USlideover v-model="slideoverOpen" :ui="{ width: 'max-w-3xl' }">
      <UpdateDetailView v-if="slideoverUpdate" :update-id="slideoverUpdate.id" in-slideover @changed="emit('changed')" @close="slideoverOpen = false" />
    </USlideover>
  </div>
</template>
