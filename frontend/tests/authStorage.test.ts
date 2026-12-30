import type { AuthRecord } from 'pocketbase'
import { beforeEach, describe, expect, it } from 'vitest'
import { BrowserAuthStore } from '~/composables/usePocketBase'

const storageKey = 'pocketbase_auth'
const record = { id: 'user-1', collectionId: 'users', collectionName: 'users' } as AuthRecord

beforeEach(() => {
  window.localStorage.clear()
  window.sessionStorage.clear()
})

describe('BrowserAuthStore', () => {
  it('keeps an ordinary sign-in in session storage across reloads', () => {
    const store = new BrowserAuthStore()
    store.setPersistent(false)
    store.save('session-token', record)

    expect(window.sessionStorage.getItem(storageKey)).toContain('session-token')
    expect(window.localStorage.getItem(storageKey)).toBeNull()
    expect(new BrowserAuthStore().token).toBe('session-token')
    expect(new BrowserAuthStore().record?.id).toBe('user-1')
  })

  it('uses local storage only for a remembered sign-in', () => {
    const store = new BrowserAuthStore()
    store.setPersistent(true)
    store.save('remembered-token', record)

    expect(window.localStorage.getItem(storageKey)).toContain('remembered-token')
    expect(window.sessionStorage.getItem(storageKey)).toBeNull()
    expect(new BrowserAuthStore().token).toBe('remembered-token')
  })

  it('removes the previous storage location when preferences change or logout clears', () => {
    const store = new BrowserAuthStore()
    store.setPersistent(true)
    store.save('remembered-token', record)
    store.setPersistent(false)
    store.save('session-token', record)

    expect(window.localStorage.getItem(storageKey)).toBeNull()
    expect(window.sessionStorage.getItem(storageKey)).toContain('session-token')

    store.clear()
    expect(window.localStorage.getItem(storageKey)).toBeNull()
    expect(window.sessionStorage.getItem(storageKey)).toBeNull()
    expect(store.token).toBe('')
    expect(store.record).toBeNull()
  })
})
