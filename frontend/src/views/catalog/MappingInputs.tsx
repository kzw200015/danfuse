import { InfoTip } from '@/components/InfoTip'
import { Tip } from '@/components/Tip'
import { Input } from '@/components/ui/input'

import { mappingHint } from './season-binding'

/** 集号对应的一个输入框：输入框里的文字、它是否合法，以及修改它 */
export interface MappingField {
  text: string
  valid: boolean
  onChange: (text: string) => void
}

/**
 * 集号对应的两个输入框："合集第 X 集 = 本地第 Y 集"（prefix 换掉"合集"，文件夹的季绑定为空："第 X 集 = 本地第 Y 集"）。
 * 不合法时标红，由调用方决定能不能提交
 */
export default function MappingInputs({
  from,
  to,
  disabled,
  prefix,
}: {
  from: MappingField
  to: MappingField
  disabled: boolean
  /** X 前面的称呼 */
  prefix: string
}) {
  const input = 'h-8 w-16 text-right tabular-nums md:h-7 md:w-12 coarse:w-16'
  const hint = mappingHint(prefix)
  return (
    <Tip content={hint}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1.5 text-xs text-muted-foreground">
        <span className="inline-flex items-center gap-1">
          <span>{prefix}第</span>
          <Input
            aria-label={`${prefix}第几集`}
            className={input}
            inputMode="numeric"
            aria-invalid={!from.valid}
            value={from.text}
            disabled={disabled}
            onChange={(e) => from.onChange(e.target.value)}
          />
          <span>集</span>
        </span>
        <span className="inline-flex items-center gap-1">
          <span>= 本地第</span>
          <Input
            aria-label="本地第几集"
            className={input}
            inputMode="numeric"
            aria-invalid={!to.valid}
            value={to.text}
            disabled={disabled}
            onChange={(e) => to.onChange(e.target.value)}
          />
          <span>集</span>
          <InfoTip label="集号对应说明" content={hint} />
        </span>
      </div>
    </Tip>
  )
}
