import { compactId } from './displayText'
import type { RoutingObservation } from './contracts'
import { Time } from './ui'

export function RoutingReading({ reading }: { reading: RoutingObservation }) {
  return <>
    <div><dt>部署時路由權重</dt><dd>{reading.weightBps / 100}%</dd></div>
    <div><dt>控制器回條</dt><dd>{reading.controller} · {compactId(reading.receiptId)}</dd></div>
    <div><dt>觀測時間</dt><dd><Time value={reading.observedAt} /></dd></div>
  </>
}
