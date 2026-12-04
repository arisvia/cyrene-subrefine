import { toast } from 'cyrene-ui'
import { t } from '@/i18n'

const BASE = ''

export class ApiError extends Error {
  status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

type UnauthorizedHandler = () => void
let onUnauthorizedCallback: UnauthorizedHandler | null = null

export function setOnUnauthorized(handler: UnauthorizedHandler | null) {
  onUnauthorizedCallback = handler
}

export interface RequestOptions {
  method?: string
  body?: unknown
  headers?: Record<string, string>
  signal?: AbortSignal
  /** Suppress automated toast notifications for background polling or custom-handled errors */
  silent?: boolean
}

let lastToastMsg = ''
let lastToastTime = 0

function showApiToast(msg: string) {
  const now = Date.now()
  if (msg === lastToastMsg && now - lastToastTime < 1500) {
    return
  }
  lastToastMsg = msg
  lastToastTime = now
  toast.error(msg)
}

// Cookie-session auth: the browser carries the HttpOnly session cookie on
// every same-origin request; no Authorization header is ever attached here.
async function rawFetch(path: string, options: RequestOptions = {}): Promise<Response> {
  const headers: Record<string, string> = { ...options.headers }

  const opts: RequestInit = {
    method: options.method ?? 'GET',
    headers,
    signal: options.signal,
    credentials: 'same-origin',
  }
  if (options.body !== undefined) {
    ;(opts.headers as Record<string, string>)['Content-Type'] = 'application/json'
    opts.body = JSON.stringify(options.body)
  }

  let res: Response
  try {
    res = await fetch(BASE + path, opts)
  } catch (err: unknown) {
    if (err instanceof Error && err.name === 'AbortError') {
      throw err
    }
    const netMsg = t('api.networkError')
    if (!options.silent) {
      showApiToast(netMsg)
    }
    throw new ApiError(0, netMsg)
  }

  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`
    try {
      const j = await res.json()
      if (typeof j.error === 'string') {
        msg = j.error
      } else if (j.error?.message) {
        msg = j.error.message
      } else if (j.message) {
        msg = typeof j.message === 'string' ? j.message : JSON.stringify(j.message)
      } else if (j.error) {
        msg = JSON.stringify(j.error)
      }
    } catch { /* non-JSON error body */ }

    if (res.status === 401) {
      onUnauthorizedCallback?.()
      if (!options.silent) {
        showApiToast(msg === '401 Unauthorized' || msg === 'unauthorized' ? t('api.authRequired') : msg)
      }
    } else if (!options.silent) {
      showApiToast(msg)
    }

    throw new ApiError(res.status, msg)
  }

  return res
}

async function request<T = unknown>(path: string, options: RequestOptions = {}): Promise<T> {
  const res = await rawFetch(path, options)
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return text ? JSON.parse(text) : (undefined as T)
}

export function apiBlob(path: string, options: RequestOptions = {}): Promise<Response> {
  return rawFetch(path, options)
}

export const api = <T = unknown>(path: string, methodOrOptions?: string | RequestOptions) => {
  if (typeof methodOrOptions === 'string') {
    return request<T>(path, { method: methodOrOptions })
  }
  return request<T>(path, methodOrOptions)
}

export const apiPost = <T = unknown>(path: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>) =>
  request<T>(path, { method: 'POST', body, ...options })

export const apiDelete = <T = unknown>(path: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>) =>
  request<T>(path, { method: 'DELETE', body, ...options })
