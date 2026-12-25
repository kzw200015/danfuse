import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateBilibiliSourceSettings,
  type BilibiliSourceConfig,
  type UpdateBilibiliSourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { settingsKeys } from '@/hooks/use-settings'

function configSignature(config: BilibiliSourceConfig): string {
  return [
    config.sessdataConfigured ? '1' : '0',
    config.requestsPerSecond,
    config.burst,
    config.fetchConcurrency,
    config.requestTimeout,
  ].join('|')
}

/** B 站远端弹幕源在线编辑表单：SESSDATA 三态输入与清除、限流与秒级请求超时及独立保存 */
export function BilibiliSourceForm({ config }: { config: BilibiliSourceConfig }) {
  const queryClient = useQueryClient()
  const sessdataId = useId()
  const rpsId = useId()
  const burstId = useId()
  const concurrencyId = useId()
  const timeoutId = useId()

  const sig = configSignature(config)
  const [prevSig, setPrevSig] = useState(sig)
  const [sessdataDraft, setSessdataDraft] = useState('')
  const [clearSessdata, setClearSessdata] = useState(false)
  const [rpsDraft, setRpsDraft] = useState(String(config.requestsPerSecond))
  const [burstDraft, setBurstDraft] = useState(String(config.burst))
  const [concurrencyDraft, setConcurrencyDraft] = useState(String(config.fetchConcurrency))
  const [timeoutDraft, setTimeoutDraft] = useState(String(config.requestTimeout))
  const [validationError, setValidationError] = useState<string | null>(null)

  if (sig !== prevSig) {
    setPrevSig(sig)
    setSessdataDraft('')
    setClearSessdata(false)
    setRpsDraft(String(config.requestsPerSecond))
    setBurstDraft(String(config.burst))
    setConcurrencyDraft(String(config.fetchConcurrency))
    setTimeoutDraft(String(config.requestTimeout))
    setValidationError(null)
  }

  const save = useMutation({
    mutationFn: (params: UpdateBilibiliSourceParams) => updateBilibiliSourceSettings(params),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextCfg = next.sources.find((s) => s.id === 'bilibili')?.bilibili
      if (nextCfg) {
        setPrevSig(configSignature(nextCfg))
        setRpsDraft(String(nextCfg.requestsPerSecond))
        setBurstDraft(String(nextCfg.burst))
        setConcurrencyDraft(String(nextCfg.fetchConcurrency))
        setTimeoutDraft(String(nextCfg.requestTimeout))
      }
      setSessdataDraft('')
      setClearSessdata(false)
      setValidationError(null)
      toast.success('B 站设置已保存')
    },
  })

  const clearErrors = () => {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  const dirty =
    clearSessdata ||
    sessdataDraft.trim() !== '' ||
    rpsDraft !== String(config.requestsPerSecond) ||
    burstDraft !== String(config.burst) ||
    concurrencyDraft !== String(config.fetchConcurrency) ||
    timeoutDraft !== String(config.requestTimeout)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const rps = Number(rpsDraft)
    if (!Number.isFinite(rps) || rps <= 0) {
      setValidationError('平均请求速率必须为大于 0 的数值')
      return
    }
    const burst = Number(burstDraft)
    if (!Number.isInteger(burst) || burst < 1) {
      setValidationError('突发上限必须为不小于 1 的整数')
      return
    }
    const fetchConcurrency = Number(concurrencyDraft)
    if (!Number.isInteger(fetchConcurrency) || fetchConcurrency < 1) {
      setValidationError('拉取并发数必须为不小于 1 的整数')
      return
    }
    const requestTimeout = Number(timeoutDraft)
    if (!Number.isFinite(requestTimeout) || requestTimeout <= 0) {
      setValidationError('单次请求超时必须大于 0')
      return
    }

    const params: UpdateBilibiliSourceParams = {
      requestsPerSecond: rps,
      burst,
      fetchConcurrency,
      requestTimeout,
    }
    const trimmedSessdata = sessdataDraft.trim()
    if (clearSessdata) {
      params.sessdata = ''
    } else if (trimmedSessdata !== '') {
      params.sessdata = trimmedSessdata
    }

    setValidationError(null)
    save.mutate(params)
  }

  const sessdataPlaceholder = clearSessdata
    ? '保存后将清除已配置的 SESSDATA'
    : config.sessdataConfigured
      ? '已配置，留空保持不变'
      : '未配置'

  const errorMessage = validationError ?? save.error?.message ?? null

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <div className="grid gap-1.5">
        <label htmlFor={sessdataId} className="text-sm font-medium">
          SESSDATA
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id={sessdataId}
            type="password"
            autoComplete="off"
            value={sessdataDraft}
            onChange={(e) => {
              setSessdataDraft(e.target.value)
              if (clearSessdata && e.target.value !== '') setClearSessdata(false)
              clearErrors()
            }}
            placeholder={sessdataPlaceholder}
            className="min-w-0 flex-1 font-mono"
          />
          {config.sessdataConfigured && !clearSessdata && sessdataDraft === '' && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={save.isPending}
              onClick={() => {
                setClearSessdata(true)
                clearErrors()
              }}
            >
              清除凭据
            </Button>
          )}
          {clearSessdata && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={save.isPending}
              onClick={() => {
                setClearSessdata(false)
                clearErrors()
              }}
            >
              撤销清除
            </Button>
          )}
        </div>
        <p className="text-xs text-muted-foreground">
          {clearSessdata
            ? '保存后将清除已配置的 SESSDATA'
            : '浏览器 Cookie 中的 SESSDATA 原值；留空保持不变，保存后将重置该源的凭据健康状态'}
        </p>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid gap-1.5">
          <label htmlFor={rpsId} className="text-sm font-medium">
            平均请求速率
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={rpsId}
              type="number"
              inputMode="decimal"
              step="any"
              min="0"
              value={rpsDraft}
              onChange={(e) => {
                setRpsDraft(e.target.value)
                clearErrors()
              }}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">次/秒</span>
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={burstId} className="text-sm font-medium">
            突发上限
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={burstId}
              type="number"
              inputMode="numeric"
              step="1"
              min="1"
              value={burstDraft}
              onChange={(e) => {
                setBurstDraft(e.target.value)
                clearErrors()
              }}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">次</span>
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={concurrencyId} className="text-sm font-medium">
            拉取并发数
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={concurrencyId}
              type="number"
              inputMode="numeric"
              step="1"
              min="1"
              value={concurrencyDraft}
              onChange={(e) => {
                setConcurrencyDraft(e.target.value)
                clearErrors()
              }}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">个</span>
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={timeoutId} className="text-sm font-medium">
            单次请求超时
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={timeoutId}
              type="number"
              inputMode="decimal"
              step="any"
              min="0"
              value={timeoutDraft}
              onChange={(e) => {
                setTimeoutDraft(e.target.value)
                clearErrors()
              }}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">秒</span>
          </div>
        </div>
      </div>

      {errorMessage && (
        <ErrorNote
          onClose={() => {
            setValidationError(null)
            save.reset()
          }}
        >
          {errorMessage}
        </ErrorNote>
      )}

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
          {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
          保存
        </Button>
      </div>
    </form>
  )
}
