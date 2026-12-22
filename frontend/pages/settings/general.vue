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

const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const passwordError = ref('')
const passwordSaving = ref(false)

async function changePassword() {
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
    toast.add({ title: 'Password updated', description: 'Your new password is active immediately.', color: 'green' })
  } catch (cause) {
    passwordError.value = cause instanceof ApiError ? cause.message : 'The password could not be changed.'
  } finally {
    passwordSaving.value = false
  }
}
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Preferences" description="Account, appearance, and sign-in settings for your Update Radar user." />
    <div class="settings-grid">
      <section class="panel" aria-labelledby="profile-title">
        <div class="section-heading"><span class="section-icon"><AppIcon name="host" :size="20" /></span><div><h2 id="profile-title">Profile</h2><p>Your signed-in identity.</p></div></div>
        <dl class="host-facts">
          <div class="host-fact"><dt>Email</dt><dd class="break-anywhere">{{ auth.user.value?.email }}</dd></div>
          <div class="host-fact"><dt>Name</dt><dd class="break-anywhere">{{ auth.user.value?.name || 'Not set' }}</dd></div>
        </dl>
        <p class="field-hint">Profile details are managed by the server administrator. Contact an administrator to change your email or name.</p>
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

    <section class="panel" aria-labelledby="password-title">
      <div class="section-heading"><span class="section-icon"><AppIcon name="shield" :size="20" /></span><div><h2 id="password-title">Change password</h2><p>Use at least 12 characters. You stay signed in on this device.</p></div></div>
      <form class="form-grid" @submit.prevent="changePassword">
        <div class="field form-grid-full"><label for="current-password">Current password</label><input id="current-password" v-model="currentPassword" type="password" autocomplete="current-password" required></div>
        <div class="field"><label for="new-password">New password</label><input id="new-password" v-model="newPassword" type="password" autocomplete="new-password" minlength="12" required></div>
        <div class="field"><label for="confirm-password">Confirm new password</label><input id="confirm-password" v-model="confirmPassword" type="password" autocomplete="new-password" minlength="12" required></div>
        <p v-if="passwordError" class="field-error form-grid-full" role="alert">{{ passwordError }}</p>
        <div class="inline modal-actions form-grid-full"><UButton type="submit" :loading="passwordSaving" :disabled="!currentPassword || !newPassword || !confirmPassword">Update password</UButton></div>
      </form>
    </section>
  </div>
</template>
