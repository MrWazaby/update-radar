import PocketBase from 'pocketbase'

let client: PocketBase | undefined

export function usePocketBase(): PocketBase {
  if (!client) {
    client = new PocketBase(import.meta.client ? window.location.origin : 'http://127.0.0.1:8090')
  }
  return client
}
