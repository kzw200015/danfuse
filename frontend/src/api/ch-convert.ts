import { request } from './request'

/** 简繁转换模式，对齐弹弹play 协议 chConvert 参数：0 不转换、1 转简体、2 转繁体 */
export type ChConvertMode = 0 | 1 | 2

/** 弹弹 API 默认简繁转换设置，对应后端 chconvert.Settings */
export interface ChConvertSettings {
  default: ChConvertMode
}

export function getChConvert() {
  return request<ChConvertSettings>({ url: '/ch-convert' })
}

export function updateChConvert(mode: ChConvertMode) {
  return request<ChConvertSettings>({
    url: '/ch-convert',
    method: 'PUT',
    data: { default: mode },
  })
}
