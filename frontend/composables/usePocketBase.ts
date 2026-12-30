import PocketBase, { BaseAuthStore, type AuthRecord } from 'pocketbase'

const authStorageKey = 'pocketbase_auth'

type StoredAuth = {
  token?: string
  record?: AuthRecord
  model?: AuthRecord
}

export class BrowserAuthStore extends BaseAuthStore {
  private storage: Storage | undefined

  constructor() {
    super()
    if (typeof window !== 'undefined') {
      this.storage = window.sessionStorage.getItem(authStorageKey)
        ? window.sessionStorage
        : window.localStorage.getItem(authStorageKey)
          ? window.localStorage
          : window.sessionStorage
    }
  }

  override get token(): string {
    return this.read().token || ''
  }

  override get record(): AuthRecord {
    const stored = this.read()
    return stored.record || stored.model || null
  }

  override get model(): AuthRecord {
    return this.record
  }

  setPersistent(persistent: boolean) {
    this.clear()
    if (typeof window !== 'undefined') {
      this.storage = persistent ? window.localStorage : window.sessionStorage
    }
  }

  override save(token: string, record?: AuthRecord) {
    this.write({ token, record: record || null })
    super.save(token, record)
  }

  override clear() {
    if (typeof window !== 'undefined') {
      window.localStorage.removeItem(authStorageKey)
      window.sessionStorage.removeItem(authStorageKey)
    }
    super.clear()
  }

  private read(): StoredAuth {
    if (!this.storage) return { token: super.token, record: super.record }
    const value = this.storage.getItem(authStorageKey)
    if (!value) return {}
    try {
      const parsed = JSON.parse(value) as StoredAuth | null
      return parsed && typeof parsed === 'object' ? parsed : {}
    } catch {
      return {}
    }
  }

  private write(value: StoredAuth) {
    this.storage?.setItem(authStorageKey, JSON.stringify(value))
  }
}

let client: PocketBase | undefined

export function usePocketBase(): PocketBase {
  if (!client) {
    client = new PocketBase(
      import.meta.client ? window.location.origin : 'http://127.0.0.1:8090',
      new BrowserAuthStore()
    )
  }
  return client
}

export function setAuthPersistence(persistent: boolean) {
  if (client?.authStore instanceof BrowserAuthStore) {
    client.authStore.setPersistent(persistent)
  }
}
