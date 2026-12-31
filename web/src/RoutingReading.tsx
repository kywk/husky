import { compactId } from './displayText'
import type { RoutingObservation } from './contracts'
import { Time } from './ui'
import { t } from './i18n'

export function RoutingReading({ reading }: { reading: RoutingObservation }) {
  return <>
    <div><dt>{t('environments.routingWeightAtDeployment')}</dt><dd>{reading.weightBps / 100}%</dd></div>
    <div><dt>{t('environments.controllerReceipt')}</dt><dd>{reading.controller} · {compactId(reading.receiptId)}</dd></div>
    <div><dt>{t('environments.observedAt')}</dt><dd><Time value={reading.observedAt} /></dd></div>
  </>
}
