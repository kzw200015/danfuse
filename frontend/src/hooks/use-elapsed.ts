import { useEffect, useState } from 'react'

/** active 期间已经过的整秒数，用来显示进行中的请求或任务等了多久；sinceIso 传入时从该 ISO 时间点起算 */
export function useElapsed(active: boolean, sinceIso?: string) {
  const [seconds, setSeconds] = useState(0)
  useEffect(() => {
    if (!active) return
    const parsed = sinceIso ? Date.parse(sinceIso) : Number.NaN
    const start = Number.isFinite(parsed) ? parsed : Date.now()
    const tick = () => setSeconds(Math.max(0, Math.floor((Date.now() - start) / 1000)))
    tick()
    const timer = setInterval(tick, 250)
    return () => {
      clearInterval(timer)
      setSeconds(0)
    }
  }, [active, sinceIso])
  return active ? seconds : 0
}
