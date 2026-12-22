import type { User } from '~/types/radar'
import { usePocketBase } from '~/composables/usePocketBase'
import { apiFetch } from '~/composables/useApi'

export function useAuth() {
  const pb = usePocketBase()
  const user = useState<User | null>('update-radar-user', () => null)
  const ready = useState<boolean>('update-radar-auth-ready', () => false)

  function init() {
    if (ready.value || !import.meta.client) return
    const record = pb.authStore.record
    if (pb.authStore.isValid && record) {
      user.value = record as unknown as User
    } else {
      pb.authStore.clear()
      user.value = null
    }
    ready.value = true
  }

  function clear() {
    pb.authStore.clear()
    user.value = null
    ready.value = true
  }

  async function login(email: string, password: string) {
    const result = await pb.collection('users').authWithPassword(email, password)
    user.value = result.record as unknown as User
    ready.value = true
    await apiFetch('/api/v1/auth/session', { method: 'POST', body: {} })
  }

  async function register(name: string, email: string, password: string) {
    await apiFetch('/api/v1/auth/register', {
      method: 'POST',
      body: { name, email, password, passwordConfirm: password }
    })
    await login(email, password)
  }

  async function logout() {
    try {
      await apiFetch('/api/v1/auth/logout', { method: 'POST', body: {} })
    } finally {
      clear()
      await navigateTo('/login')
    }
  }

  return { user, ready, init, clear, login, register, logout }
}
