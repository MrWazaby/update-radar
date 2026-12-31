<script setup lang="ts">
import type { QueueResponse } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { severityRank } from '~/utils/format'

useHead({ title: 'Triage queue · Update Radar' })
const toast = useToast()
const { refreshKey } = useImportDraft()
const data = ref<QueueResponse>({ updates: [], total: 0, sources: [] })
const loading = ref(true)
const error = ref('')
const checking = ref(false)
const checkMessage = ref('')

const triageUpdates = computed(() => data.value.updates
  .filter(update => update.status === 'to_check' || update.status === 'in_progress')
  .sort((a, b) => severityRank(b.severity) - severityRank(a.severity) || b.last_seen.localeCompare(a.last_seen)))
const affectedCount = computed(() => data.value.updates.filter(update => update.inventory.some(impact => impact.affected)).length)
const highCount = computed(() => triageUpdates.value.filter(update => update.severity === 'high' || update.severity === 'critical').length)

async function load() {
  loading.value = true
  error.value = ''
  try {
    data.value = await apiFetch<QueueResponse>('/api/v1/queue')
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The triage queue could not be loaded.'
  } finally {
    loading.value = false
  }
}

async function checkNow() {
  if (checking.value) return
  checking.value = true
  checkMessage.value = ''
  try {
    const result = await apiFetch<{ results: Array<{ product_id: string; status: string; message: string; sources?: Array<{ name: string; status: string }> }> }>('/api/v1/checks', { method: 'POST', body: {} })
    const failed = result.results.filter(item => item.status === 'failed').length
    const cooldown = result.results.filter(item => item.status === 'cooldown').length
    const sourceErrors = result.results.reduce((total, item) => total + (item.sources || []).filter(source => source.status === 'failed').length, 0)
    const parts = [`Checked ${result.results.length} product${result.results.length === 1 ? '' : 's'}.`, `${failed} failed; ${cooldown} in cooldown.`]
    if (sourceErrors > 0) parts.push(`${sourceErrors} source error${sourceErrors === 1 ? '' : 's'} — showing last known good data.`)
    checkMessage.value = parts.join(' ')
    toast.add({ title: failed ? 'Check finished with errors' : sourceErrors ? 'Check finished with some source errors' : 'Check complete', description: checkMessage.value, color: failed || sourceErrors ? 'warning' : 'success' })
    await load()
  } catch (cause) {
    checkMessage.value = cause instanceof ApiError ? cause.message : 'Manual checks could not be started.'
  } finally {
    checking.value = false
  }
}

onMounted(load)
watch(refreshKey, load)
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Update triage" description="Review what changed, check the evidence, and decide what to do. Severity is deterministic — AI analysis is advisory only.">
      <template #actions>
        <UButton type="button" color="neutral" variant="soft" icon="i-heroicons-arrow-path" :loading="loading" @click="load">Refresh</UButton>
        <UButton type="button" icon="i-heroicons-arrow-path-rounded-square" :loading="checking" :disabled="checking" @click="checkNow">{{ checking ? 'Checking…' : 'Check now' }}</UButton>
      </template>
    </PageHeader>
    <ErrorAlert v-if="error" title="Dashboard unavailable" :message="error" retry-label="Try again" @retry="load" />
    <div v-if="checkMessage" class="notice" :class="checkMessage.includes('failed') ? 'notice-warning' : 'notice-success'" role="status"><AppIcon name="integrations" :size="17" /><p>{{ checkMessage }}</p></div>
    <nav class="summary-strip" aria-label="Queue filters">
      <NuxtLink to="/updates?status=to_check" class="summary-item"><strong class="mono">{{ data.updates.filter(update => update.status === 'to_check').length }}</strong><span>To check</span></NuxtLink>
      <NuxtLink to="/updates?status=in_progress" class="summary-item"><strong class="mono">{{ data.updates.filter(update => update.status === 'in_progress').length }}</strong><span>In progress</span></NuxtLink>
      <NuxtLink to="/updates?inventory=affected" class="summary-item"><strong class="mono">{{ affectedCount }}</strong><span>Affected imports</span></NuxtLink>
      <NuxtLink to="/updates?severity=critical" class="summary-item"><strong class="mono">{{ highCount }}</strong><span>High / critical active</span></NuxtLink>
    </nav>
    <SourceHealth :sources="data.sources" :products="data.products" show-digest />
    <section aria-labelledby="queue-title">
      <div class="section-heading queue-heading">
        <div><h2 id="queue-title">Needs attention</h2><p>Updates waiting for your decision, ordered by severity and latest activity.</p></div>
        <NuxtLink to="/updates" class="text-link">All updates <AppIcon name="arrow" :size="14" /></NuxtLink>
      </div>
      <UpdateQueue :updates="triageUpdates" :loading="loading" empty-title="You're all caught up" empty-description="No updates need your attention right now. New releases and security fixes will appear here after the next source check." @changed="load" />
    </section>
    <ImportPanel compact @confirmed="load" />
  </div>
</template>
