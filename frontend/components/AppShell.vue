<script setup lang="ts">
import { apiFetch } from '~/composables/useApi'

const route = useRoute()
const auth = useAuth()
const mobileOpen = ref(false)
const loggingOut = ref(false)
const meta = ref<{ version: string; repository: string }>({ version: '', repository: 'https://github.com/MrWazaby/update-radar' })

const navigation = [
  { label: 'Triage queue', to: '/', icon: 'radar', exact: true },
  { label: 'All updates', to: '/updates', icon: 'queue', exact: false },
  { label: 'Products', to: '/products', icon: 'products', exact: false },
  { label: 'Host snapshots', to: '/hosts', icon: 'host', exact: false },
  { label: 'Preferences', to: '/settings/general', icon: 'settings', exact: false },
  { label: 'Notifications', to: '/settings/notifications', icon: 'bell', exact: false },
  { label: 'Integrations', to: '/settings/integrations', icon: 'integrations', exact: false }
]

function active(item: { to: string; exact: boolean }) {
  return item.exact ? route.path === item.to : route.path.startsWith(item.to)
}

watch(() => route.fullPath, () => { mobileOpen.value = false })

async function signOut() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await auth.logout()
  } finally {
    loggingOut.value = false
  }
}

onMounted(async () => {
  try {
    meta.value = await apiFetch<{ version: string; repository: string }>('/api/v1/meta')
  } catch {
    meta.value = { version: '', repository: 'https://github.com/MrWazaby/update-radar' }
  }
})
</script>

<template>
  <div>
    <a class="skip-link" href="#main-content">Skip to content</a>
    <header class="app-header">
      <div class="app-header-group">
        <button type="button" class="icon-button mobile-only" aria-label="Open navigation" :aria-expanded="mobileOpen" @click="mobileOpen = true">
          <AppIcon name="menu" :size="19" />
        </button>
        <NuxtLink to="/" class="brand" aria-label="Update Radar dashboard">
          <span class="brand-mark"><AppIcon name="radar" :size="22" /></span>
          <span class="brand-text">
            <span class="brand-name">Update Radar</span>
            <span class="brand-sub">Maintenance console</span>
          </span>
        </NuxtLink>
      </div>
      <div class="app-header-group">
        <span class="brand-sub desktop-only">UTC storage · manual server snapshots</span>
        <span class="brand-sub desktop-only break-anywhere">{{ auth.user.value?.email }}</span>
        <button type="button" class="icon-button" :aria-label="loggingOut ? 'Signing out' : 'Sign out'" :title="loggingOut ? 'Signing out' : 'Sign out'" :disabled="loggingOut" :aria-busy="loggingOut" @click="signOut">
          <UIcon v-if="loggingOut" name="i-heroicons-arrow-path" class="animate-spin" style="width: 18px; height: 18px" aria-hidden="true" />
          <AppIcon v-else name="logout" :size="18" />
        </button>
      </div>
    </header>
    <div class="app-body">
      <aside class="app-sidebar">
        <nav class="nav-list" aria-label="Primary navigation">
          <NuxtLink v-for="item in navigation" :key="item.to" :to="item.to" class="nav-link" :aria-current="active(item) ? 'page' : undefined" :title="item.label">
            <AppIcon :name="item.icon" :size="18" />
            <span class="nav-label">{{ item.label }}</span>
          </NuxtLink>
        </nav>
        <div class="nav-footer">
          <strong>Manual server snapshots only</strong>
          No host agents, live telemetry, or automatic remediation.
          <div class="nav-meta">
            <span v-if="meta.version" class="mono">v{{ meta.version }}</span>
            <a :href="meta.repository" target="_blank" rel="noopener noreferrer nofollow">GitHub <AppIcon name="external" :size="11" /></a>
          </div>
        </div>
      </aside>
      <main id="main-content" class="app-main" tabindex="-1">
        <slot />
      </main>
    </div>
    <USlideover v-model:open="mobileOpen" side="left" :close="false" :ui="{ content: 'max-w-xs divide-y-0 bg-[var(--sidebar)] text-[var(--sidebar-ink)] shadow-none ring-0' }">
      <template #content>
        <div class="panel" style="min-height: 100%; border: 0; border-radius: 0; background: var(--sidebar); color: var(--sidebar-ink)">
          <div class="spread" style="margin-bottom: 24px">
            <span class="brand">
              <span class="brand-mark"><AppIcon name="radar" :size="21" /></span>
              <span class="brand-name">Update Radar</span>
            </span>
            <button type="button" class="icon-button" aria-label="Close navigation" @click="mobileOpen = false">
              <AppIcon name="x" :size="18" />
            </button>
          </div>
          <nav class="nav-list" aria-label="Mobile navigation">
            <NuxtLink v-for="item in navigation" :key="item.to" :to="item.to" class="nav-link" :aria-current="active(item) ? 'page' : undefined">
              <AppIcon :name="item.icon" :size="18" />
              <span>{{ item.label }}</span>
            </NuxtLink>
          </nav>
          <div class="nav-footer">
            <strong>Manual server snapshots only</strong>
            No host agents, live telemetry, or automatic remediation.
            <div class="nav-meta">
              <span v-if="meta.version" class="mono">v{{ meta.version }}</span>
              <a :href="meta.repository" target="_blank" rel="noopener noreferrer nofollow">GitHub <AppIcon name="external" :size="11" /></a>
            </div>
          </div>
        </div>
      </template>
    </USlideover>
  </div>
</template>
