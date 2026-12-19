import { request } from './request'

export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

export interface LogAttr {
  key: string
  value: string
}

export interface LogEntry {
  seq: number
  time: string
  level: LogLevel
  message: string
  attrs: LogAttr[]
}

export interface LogsResponse {
  capacity: number
  level: LogLevel
  dropped: number
  entries: LogEntry[]
}

export function listLogs() {
  return request<LogsResponse>({ method: 'GET', url: '/logs' })
}

export function clearLogs() {
  return request<null>({ method: 'DELETE', url: '/logs' })
}
