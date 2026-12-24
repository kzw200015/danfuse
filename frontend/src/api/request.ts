import axios, { AxiosError, type AxiosRequestConfig } from 'axios'

import { CODE_FAIL, CODE_OK } from './errcode'

/** 统一响应结构，对应后端 backend/internal/infra/httpx/response/response.go */
export interface ApiResponse<T = unknown> {
  /** 业务码，见 ./errcode.ts */
  code: number
  message: string
  data: T
}

/** 接口错误。code 为业务码（见 ./errcode.ts），status 为 HTTP 状态码（无响应时为 0） */
export class ApiError extends Error {
  readonly code: number
  readonly status: number

  constructor(message: string, code: number, status: number) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
  }
}

function isApiResponse(body: unknown): body is ApiResponse {
  return (
    typeof body === 'object' && body !== null && 'code' in body && typeof body.code === 'number'
  )
}

/** status 为给定 HTTP 状态码的 ApiError */
export function isApiStatus(e: unknown, status: number): e is ApiError {
  return e instanceof ApiError && e.status === status
}

/**
 * 后端当场请求平台的接口（创建绑定、重新拉取、预览和创建季绑定）最长约 25 秒（服务端 source.FetchTimeout）；
 * 默认的 15 秒请求超时不够，放宽到 35 秒，让服务端先给出结果。
 */
export const slowRequestTimeout = 35_000

/** 上传弹幕文件不设超时：要传多久取决于网速和文件大小（单集默认最多 50 MB、按季最多 200 MB），服务端默认也不限 */
export const uploadRequestTimeout = 0

/** 上传进度回调转成 Axios 配置（进度范围 0～1） */
export function uploadProgressConfig(
  onProgress?: (progress: number) => void,
): Pick<AxiosRequestConfig, 'onUploadProgress'> {
  if (!onProgress) return {}
  return {
    onUploadProgress: (e) => onProgress(e.progress ?? (e.total ? e.loaded / e.total : 0)),
  }
}

export const http = axios.create({
  baseURL: '/api',
  timeout: 15_000,
})

function formatTransportError(error: AxiosError, status: number): string {
  if (error.code === AxiosError.ECONNABORTED || error.code === AxiosError.ETIMEDOUT) {
    return '请求超时，请稍后重试'
  }
  if (error.code === AxiosError.ERR_CANCELED) {
    return '请求已取消'
  }
  if (status > 0) {
    return `请求失败（HTTP ${status}）`
  }
  return '网络错误'
}

http.interceptors.response.use(
  (resp) => {
    if (!isApiResponse(resp.data)) {
      throw new ApiError('响应格式错误', CODE_FAIL, resp.status)
    }
    if (resp.data.code !== CODE_OK) {
      throw new ApiError(resp.data.message, resp.data.code, resp.status)
    }
    return resp
  },
  (error: unknown) => {
    if (!axios.isAxiosError(error)) {
      throw error
    }
    const status = error.response?.status ?? 0
    const body: unknown = error.response?.data
    if (isApiResponse(body)) {
      throw new ApiError(body.message, body.code, status)
    }
    throw new ApiError(formatTransportError(error, status), CODE_FAIL, status)
  },
)

/** 发起请求并解包统一响应，直接返回 data；失败时抛出 ApiError */
export async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const resp = await http.request<ApiResponse<T>>(config)
  return resp.data.data
}
