import { usePocketBase } from '~/composables/usePocketBase'

export class ApiError extends Error {
  status: number
  data: unknown
  code: string

  constructor(status: number, message: string, data: unknown, code = '') {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.data = data
    this.code = code
  }
}

type ApiOptions = Omit<RequestInit, 'body'> & { body?: unknown }

export async function apiFetch<T>(path: string, options: ApiOptions = {}): Promise<T> {
  const pb = usePocketBase()
  const headers = new Headers(options.headers)
  if (pb.authStore.token) headers.set('Authorization', `Bearer ${pb.authStore.token}`)
  const method = (options.method ?? 'GET').toUpperCase()
  if (method !== 'GET' && method !== 'HEAD') headers.set('X-Update-Radar', '1')
  let body = options.body as BodyInit | undefined
  if (options.body !== undefined && options.body !== null && typeof options.body === 'object' && !(options.body instanceof FormData) && !(options.body instanceof ArrayBuffer) && !(options.body instanceof Blob)) {
    headers.set('Content-Type', 'application/json')
    body = JSON.stringify(options.body)
  }
  const response = await fetch(path, { ...options, method, headers, body, credentials: 'same-origin' })
  const text = await response.text()
  let payload: any = null
  if (text) {
    try {
      payload = JSON.parse(text)
    } catch {
      payload = { message: text }
    }
  }
  if (!response.ok) {
    if (response.status === 401 && !path.includes('/auth-with-password') && import.meta.client) {
      window.dispatchEvent(new CustomEvent('update-radar:unauthorized'))
    }
    const code = typeof payload?.data?.code === 'string' ? payload.data.code : ''
    throw new ApiError(response.status, payload?.message ?? `Request failed with status ${response.status}`, payload?.data, code)
  }
  return payload as T
}
