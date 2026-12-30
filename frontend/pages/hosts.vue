<script setup lang="ts">
import type { HostsResponse } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { formatDate, shortHash } from '~/utils/format'

useHead({ title: 'Host snapshots · Update Radar' })
const auth = useAuth()
const data = ref<HostsResponse>({ hosts: [], imports: [], external_url: '' })
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    data.value = await apiFetch<HostsResponse>('/api/v1/hosts')
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'Manual server snapshots could not be loaded.'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Host snapshots" description="User-provided inventory snapshots only. Report generation and import times are shown; online status and live host health are never inferred.">
      <template #actions><UButton type="button" color="neutral" variant="soft" icon="i-heroicons-arrow-path" :loading="loading" @click="load">Refresh</UButton><a href="#import-inventory" class="button button-primary"><AppIcon name="upload" :size="15" /> Import JSON</a></template>
    </PageHeader>
    <ErrorAlert v-if="error" title="Snapshots unavailable" :message="error" retry-label="Try again" @retry="load" />
    <section class="step-row" aria-label="Manual inventory workflow">
      <div class="step"><div class="step-title"><span class="step-number">01</span> Download and run offline</div><p>Run the Bash script manually on a host. It uses local package managers and makes no network connection.</p></div>
      <div class="step"><div class="step-title"><span class="step-number">02</span> Review the JSON file</div><p>Select the file yourself. Preview validates content and shows matches without writing anything.</p></div>
      <div class="step"><div class="step-title"><span class="step-number">03</span> Confirm the snapshot</div><p>Choose a new or owned snapshot and explicitly select high-confidence product subscriptions.</p></div>
    </section>
    <ScriptDownload v-if="!loading && data.external_url" :external-url="data.external_url" />
    <ImportPanel @confirmed="load" />

    <section aria-labelledby="snapshots-title">
      <div class="section-heading"><div><h2 id="snapshots-title">Imported snapshots</h2><p>Manual import / package matching and applicability / no live telemetry</p></div><span class="badge badge-neutral">{{ data.hosts.length }} snapshot{{ data.hosts.length === 1 ? '' : 's' }}</span></div>
      <LoadingRows v-if="loading" :rows="3" label="Loading manual server snapshots" />
      <EmptyState v-else-if="!data.hosts.length" title="No host snapshots" description="Download the offline script, run it manually, and import the resulting JSON report here." icon="host"><a href="#import-inventory" class="button button-primary">Import your first report</a></EmptyState>
      <template v-else>
        <div class="panel desktop-table table-wrap">
          <table class="data-table"><thead><tr><th>Snapshot</th><th>OS / architecture</th><th>Packages</th><th>Matches</th><th>Report generated</th><th>Last import</th><th>Content hash</th></tr></thead><tbody>
            <tr v-for="host in data.hosts" :key="host.id"><td><strong>{{ host.display_name }}</strong><span class="cell-sub mono">{{ host.hostname }}</span><span class="cell-sub"><span class="badge badge-neutral">Manual import</span></span></td><td>{{ host.os }}<span class="cell-sub mono">{{ host.architecture }} / {{ host.script_version }}</span></td><td class="mono">{{ host.package_count }}<span v-if="host.affected_count" class="cell-sub error-text">{{ host.affected_count }} affected</span></td><td><span class="mono">{{ host.matched_count }}</span> matched<span class="cell-sub mono">{{ host.unmatched_count }} unmatched</span></td><td>{{ formatDate(host.report_generated) }}</td><td>{{ formatDate(host.last_import) }}</td><td class="mono" :title="host.source_content_hash">{{ shortHash(host.source_content_hash) }}</td></tr>
          </tbody></table>
        </div>
        <div class="mobile-records"><article v-for="host in data.hosts" :key="host.id" class="record-card"><div class="record-row"><div><h3>{{ host.display_name }}</h3><p class="mono">{{ host.hostname }}</p></div><span class="badge badge-neutral">Manual import</span></div><dl class="host-facts"><div class="host-fact"><dt>OS / architecture</dt><dd>{{ host.os }} / {{ host.architecture }}</dd></div><div class="host-fact"><dt>Packages</dt><dd>{{ host.package_count }}</dd></div><div class="host-fact"><dt>Matched / unmatched</dt><dd>{{ host.matched_count }} / {{ host.unmatched_count }}</dd></div><div class="host-fact"><dt>Affected packages</dt><dd>{{ host.affected_count }}</dd></div><div class="host-fact"><dt>Report generated</dt><dd>{{ formatDate(host.report_generated) }}</dd></div><div class="host-fact"><dt>Imported</dt><dd>{{ formatDate(host.last_import) }}</dd></div></dl><p class="mono break-anywhere">SHA-256 {{ host.source_content_hash }}</p></article></div>
      </template>
    </section>

    <section aria-labelledby="history-title">
      <div class="section-heading"><div><h2 id="history-title">Import history</h2><p>Filename, content hash, importing user, confirmation event, status, and redacted errors</p></div></div>
      <LoadingRows v-if="loading" :rows="3" label="Loading import history" />
      <EmptyState v-else-if="!data.imports.length" title="No import attempts" description="Preview and confirmation events will appear here. Invalid and duplicate attempts do not create snapshots." icon="history" />
      <template v-else>
        <div class="panel desktop-table table-wrap"><table class="data-table"><thead><tr><th>File</th><th>Status</th><th>Matches</th><th>Importing user / confirmation</th><th>Report generated</th><th>Recorded</th><th>Content hash</th></tr></thead><tbody><tr v-for="item in data.imports" :key="item.id"><td><strong class="break-anywhere">{{ item.original_filename }}</strong><span v-if="item.redacted_error" class="cell-sub error-text">{{ item.redacted_error }}</span></td><td><StateBadge kind="import" :value="item.status" /></td><td class="mono">{{ item.match_summary.high || 0 }} high / {{ item.match_summary.medium || 0 }} medium<br>{{ item.match_summary.unmatched || 0 }} unmatched</td><td>{{ auth.user.value?.email || 'You' }}<span class="cell-sub">Confirmed {{ formatDate(item.confirmation_event) }}</span></td><td>{{ formatDate(item.report_generated) }}</td><td>{{ formatDate(item.created) }}</td><td class="mono" :title="item.content_hash">{{ shortHash(item.content_hash) }}</td></tr></tbody></table></div>
        <div class="mobile-records"><article v-for="item in data.imports" :key="item.id" class="record-card"><div class="record-row"><strong class="break-anywhere">{{ item.original_filename }}</strong><StateBadge kind="import" :value="item.status" /></div><p v-if="item.redacted_error" class="field-error">{{ item.redacted_error }}</p><dl class="host-facts"><div class="host-fact"><dt>Importing user</dt><dd>{{ auth.user.value?.email || 'You' }}</dd></div><div class="host-fact"><dt>Confirmed</dt><dd>{{ formatDate(item.confirmation_event) }}</dd></div><div class="host-fact"><dt>Report generated</dt><dd>{{ formatDate(item.report_generated) }}</dd></div><div class="host-fact"><dt>Recorded</dt><dd>{{ formatDate(item.created) }}</dd></div></dl><p class="mono break-anywhere">SHA-256 {{ item.content_hash }}</p></article></div>
      </template>
    </section>
  </div>
</template>
