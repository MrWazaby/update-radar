<script setup lang="ts">
import { ApiError } from '~/composables/useApi'

definePageMeta({ layout: 'auth' })
useHead({ title: 'Sign in: Update Radar' })

const auth = useAuth()
const mode = ref<'login' | 'register'>('login')
const name = ref('')
const email = ref('')
const password = ref('')
const showPassword = ref(false)
const remember = ref(false)
const loading = ref(false)
const error = ref('')

function switchMode(value: 'login' | 'register') {
  mode.value = value
  error.value = ''
  password.value = ''
}

async function submit() {
  if (loading.value) return
  error.value = ''
  if (!email.value.includes('@')) {
    error.value = 'Enter a valid email address.'
    return
  }
  if (!password.value) {
    error.value = 'Enter your password.'
    return
  }
  if (mode.value === 'register' && password.value.length < 12) {
    error.value = 'Create a password with at least 12 characters.'
    return
  }
  loading.value = true
  try {
    if (mode.value === 'register') await auth.register(name.value.trim(), email.value.trim(), password.value, remember.value)
    else await auth.login(email.value.trim(), password.value, remember.value)
    await navigateTo('/')
  } catch (cause) {
    error.value = cause instanceof ApiError ? cause.message : 'Sign-in failed. Check your connection and try again.'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <main id="main-content" class="login-shell">
    <div class="login-theme"><ThemeToggle /></div>
    <div class="login-layout view-enter">
      <section class="login-intro" aria-labelledby="login-intro-title">
        <div>
          <div class="brand">
            <span class="brand-mark"><AppIcon name="radar" :size="24" /></span>
            <span>
              <span class="brand-name">Update Radar</span>
              <span class="brand-sub">Maintenance console</span>
            </span>
          </div>
          <h1 id="login-intro-title" style="margin-top: 48px">Know what changed. Decide what to do.</h1>
          <p>Track software releases and security fixes with the evidence to back every decision.</p>
        </div>
        <ul class="login-points">
          <li><AppIcon name="shield" :size="17" /><span>Release and security evidence from GitHub and Debian</span></li>
          <li><AppIcon name="file" :size="17" /><span>Manual inventory snapshots — no agents, no live access</span></li>
          <li><AppIcon name="check" :size="17" /><span>AI analysis that advises, never acts</span></li>
        </ul>
      </section>
      <section class="login-form-panel" aria-labelledby="login-form-title">
        <h2 id="login-form-title">{{ mode === 'login' ? 'Sign in' : 'Create your account' }}</h2>
        <p>{{ mode === 'login' ? 'Open your triage queue.' : 'Start tracking the software you care about.' }}</p>
        <div class="tabs" role="tablist" aria-label="Account action" style="margin-bottom: 24px">
          <button type="button" role="tab" class="tab" :class="{ active: mode === 'login' }" :aria-selected="mode === 'login'" @click="switchMode('login')">Sign in</button>
          <button type="button" role="tab" class="tab" :class="{ active: mode === 'register' }" :aria-selected="mode === 'register'" @click="switchMode('register')">Create account</button>
        </div>
        <form @submit.prevent="submit">
          <div v-if="mode === 'register'" class="field">
            <label for="account-name">Name</label>
            <input id="account-name" v-model="name" type="text" autocomplete="name" maxlength="120" placeholder="Your name">
          </div>
          <div class="field">
            <label for="account-email">Email</label>
            <input id="account-email" v-model="email" type="email" autocomplete="email" required maxlength="255" placeholder="you@example.com">
          </div>
          <div class="field">
            <label for="account-password">Password</label>
            <div style="position: relative">
              <input id="account-password" v-model="password" :type="showPassword ? 'text' : 'password'" :autocomplete="mode === 'login' ? 'current-password' : 'new-password'" required :minlength="mode === 'register' ? 12 : undefined" maxlength="128" placeholder="At least 12 characters" style="padding-right: 48px">
              <button type="button" class="icon-button" style="position: absolute; top: 0; right: 0; border: 0" :aria-label="showPassword ? 'Hide password' : 'Show password'" @click="showPassword = !showPassword">
                <AppIcon :name="showPassword ? 'eye-off' : 'eye'" :size="18" />
              </button>
            </div>
            <p v-if="mode === 'register'" class="field-hint">Use 12 to 128 characters. Your password is never sent to Mistral or notification receivers.</p>
          </div>
          <label class="check-row" :class="{ selected: remember }" for="remember-session" style="margin-bottom: 14px">
            <input id="remember-session" v-model="remember" type="checkbox">
            <span>Keep me signed in for 30 days<small>Use only on a trusted device. Without this option, you’ll be signed out when the browser session ends.</small></span>
          </label>
          <p v-if="error" class="field-error" role="alert" style="margin-bottom: 14px">{{ error }}</p>
          <UButton type="submit" block size="lg" :loading="loading" :disabled="loading">
            {{ loading ? (mode === 'login' ? 'Signing in…' : 'Creating account…') : mode === 'login' ? 'Sign in to dashboard' : 'Create account and sign in' }}
          </UButton>
        </form>
        <p class="field-hint" style="margin-top: 20px">Host snapshots are files you upload manually. Update Radar never contacts your hosts.</p>
      </section>
    </div>
  </main>
</template>
