<script setup lang="ts">
import type { Delivery, Integrations, NotificationChannel } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { formatDate } from '~/utils/format'

useHead({ title: 'Notification channels · Update Radar' })
const toast = useToast()
const channels = ref<NotificationChannel[]>([])
const deliveries = ref<Delivery[]>([])
const integrations = ref<Integrations | null>(null)
const loading = ref(true)
const error = ref('')
const channelOpen = ref(false)
const editingId = ref('')
const saving = ref(false)
const formError = ref('')
const testingId = ref('')
const updatingId = ref('')
const deleteChannel = ref<NotificationChannel | null>(null)
const deleting = ref(false)
const channelActionPending = computed(() => Boolean(updatingId.value || testingId.value))

interface ChannelForm {
  name: string
  type: 'ntfy' | 'gotify'
  server_url: string
  destination: string
  secret: string
  remove_secret: boolean
  priority: number
  tags: string
  markdown: boolean
  enabled: boolean
  event_policies: { release: boolean; security: boolean; digest: boolean }
}

function blankForm(): ChannelForm {
  return { name: '', type: 'ntfy', server_url: '', destination: '', secret: '', remove_secret: false, priority: 0, tags: '', markdown: false, enabled: false, event_policies: { release: true, security: true, digest: false } }
}

const form = ref<ChannelForm>(blankForm())
const channelName = (id: string) => channels.value.find(channel => channel.id === id)?.name || 'Deleted channel'

async function load() {
  loading.value = true
  error.value = ''
  try {
    const result = await apiFetch<{ channels: NotificationChannel[]; deliveries: Delivery[] }>('/api/v1/notifications')
    channels.value = result.channels
    deliveries.value = result.deliveries.sort((a, b) => b.timestamp.localeCompare(a.timestamp))
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'Notification settings could not be loaded.'
  } finally {
    loading.value = false
  }
}

async function loadIntegrations() {
  try {
    integrations.value = await apiFetch<Integrations>('/api/v1/integrations')
  } catch {
    integrations.value = null
  }
}

function openCreate() {
  editingId.value = ''
  form.value = blankForm()
  formError.value = ''
  channelOpen.value = true
}

function openEdit(channel: NotificationChannel) {
  editingId.value = channel.id
  form.value = { name: channel.name, type: channel.type, server_url: channel.server_url, destination: channel.destination, secret: '', remove_secret: false, priority: channel.priority, tags: channel.tags, markdown: channel.markdown, enabled: channel.enabled, event_policies: { release: channel.event_policies.release ?? true, security: channel.event_policies.security ?? true, digest: channel.event_policies.digest ?? false } }
  formError.value = ''
  channelOpen.value = true
}

async function saveChannel() {
  if (saving.value) return
  formError.value = ''
  if (!form.value.name.trim() || !form.value.server_url.trim()) {
    formError.value = 'Channel name and server URL are required.'
    return
  }
  if (form.value.type === 'ntfy' && !form.value.destination.trim()) {
    formError.value = 'An Ntfy topic is required.'
    return
  }
  if (form.value.type === 'gotify' && !editingId.value && !form.value.secret) {
    formError.value = 'A Gotify application token is required.'
    return
  }
  saving.value = true
  try {
    const body = { ...form.value, destination: form.value.type === 'ntfy' ? form.value.destination : '' }
    await apiFetch(editingId.value ? `/api/v1/notifications/channels/${editingId.value}` : '/api/v1/notifications/channels', { method: editingId.value ? 'PATCH' : 'POST', body })
    channelOpen.value = false
    form.value.secret = ''
    toast.add({ title: editingId.value ? 'Channel updated' : 'Channel created', description: 'Secrets remain write-only and are never returned by the API.', color: 'success' })
    await load()
  } catch (cause) {
    formError.value = cause instanceof ApiError ? cause.message : 'The notification channel could not be saved.'
  } finally {
    saving.value = false
  }
}

async function setEnabled(channel: NotificationChannel, event: Event) {
  if (updatingId.value || testingId.value) return
  const enabled = (event.target as HTMLInputElement).checked
  updatingId.value = channel.id
  error.value = ''
  try {
    await apiFetch(`/api/v1/notifications/channels/${channel.id}`, { method: 'PATCH', body: { name: channel.name, type: channel.type, server_url: channel.server_url, destination: channel.destination, priority: channel.priority, tags: channel.tags, markdown: channel.markdown, enabled, event_policies: channel.event_policies } })
    await load()
    toast.add({ title: enabled ? 'Channel enabled' : 'Channel disabled', description: channel.name, color: 'success' })
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The channel could not be changed.'
    await load()
  } finally {
    updatingId.value = ''
  }
}

async function testChannel(channel: NotificationChannel) {
  if (testingId.value || updatingId.value) return
  testingId.value = channel.id
  error.value = ''
  try {
    const result = await apiFetch<{ delivery: Delivery }>(`/api/v1/notifications/channels/${channel.id}/test`, { method: 'POST', body: {} })
    if (result.delivery.status === 'delivered') toast.add({ title: 'Test delivered', description: `${channel.name} returned HTTP ${result.delivery.response_code}.`, color: 'success' })
    else error.value = `${channel.name}: ${result.delivery.redacted_error || `Test failed with HTTP ${result.delivery.response_code}`}`
    await load()
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The notification test could not be completed.'
  } finally {
    testingId.value = ''
  }
}

async function confirmDelete() {
  if (deleting.value || !deleteChannel.value) return
  deleting.value = true
  try {
    await apiFetch(`/api/v1/notifications/channels/${deleteChannel.value.id}`, { method: 'DELETE' })
    toast.add({ title: 'Channel deleted', description: 'Its encrypted secret reference was removed.', color: 'success' })
    deleteChannel.value = null
    await load()
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'The channel could not be deleted.'
    deleteChannel.value = null
  } finally {
    deleting.value = false
  }
}

watch(channelOpen, open => { if (!open) form.value.secret = '' })
onMounted(() => { load(); loadIntegrations() })
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Notification channels" description="Deliver new release, security, and optional digest events through Ntfy or Gotify. Tests and failures are recorded with secrets redacted.">
      <template #actions><UButton type="button" color="neutral" variant="soft" icon="i-heroicons-arrow-path" :loading="loading" @click="load">Refresh</UButton><UButton type="button" icon="i-heroicons-plus" @click="openCreate">Add channel</UButton></template>
    </PageHeader>
    <div class="notice"><AppIcon name="shield" :size="18" /><div><strong>Write-only secrets, protected destinations</strong><p>Tokens are encrypted with AES-256-GCM and never returned by list or detail APIs. Cloud metadata endpoints are blocked. Private and loopback receivers require the explicit administrator setting; this server currently reports <strong>{{ integrations?.private_notification_targets ? 'private targets allowed' : 'private targets blocked' }}</strong>.</p></div></div>
    <ErrorAlert v-if="error" title="Notification action needs attention" :message="error" retry-label="Reload channels" @retry="load" />
    <section aria-labelledby="channels-title">
      <div class="section-heading"><div><h2 id="channels-title">Your channels</h2><p>Subscription and channel event policies must both allow an event.</p></div><span class="badge badge-neutral">{{ channels.length }} channel{{ channels.length === 1 ? '' : 's' }}</span></div>
      <LoadingRows v-if="loading" :rows="3" label="Loading notification channels" />
      <EmptyState v-else-if="!channels.length" title="No notification channels" description="Add an Ntfy topic or Gotify application, then send a test before relying on notifications." icon="bell"><UButton type="button" @click="openCreate">Add your first channel</UButton></EmptyState>
      <div v-else class="stack">
        <article v-for="channel in channels" :key="channel.id" class="panel channel-card">
          <div class="channel-row">
            <span class="section-icon"><AppIcon name="bell" :size="19" /></span>
            <div><div class="inline"><h3>{{ channel.name }}</h3><span class="badge badge-neutral">{{ channel.type === 'ntfy' ? 'Ntfy' : 'Gotify' }}</span><span class="badge" :class="channel.enabled ? 'badge-healthy' : 'badge-disabled'">{{ channel.enabled ? 'Enabled' : 'Disabled' }}</span></div><p class="mono break-anywhere">{{ channel.server_url }}<template v-if="channel.destination"> / {{ channel.destination }}</template></p><p>Priority {{ channel.priority }} · Secret {{ channel.secret_configured ? 'configured (write-only)' : 'not configured' }}<template v-if="channel.tags"> · Tags {{ channel.tags }}</template><template v-if="channel.markdown"> · Markdown</template></p></div>
            <label class="check-row"><input type="checkbox" :checked="channel.enabled" :disabled="channelActionPending" @change="setEnabled(channel, $event)"><span>Enabled</span></label>
          </div>
          <div class="inline channel-policies" aria-label="Event policies"><span class="record-label">Events:</span><span class="badge" :class="channel.event_policies.release ? 'badge-healthy' : 'badge-neutral'">Releases {{ channel.event_policies.release ? 'on' : 'off' }}</span><span class="badge" :class="channel.event_policies.security ? 'badge-healthy' : 'badge-neutral'">Security {{ channel.event_policies.security ? 'on' : 'off' }}</span><span class="badge" :class="channel.event_policies.digest ? 'badge-healthy' : 'badge-neutral'">Digest {{ channel.event_policies.digest ? 'on' : 'off' }}</span></div>
          <div class="inline"><UButton type="button" size="sm" variant="soft" :loading="testingId === channel.id" :disabled="channelActionPending" @click="testChannel(channel)">Send test</UButton><UButton type="button" size="sm" color="neutral" variant="ghost" :disabled="channelActionPending" @click="openEdit(channel)">Edit</UButton><UButton type="button" size="sm" color="error" variant="ghost" :disabled="channelActionPending" @click="() => { deleteChannel = channel }">Delete</UButton></div>
        </article>
      </div>
    </section>

    <section aria-labelledby="deliveries-title">
      <div class="section-heading"><div><h2 id="deliveries-title">Redacted delivery log</h2><p>Latest 100 events per channel. Response bodies, tokens, and credentialed URLs are not displayed.</p></div></div>
      <LoadingRows v-if="loading" :rows="4" label="Loading delivery log" />
      <EmptyState v-else-if="!deliveries.length" title="No deliveries yet" description="Send a test or wait for a new subscribed release or security event." icon="bell" />
      <template v-else>
        <div class="panel desktop-table table-wrap"><table class="data-table"><thead><tr><th>Time</th><th>Channel</th><th>Event</th><th>Status</th><th>Response</th><th>Redacted detail</th></tr></thead><tbody><tr v-for="delivery in deliveries" :key="delivery.id"><td>{{ formatDate(delivery.timestamp) }}</td><td>{{ channelName(delivery.channel_id) }}</td><td><span class="badge badge-neutral">{{ delivery.event_type }}</span><NuxtLink v-if="delivery.update_id" :to="`/updates/${delivery.update_id}`" class="cell-sub text-link">Open update</NuxtLink></td><td><StateBadge kind="health" :value="delivery.status" /></td><td class="mono">{{ delivery.response_code || 'No response' }}</td><td class="break-anywhere">{{ delivery.redacted_error || 'No error recorded' }}</td></tr></tbody></table></div>
        <div class="mobile-records"><article v-for="delivery in deliveries" :key="delivery.id" class="record-card"><div class="record-row"><strong>{{ channelName(delivery.channel_id) }}</strong><StateBadge kind="health" :value="delivery.status" /></div><div class="record-row"><span class="record-label">Event</span><span class="record-value">{{ delivery.event_type }}</span></div><div class="record-row"><span class="record-label">Time</span><span class="record-value">{{ formatDate(delivery.timestamp) }}</span></div><div class="record-row"><span class="record-label">Response</span><span class="record-value mono">{{ delivery.response_code || 'No response' }}</span></div><p class="field-hint break-anywhere">{{ delivery.redacted_error || 'No error recorded' }}</p><NuxtLink v-if="delivery.update_id" :to="`/updates/${delivery.update_id}`" class="text-link">Open related update</NuxtLink></article></div>
      </template>
    </section>

    <UModal v-model:open="channelOpen" :close="false" :ui="{ content: 'max-w-3xl overflow-y-auto' }">
      <template #content>
        <form class="panel modal-panel" @submit.prevent="saveChannel">
          <div class="spread"><div><h2>{{ editingId ? 'Edit notification channel' : 'Add notification channel' }}</h2><p>Validate the receiver and send a test after saving.</p></div><button type="button" class="icon-button" aria-label="Close channel form" :disabled="saving" @click="channelOpen = false"><AppIcon name="x" :size="18" /></button></div>
          <div class="form-grid">
            <div class="field"><label for="channel-name">Name *</label><input id="channel-name" v-model="form.name" maxlength="120" required></div>
            <div class="field"><label for="channel-type">Type</label><select id="channel-type" v-model="form.type" class="input"><option value="ntfy">Ntfy</option><option value="gotify">Gotify</option></select></div>
            <div class="field form-grid-full"><label for="channel-url">Server URL *</label><input id="channel-url" v-model="form.server_url" type="url" required placeholder="https://notifications.example.com"><p class="field-hint">HTTP(S) only, without embedded credentials. DNS and every connection are checked for blocked addresses.</p></div>
            <div v-if="form.type === 'ntfy'" class="field form-grid-full"><label for="channel-destination">Ntfy topic *</label><input id="channel-destination" v-model="form.destination" maxlength="1000" required></div>
            <div class="field form-grid-full"><label for="channel-secret">{{ form.type === 'ntfy' ? 'Ntfy token (optional)' : 'Gotify application token *' }}</label><input id="channel-secret" v-model="form.secret" type="password" autocomplete="off" :placeholder="editingId && form.secret === '' ? 'Leave blank to keep the existing secret' : 'Write-only secret'"><p class="field-hint">{{ editingId ? 'Leave blank to preserve the current encrypted secret. It cannot be read back.' : 'The secret is encrypted before storage and is never returned to this form.' }}</p></div>
            <div v-if="editingId && form.type === 'ntfy' && integrations" class="field form-grid-full"><label class="check-row"><input v-model="form.remove_secret" type="checkbox"><span>Remove the stored Ntfy token<small>Gotify application tokens cannot be removed.</small></span></label></div>
            <div class="field"><label for="channel-priority">Priority (0–10)</label><input id="channel-priority" v-model.number="form.priority" type="number" min="0" max="10" required></div>
            <div v-if="form.type === 'ntfy'" class="field"><label for="channel-tags">Tags</label><input id="channel-tags" v-model="form.tags" maxlength="500" placeholder="warning,server"></div>
            <div v-if="form.type === 'gotify'" class="field form-grid-full"><label class="check-row"><input v-model="form.markdown" type="checkbox"><span>Send Gotify messages as Markdown</span></label></div>
            <fieldset class="form-grid-full policy-fieldset"><legend>Event policies</legend><div class="policy-grid"><label class="check-row"><input v-model="form.event_policies.release" type="checkbox"><span>New releases</span></label><label class="check-row"><input v-model="form.event_policies.security" type="checkbox"><span>Security findings</span></label><label class="check-row"><input v-model="form.event_policies.digest" type="checkbox"><span>Optional digest</span></label></div></fieldset>
            <div class="field form-grid-full"><label class="check-row"><input v-model="form.enabled" type="checkbox"><span>Enable this channel<small>Disabled channels do not receive event notifications. Send test explicitly tests the receiver.</small></span></label></div>
          </div>
          <p v-if="formError" class="field-error" role="alert">{{ formError }}</p>
          <div class="inline modal-actions"><UButton type="submit" :loading="saving">{{ editingId ? 'Save channel' : 'Create channel' }}</UButton><UButton type="button" color="neutral" variant="ghost" :disabled="saving" @click="() => { channelOpen = false }">Cancel</UButton></div>
        </form>
      </template>
    </UModal>

    <UModal :open="deleteChannel !== null" :close="false" @update:open="value => { if (!value && !deleting) deleteChannel = null }">
      <template #content>
        <div v-if="deleteChannel" class="panel modal-panel modal-small"><span class="empty-state-icon"><AppIcon name="alert" :size="22" /></span><h2>Delete {{ deleteChannel.name }}?</h2><p>The channel and its encrypted secret reference will be removed. Previous redacted delivery records may be removed with the channel.</p><div class="inline modal-actions"><UButton type="button" color="error" :loading="deleting" @click="confirmDelete">Delete channel</UButton><UButton type="button" color="neutral" variant="ghost" :disabled="deleting" @click="() => { deleteChannel = null }">Cancel</UButton></div></div>
      </template>
    </UModal>
  </div>
</template>
