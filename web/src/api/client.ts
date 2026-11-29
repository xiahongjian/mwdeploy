import axios from 'axios'

export const TOKEN_KEY = 'mwdeploy.token'

export const api = axios.create({ baseURL: '/api/v1', timeout: 60000 })

api.interceptors.request.use((config) => {
  const token = localStorage.getItem(TOKEN_KEY)
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

api.interceptors.response.use(
  (response) => response,
  (error) => {
    const status = error?.response?.status
    if (status === 401 && !location.pathname.startsWith('/login')) {
      localStorage.removeItem(TOKEN_KEY)
      location.href = '/login'
    }
    return Promise.reject(error)
  },
)

export interface ApiErrorDetail {
  field?: string
  reason: string
}

export interface ApiError {
  code: string
  message: string
  details?: ApiErrorDetail[]
  requestId?: string
}

interface AxiosLikeError {
  response?: { data?: { error?: ApiError } }
  message?: string
}

export function toApiError(err: unknown): ApiError {
  const e = err as AxiosLikeError
  if (e?.response?.data?.error) {
    return e.response.data.error
  }
  if (err instanceof Error) {
    return { code: 'network_error', message: err.message }
  }
  return { code: 'unknown_error', message: '请求失败，请稍后重试' }
}

export function errorText(err: unknown): string {
  const e = toApiError(err)
  if (e.details && e.details.length > 0) {
    // 带上字段名，避免只看到「该参数为必填项」却不知道是哪个参数
    const parts = e.details.map((d) => (d.field ? `${d.field}：${d.reason}` : d.reason))
    return `${e.message}：${parts.join('；')}`
  }
  return e.message
}

export function wsUrl(taskId: number, afterSeq = 0): string {
  const token = localStorage.getItem(TOKEN_KEY) ?? ''
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  return `${proto}://${location.host}/api/v1/tasks/${taskId}/stream?token=${encodeURIComponent(token)}&afterSeq=${afterSeq}`
}
