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
      <div><h2 id="script-title">Offline inventory script</h2><p>Run it on your host to generate a JSON report, then upload the report here.</p></div>
    </div>
    <div class="script-features">
      <span class="badge badge-neutral">dpkg</span><span class="badge badge-neutral">RPM</span><span class="badge badge-neutral">pacman</span><span class="badge badge-neutral">Snap</span><span class="badge badge-neutral">Flatpak</span>
    </div>
    <p>The script reads local package data only, writes the report with <span class="mono">0600</span> permissions, and never makes a network connection. It has no server, token, timer, or remediation capability.</p>
    <div class="inline">
      <a :href="scriptPath" download="update-radar-inventory.sh" class="button button-primary"><AppIcon name="download" :size="16" /> Download Bash script</a>
      <NuxtLink to="/hosts#import-inventory" class="button button-secondary">Import JSON report</NuxtLink>
    </div>
    <div class="command-block">
      <div class="spread"><h3>Copy download and local run commands</h3><UButton v-if="command" type="button" size="xs" color="neutral" variant="soft" :loading="copying" :disabled="copying" @click="copyCommand">{{ copying ? 'Copying…' : copied ? 'Copied' : 'Copy commands' }}</UButton></div>
      <pre v-if="command"><code>{{ command }}</code></pre>
      <p v-else class="field-error">Set the server’s external URL to a valid HTTP(S) origin to generate the copyable command. The browser download above always uses this same origin.</p>
      <p v-if="copyError" class="field-error" role="alert">{{ copyError }}</p>
      <p class="field-hint">No sign-in needed to download the script. The script itself makes no network connections — curl is used only for this one-time download.</p>
    </div>
  </section>
</template>
