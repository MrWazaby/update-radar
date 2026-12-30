<script setup lang="ts">
import { inventoryCurlCommand } from '~/utils/script'

const props = defineProps<{ externalUrl: string }>()
const copied = ref(false)
const copying = ref(false)
const copyError = ref('')
const scriptPath = '/api/v1/scripts/update-radar-inventory.sh'

const command = computed(() => {
  try {
    return inventoryCurlCommand(props.externalUrl)
  } catch {
    return ''
  }
})

async function copyCommand() {
  if (copying.value || !command.value) return
  copied.value = false
  copyError.value = ''
  copying.value = true
  try {
    await navigator.clipboard.writeText(command.value)
    copied.value = true
  } catch {
    copyError.value = 'Clipboard access is unavailable. Select the command text and copy it manually.'
  } finally {
    copying.value = false
  }
}
</script>

<template>
  <section class="panel script-panel" aria-labelledby="script-title">
    <div class="section-heading">
      <span class="section-icon"><AppIcon name="terminal" :size="20" /></span>
      <div><h2 id="script-title">Manual Bash inventory script</h2><p>Run once, offline, without root. Transfer the JSON yourself through the import picker.</p></div>
    </div>
    <div class="script-features">
      <span class="badge badge-neutral">dpkg</span><span class="badge badge-neutral">RPM</span><span class="badge badge-neutral">pacman</span><span class="badge badge-neutral">Snap</span><span class="badge badge-neutral">Flatpak</span>
    </div>
    <p>The script reads only local package-manager data, writes mode <span class="mono">0600</span> JSON, and refuses to overwrite unless <span class="mono">--force</span> is explicit. It contains no server, token, enrollment, timer, daemon, callback, or remediation option.</p>
    <div class="inline">
      <a :href="scriptPath" download="update-radar-inventory.sh" class="button button-primary"><AppIcon name="download" :size="16" /> Download Bash script</a>
      <NuxtLink to="/hosts#import-inventory" class="button button-secondary">Import JSON report</NuxtLink>
    </div>
    <div class="command-block">
      <div class="spread"><h3>Copy download and local run commands</h3><UButton v-if="command" type="button" size="xs" color="neutral" variant="soft" :loading="copying" @click="copyCommand">{{ copied ? 'Copied' : 'Copy commands' }}</UButton></div>
      <pre v-if="command"><code>{{ command }}</code></pre>
      <p v-else class="field-error">Set the server’s external URL to a valid HTTP(S) origin to generate the copyable command. The browser download above always uses this same origin.</p>
      <p v-if="copyError" class="field-error" role="alert">{{ copyError }}</p>
      <p class="field-hint">No sign-in or token is required to download the script. <span class="mono">UPDATE_RADAR_URL</span> uses the configured external origin. Curl is used only for this user-mediated download; the inventory script itself makes no network connections.</p>
    </div>
  </section>
</template>
