import { compactId } from './displayText'
import type { RoutingObservation } from './contracts'
import { Time } from './ui'
import { environments as t } from './i18n/environments'

export function RoutingReading({ reading }: { reading: RoutingObservation }) {
  return <>
    <div><dt>{t.routingWeightAtDeployment}</dt><dd>{reading.weightBps / 100}%</dd></div>
    <div><dt>{t.controllerReceipt}</dt><dd>{reading.controller} · {compactId(reading.receiptId)}</dd></div>
    <div><dt>{t.observedAt}</dt><dd><Time value={reading.observedAt} /></dd></div>
  </>
}
