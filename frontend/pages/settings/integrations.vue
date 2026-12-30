<script setup lang="ts">
import type { Integrations } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { formatDate, relativeTime, sourceLabel } from '~/utils/format'

useHead({ title: 'Integrations · Update Radar' })
const toast = useToast()
const data = ref<Integrations | null>(null)
const loading = ref(true)
const error = ref('')
const checking = ref(false)
const checkMessage = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    data.value = await apiFetch<Integrations>('/api/v1/integrations')
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'Integration status could not be loaded.'
  } finally {
    loading.value = false
  }
}

async function checkNow() {
  checking.value = true
  checkMessage.value = ''
  try {
    const result = await apiFetch<{ results: Array<{ status: string; message: string; sources?: Array<{ name: string; status: string }> }> }>('/api/v1/checks', { method: 'POST', body: {} })
    const failed = result.results.filter(item => item.status === 'failed').length
    const sourceErrors = result.results.reduce((total, item) => total + (item.sources || []).filter(source => source.status === 'failed').length, 0)
    const parts = [`${result.results.length} checks finished; ${failed} failed.`]
    if (sourceErrors > 0) parts.push(`${sourceErrors} source error${sourceErrors === 1 ? '' : 's'}.`)
    parts.push('Last known good data is retained after source errors.')
    checkMessage.value = parts.join(' ')
    toast.add({ title: failed || sourceErrors ? 'Checks finished with errors' : 'Checks complete', description: checkMessage.value, color: failed || sourceErrors ? 'warning' : 'success' })
    await load()
  } catch (cause) {
    checkMessage.value = cause instanceof ApiError ? cause.message : 'Manual checks could not be started.'
  } finally {
    checking.value = false
  }
}

function source(name: string) {
  return data.value?.sources.find(item => item.name === name)
}

onMounted(load)
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Integrations" description="Server-side source and analysis configuration status. Credential values are never returned to the browser.">
      <template #actions><UButton type="button" color="neutral" variant="soft" icon="i-heroicons-arrow-path" :loading="loading" @click="load">Refresh</UButton><UButton type="button" :loading="checking" @click="checkNow">Check now</UButton></template>
    </PageHeader>
    <ErrorAlert v-if="error" title="Integrations unavailable" :message="error" retry-label="Try again" @retry="load" />
    <div v-if="checkMessage" class="notice" role="status"><AppIcon name="integrations" :size="17" /><p>{{ checkMessage }}</p></div>
    <LoadingRows v-if="loading && !data" :rows="5" label="Loading integration status" />
    <template v-if="data">
      <section class="panel integration-list" aria-label="Source configuration">
        <article class="integration-row">
          <div class="section-heading"><span class="section-icon"><AppIcon name="products" :size="20" /></span><div><h2>GitHub releases</h2><p>Official REST API / pagination / drafts and prereleases / conditional requests</p></div><StateBadge kind="health" :value="source('github')?.state || 'not_configured'" /></div>
          <dl class="host-facts"><div class="host-fact"><dt>Server token</dt><dd>{{ data.github_token_configured ? 'Configured (hidden)' : 'Not set; public access' }}</dd></div><div class="host-fact"><dt>Environment</dt><dd class="mono">GITHUB_TOKEN</dd></div><div class="host-fact"><dt>Last success</dt><dd>{{ formatDate(source('github')?.last_success) }}</dd></div><div class="host-fact"><dt>Next run</dt><dd>{{ relativeTime(source('github')?.next_run) }}</dd></div></dl>
          <p class="field-hint">The token remains on the backend and is never embedded in the SPA, logs, or Mistral prompts.</p>
        </article>
        <article class="integration-row">
          <div class="section-heading"><span class="section-icon"><AppIcon name="shield" :size="20" /></span><div><h2>NVD CVE API 2.0</h2><p>CVSS vectors and references / CPE, PURL, explicit, and keyword matching</p></div><StateBadge kind="health" :value="source('nvd')?.state || 'not_configured'" /></div>
          <dl class="host-facts"><div class="host-fact"><dt>Server API key</dt><dd>{{ data.nvd_key_configured ? 'Configured (hidden)' : 'Not set; rate limited' }}</dd></div><div class="host-fact"><dt>Environment</dt><dd class="mono">NVD_API_KEY</dd></div><div class="host-fact"><dt>Last success</dt><dd>{{ formatDate(source('nvd')?.last_success) }}</dd></div><div class="host-fact"><dt>Next run</dt><dd>{{ relativeTime(source('nvd')?.next_run) }}</dd></div></dl>
          <p class="field-hint">Keyword-only matches stay low confidence and visible for review, never confirmed applicability.</p>
        </article>
        <article class="integration-row">
          <div class="section-heading"><span class="section-icon"><AppIcon name="shield" :size="20" /></span><div><h2>Debian Security Tracker</h2><p>Official JSON export / isolated parser / fixture-based schema-drift detection</p></div><StateBadge kind="health" :value="source('debian')?.state || 'not_configured'" /></div>
          <dl class="host-facts"><div class="host-fact"><dt>Credential</dt><dd>Not required</dd></div><div class="host-fact"><dt>Export</dt><dd class="mono">security-tracker.debian.org</dd></div><div class="host-fact"><dt>Last success</dt><dd>{{ formatDate(source('debian')?.last_success) }}</dd></div><div class="host-fact"><dt>Next run</dt><dd>{{ relativeTime(source('debian')?.next_run) }}</dd></div></dl>
          <p class="field-hint">Schema drift fails visibly without discarding last known good data. Repository versions are not fixed versions; fixed version “0” means no recorded fix.</p>
        </article>
        <article class="integration-row integration-ai">
          <div class="section-heading"><span class="section-icon"><AppIcon name="code" :size="20" /></span><div><h2>AI analysis</h2><p>Backend only / per-subscription opt-in / structured output validation / input-hash cache</p></div><span class="badge" :class="data.mistral_configured || data.openai_configured ? 'badge-ai' : 'badge-not_configured'">{{ data.mistral_configured || data.openai_configured ? 'Configured' : 'Analysis unavailable' }}</span></div>
          <dl class="host-facts"><div class="host-fact"><dt>Mistral (default)</dt><dd>{{ data.mistral_configured ? 'Configured (hidden)' : 'Not configured' }}</dd></div><div class="host-fact"><dt>Default model</dt><dd class="mono">{{ data.mistral_model }}</dd></div><div class="host-fact"><dt>OpenAI</dt><dd>{{ data.openai_configured ? 'Configured (hidden)' : 'Not configured' }}</dd></div><div class="host-fact"><dt>Environment</dt><dd class="mono">MISTRAL_API_KEY / OPENAI_API_KEY</dd></div></dl>
          <p class="field-hint">AI analysis is separate from deterministic severity. Model output cannot change applicability or workflow status. Each user picks their provider and model in Settings → Preferences; custom OpenAI-compatible endpoints use a per-user encrypted key. If unavailable, deterministic evidence remains visible.</p>
          <NuxtLink to="/settings/general" class="text-link">Choose AI provider and model</NuxtLink>
        </article>
      </section>

      <section class="panel" aria-labelledby="scheduler-title">
        <div class="section-heading"><span class="section-icon"><AppIcon name="history" :size="20" /></span><div><h2 id="scheduler-title">Background scheduler</h2><p>Per-source intervals, jitter, bounded retries, health state, and manual-check cooldowns</p></div><span class="badge" :class="data.scheduler_paused ? 'badge-disabled' : 'badge-healthy'">{{ data.scheduler_paused ? 'Disabled / paused' : 'Running' }}</span></div>
        <p>Scheduler pause and resume require administrator authorization through the custom scheduler route. Standard dashboard users receive status only. Manual checks never change decision statuses or install updates.</p>
        <div class="desktop-table table-wrap"><table class="data-table"><thead><tr><th>Source</th><th>State</th><th>Last success</th><th>Last attempt</th><th>Next run</th><th>Redacted error</th></tr></thead><tbody><tr v-for="item in data.sources" :key="item.name"><td><strong>{{ sourceLabel(item.name) }}</strong></td><td><StateBadge kind="health" :value="item.state" /></td><td>{{ formatDate(item.last_success) }}</td><td>{{ formatDate(item.last_attempt) }}</td><td>{{ item.next_run ? relativeTime(item.next_run) : 'Not scheduled' }}<span v-if="item.next_run" class="cell-sub">{{ formatDate(item.next_run) }}</span></td><td class="break-anywhere">{{ item.error || 'No error recorded' }}</td></tr></tbody></table></div>
        <div class="mobile-records"><article v-for="item in data.sources" :key="item.name" class="record-card"><div class="record-row"><strong>{{ sourceLabel(item.name) }}</strong><StateBadge kind="health" :value="item.state" /></div><div class="record-row"><span class="record-label">Last success</span><span class="record-value">{{ formatDate(item.last_success) }}</span></div><div class="record-row"><span class="record-label">Last attempt</span><span class="record-value">{{ formatDate(item.last_attempt) }}</span></div><div class="record-row"><span class="record-label">Next run</span><span class="record-value">{{ item.next_run ? relativeTime(item.next_run) : 'Not scheduled' }}</span></div><p class="field-hint break-anywhere">{{ item.error || 'No error recorded' }}</p></article></div>
        <p v-if="!data.sources.length" class="field-hint">No source checks have been recorded. Pending, stale, failed, disabled, and not-configured states are labeled in text, not conveyed by color alone.</p>
      </section>

      <section class="panel" aria-labelledby="runtime-title">
        <div class="section-heading"><span class="section-icon"><AppIcon name="integrations" :size="20" /></span><div><h2 id="runtime-title">Runtime security</h2><p>Single-origin application / encrypted notification secrets / restricted receivers</p></div></div>
        <dl class="host-facts"><div class="host-fact"><dt>External origin</dt><dd class="mono break-anywhere">{{ data.external_url || 'Derived from the current request' }}</dd></div><div class="host-fact"><dt>Secret encryption</dt><dd>{{ data.encryption_configured ? 'AES-256-GCM configured' : 'Unavailable' }}</dd></div><div class="host-fact"><dt>Private notification targets</dt><dd>{{ data.private_notification_targets ? 'Explicitly allowed by administrator' : 'Blocked by default' }}</dd></div><div class="host-fact"><dt>Cloud metadata endpoints</dt><dd>Always blocked</dd></div></dl>
        <p class="field-hint">Runtime configuration is supplied through flags or environment variables. See the repository README and .env.example; no credential values appear on this page.</p>
      </section>
    </template>
  </div>
</template>
