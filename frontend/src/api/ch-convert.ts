import { request } from './request'

/** 简繁转换策略：follow 遵循客户端 chConvert，其余三项强制覆盖客户端参数 */
export type ChConvertMode = 'follow' | 'none' | 'simplified' | 'traditional'

/** 弹弹 API 简繁转换设置，对应后端 chconvert.Settings */
export interface ChConvertSettings {
  mode: ChConvertMode
}

export function getChConvert() {
  return request<ChConvertSettings>({ url: '/ch-convert' })
}

export function updateChConvert(mode: ChConvertMode) {
  return request<ChConvertSettings>({
    url: '/ch-convert',
    method: 'PUT',
    data: { mode },
  })
}
