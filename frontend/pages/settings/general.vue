<script setup lang="ts">
import { apiFetch, ApiError } from '~/composables/useApi'

useHead({ title: 'Preferences · Update Radar' })
const toast = useToast()
const auth = useAuth()
const colorMode = useColorMode()

const themeOptions = [
  { value: 'light', label: 'Light', description: 'Bright canvas with dark text.' },
  { value: 'dark', label: 'Dark', description: 'Dim canvas with light text.' },
  { value: 'system', label: 'System', description: 'Follow the operating system preference.' }
] as const

const theme = computed({
  get: () => colorMode.preference,
  set: (value: string) => { colorMode.preference = value }
})

interface AIProvider {
  id: string
  name: string
  default_model: string
  models: string[]
  configured: boolean
}
interface AIPreferences {
  ai_provider: string
  ai_model: string
  ai_base_url: string
  ai_api_key_configured: boolean
  providers: AIProvider[]
  server_default_model: string
  server_provider_configured: boolean
}

const aiPrefs = ref<AIPreferences | null>(null)
const aiProvider = ref('')
const aiModel = ref('')
const aiBaseURL = ref('')
const aiAPIKey = ref('')
const aiSaving = ref(false)
const aiError = ref('')
const aiLoading = ref(true)

const selectedProvider = computed(() => {
  return aiPrefs.value?.providers.find(p => p.id === aiProvider.value)
})

const modelOptions = computed(() => {
  const provider = selectedProvider.value
  if (!provider) return []
  if (provider.id === 'custom') return []
  return provider.models
})

async function loadAIPrefs() {
  aiLoading.value = true
  aiError.value = ''
  try {
    const result = await apiFetch<AIPreferences>('/api/v1/preferences')
    aiPrefs.value = result
    aiProvider.value = result.ai_provider || 'mistral'
    aiModel.value = result.ai_model || ''
    aiBaseURL.value = result.ai_base_url || ''
    aiAPIKey.value = ''
  } catch (cause) {
    aiError.value = cause instanceof ApiError ? cause.message : 'AI preferences could not be loaded.'
  } finally {
    aiLoading.value = false
  }
}

async function saveAIPrefs() {
  if (aiSaving.value) return
  aiSaving.value = true
  aiError.value = ''
  try {
    await apiFetch('/api/v1/preferences', {
      method: 'PUT',
      body: { ai_provider: aiProvider.value, ai_model: aiModel.value, ai_base_url: aiBaseURL.value, ai_api_key: aiAPIKey.value }
    })
    aiAPIKey.value = ''
    toast.add({ title: 'AI preferences saved', description: 'Your provider and model will be used for future analyses.', color: 'success' })
    await loadAIPrefs()
  } catch (cause) {
    aiError.value = cause instanceof ApiError ? cause.message : 'AI preferences could not be saved.'
  } finally {
    aiSaving.value = false
  }
}

function onProviderChange() {
  const provider = selectedProvider.value
  if (provider && provider.id !== 'custom') {
    aiModel.value = provider.default_model
    aiBaseURL.value = ''
  }
}

const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const passwordError = ref('')
const passwordSaving = ref(false)

async function changePassword() {
  if (passwordSaving.value) return
  passwordError.value = ''
  if (newPassword.value.length < 12) {
    passwordError.value = 'The new password must contain at least 12 characters.'
    return
  }
  if (newPassword.value !== confirmPassword.value) {
    passwordError.value = 'Password confirmation does not match.'
    return
  }
  passwordSaving.value = true
  try {
    await apiFetch('/api/v1/auth/password', {
      method: 'POST',
      body: { current_password: currentPassword.value, password: newPassword.value, password_confirm: confirmPassword.value }
    })
    currentPassword.value = ''
    newPassword.value = ''
    confirmPassword.value = ''
    toast.add({ title: 'Password updated', description: 'Your new password is active immediately.', color: 'success' })
  } catch (cause) {
    passwordError.value = cause instanceof ApiError ? cause.message : 'The password could not be changed.'
  } finally {
    passwordSaving.value = false
  }
}

onMounted(loadAIPrefs)
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Preferences" description="Your account, appearance, AI provider, and password settings." />
    <div class="settings-grid">
      <section class="panel" aria-labelledby="profile-title">
        <div class="section-heading"><span class="section-icon"><AppIcon name="host" :size="20" /></span><div><h2 id="profile-title">Profile</h2><p>Your account details.</p></div></div>
        <dl class="host-facts">
          <div class="host-fact"><dt>Email</dt><dd class="break-anywhere">{{ auth.user.value?.email }}</dd></div>
          <div class="host-fact"><dt>Name</dt><dd class="break-anywhere">{{ auth.user.value?.name || 'Not set' }}</dd></div>
        </dl>
        <p class="field-hint">To change your email or name, contact your server administrator.</p>
      </section>

      <section class="panel" aria-labelledby="appearance-title">
        <div class="section-heading"><span class="section-icon"><AppIcon name="sun" :size="20" /></span><div><h2 id="appearance-title">Appearance</h2><p>Choose a light, dark, or system theme.</p></div></div>
        <div class="stack-sm" role="radiogroup" aria-label="Theme">
          <label v-for="option in themeOptions" :key="option.value" class="radio-row" :class="{ selected: theme === option.value }">
            <input v-model="theme" type="radio" name="theme" :value="option.value">
            <span>{{ option.label }}<small>{{ option.description }}</small></span>
          </label>
        </div>
        <p class="field-hint">The theme is stored in this browser and applies immediately.</p>
      </section>
    </div>

    <section class="panel" aria-labelledby="ai-title">
      <div class="section-heading"><span class="section-icon"><AppIcon name="code" :size="20" /></span><div><h2 id="ai-title">AI analysis</h2><p>Choose the provider and model used for update analysis and follow-up questions.</p></div></div>
      <div v-if="aiLoading" class="field-hint">Loading AI preferences…</div>
      <template v-else-if="aiPrefs">
        <div v-if="!aiPrefs.providers.some(p => p.configured)" class="notice notice-warning" style="margin-bottom:16px">
          <AppIcon name="alert" :size="16" />
          <p>No AI provider is configured. Set <span class="mono">MISTRAL_API_KEY</span> or <span class="mono">OPENAI_API_KEY</span> on the server, or use a custom OpenAI-compatible endpoint.</p>
        </div>
        <div class="form-grid">
          <div class="field">
            <label for="ai-provider">AI provider</label>
            <select id="ai-provider" v-model="aiProvider" class="input" @change="onProviderChange">
              <option v-for="provider in aiPrefs.providers" :key="provider.id" :value="provider.id" :disabled="!provider.configured">
                {{ provider.name }}{{ provider.id === 'mistral' ? ' (default)' : '' }}{{ provider.configured ? '' : ' — not configured' }}
              </option>
            </select>
            <p class="field-hint">Mistral is the default. OpenAI needs <span class="mono">OPENAI_API_KEY</span> set on the server. Custom endpoints use your own URL and an optional encrypted API key.</p>
          </div>
          <div class="field">
            <label for="ai-model">Model</label>
            <select v-if="modelOptions.length" id="ai-model" v-model="aiModel" class="input">
              <option v-for="model in modelOptions" :key="model" :value="model">{{ model }}</option>
            </select>
            <input v-else id="ai-model" v-model="aiModel" type="text" class="input mono" placeholder="Enter model name" maxlength="120">
            <p class="field-hint">Server default: <span class="mono">{{ aiPrefs.server_default_model }}</span></p>
          </div>
          <template v-if="aiProvider === 'custom'">
            <div class="field form-grid-full">
              <label for="ai-base-url">Custom API base URL</label>
              <input id="ai-base-url" v-model="aiBaseURL" type="url" class="input mono" placeholder="https://api.example.com/v1/chat/completions" maxlength="2000">
              <p class="field-hint">OpenAI-compatible chat completions endpoint, e.g. Ollama, LM Studio, LiteLLM or vLLM.</p>
            </div>
            <div class="field form-grid-full">
              <label for="ai-api-key">API key <span class="muted">(optional)</span></label>
              <input id="ai-api-key" v-model="aiAPIKey" type="password" class="input mono" autocomplete="off" :placeholder="aiPrefs.ai_api_key_configured ? 'Configured (hidden) — enter a new key to replace it' : 'Leave empty for key-less local endpoints'" maxlength="4000">
              <p class="field-hint">Stored encrypted with the server encryption key and never returned to the browser.</p>
            </div>
          </template>
        </div>
        <p v-if="aiError" class="field-error" role="alert">{{ aiError }}</p>
        <div class="inline" style="margin-top:12px">
          <UButton type="button" :loading="aiSaving" :disabled="aiSaving" @click="saveAIPrefs">{{ aiSaving ? 'Saving…' : 'Save AI preferences' }}</UButton>
        </div>
      </template>
      <p v-else-if="aiError" class="field-error" role="alert">{{ aiError }}</p>
    </section>

    <section class="panel" aria-labelledby="password-title">
      <div class="section-heading"><span class="section-icon"><AppIcon name="shield" :size="20" /></span><div><h2 id="password-title">Change password</h2><p>Use at least 12 characters. You will stay signed in on this device.</p></div></div>
      <form class="form-grid" @submit.prevent="changePassword">
        <div class="field form-grid-full"><label for="current-password">Current password</label><input id="current-password" v-model="currentPassword" type="password" autocomplete="current-password" required></div>
        <div class="field"><label for="new-password">New password</label><input id="new-password" v-model="newPassword" type="password" autocomplete="new-password" minlength="12" required></div>
        <div class="field"><label for="confirm-password">Confirm new password</label><input id="confirm-password" v-model="confirmPassword" type="password" autocomplete="new-password" minlength="12" required></div>
        <p v-if="passwordError" class="field-error form-grid-full" role="alert">{{ passwordError }}</p>
        <div class="inline modal-actions form-grid-full"><UButton type="submit" :loading="passwordSaving" :disabled="passwordSaving || !currentPassword || !newPassword || !confirmPassword">{{ passwordSaving ? 'Updating…' : 'Update password' }}</UButton></div>
      </form>
    </section>
  </div>
</template>
