import { useState } from 'react'
import { Link } from 'react-router'
import { boardName } from '../boardName'
import { useWorkspace, workspaceUrl } from '../routes'
import { Dialog, Loading, Time } from '../ui'
import { enc, useList, useRead, write, type PanelProps } from './api'
import { runnerStates, type Runner } from './Assets'
import { bytes, changeState, closeDialog, Details, Failure, Heading, Pill, SearchBox, Table, useAction, useAsk } from './Shared'
import { labels, live, t } from '../i18n'

type Policy = { revision: number; quotaBytes: number; timeZone?: string } & Record<string, number | string>
interface Usage {
  workspaceId: string
  usedBytes: number
  reservedBytes: number
  quotaBytes: number
  imageBytes?: number
  sourceBytes?: number
  outputBytes?: number
  logBytes?: number
}
interface Resource {
  kind: string
  id: string
  sizeBytes: number
  reason: string
}
interface Preview {
  previewId: string
  reclaimableBytes: number
  included: Resource[]
  excluded: Resource[]
}
interface Audit {
  id: number
  actor: string
  resource: string
  createdAt: string
}
const gib = 1024 ** 3
const days = (): Record<string, string> => labels('plugins.days')
const resources = (): Record<string, string> => labels('plugins.resources')
const reasons = (): Record<string, string> => labels('plugins.reasons')
const verbs: [RegExp, () => string][] = [
  [/\/flows\/[^/]+\/[^/]+\/validate$/, () => t('plugins.checkFlow')], [/\/flows\/[^/]+\/[^/]+\/test$/, () => t('plugins.testFlowInIsolation')], [/\/flows\/[^/]+\/[^/]+\/runs$/, () => t('plugins.runPluginsManually')],
  [/^PUT .*\/flows\//, () => t('plugins.saveFlow')], [/^PUT .*\/defaults\//, () => t('plugins.updateBoardDefaults')],
  [/\/drafts\/[^/]+\/validate$/, () => t('plugins.checkComponentDraft')], [/\/drafts\/[^/]+\/publish$/, () => t('plugins.publishComponent')], [/\/drafts\/[^/]+\/test$/, () => t('plugins.testComponentDraft')],
  [/^PUT .*\/drafts\//, () => t('plugins.saveComponentDraft')], [/^POST .*\/templates$/, () => t('plugins.createComponentDraft')], [/\/versions\/[^/]+\/disable$/, () => t('plugins.disableComponentVersion')],
  [/\/images\/[^/]+\/approve$/, () => t('plugins.approveImage')], [/\/images\/[^/]+\/lock$/, () => t('plugins.changeImageLock')], [/^POST .*\/images$/, () => t('plugins.addImage')],
  [/\/credentials\/[^/]+\/revoke$/, () => t('plugins.revokeCredential2')], [/\/credentials/, () => t('plugins.updateCredentialReference')], [/\/runner-bindings$/, () => t('plugins.bindRunner')], [/\/grants$/, () => t('plugins.updatePluginPermissions')],
  [/\/retention$/, () => t('plugins.changeRetentionPolicy')], [/\/cleanup\/preview$/, () => t('plugins.previewCleanup')], [/\/cleanup\/execute$/, () => t('plugins.runCleanup')],
  [/\/runs\/[^/]+\/retry$/, () => t('plugins.retryPlugins')], [/\/runs\/[^/]+\/cancel$/, () => t('plugins.cancelRun')], [/\/runs\/[^/]+\/reconcile$/, () => t('plugins.verifyDeliveryResult')], [/\/outputs\/[^/]+\/lock$/, () => t('plugins.changeReportRetention')],
]
const describe = (resource: string) => verbs.find(([pattern]) => pattern.test(resource))?.[1]() ?? resource

export function Operations({ base, workspace, caps }: PanelProps) {
  const usage = useRead<Usage>(base, '/usage', caps.manage, 15000)
  const retention = useRead<Policy>(base, '/retention', caps.manage)
  const [panel, open] = useState<'policy' | 'platform'>()
  const [preview, set] = useState<Preview>()
  const [job, start] = useState('')
  const a = useAction(base)
  if (!caps.manage) return <p className="empty-note">{t('plugins.youDontHavePermissionToManageStorage')}</p>
  const policy = retention.data
  const u = usage.data
  const total = u ? u.usedBytes + (u.reservedBytes ?? 0) : 0
  const limited = !!u && u.quotaBytes > 0
  const percent = limited ? (100 * total) / u.quotaBytes : 0
  const parts: [string, number][] = u ? [
    [t('plugins.dockerImages'), u.imageBytes ?? 0], [t('plugins.sourceCache'), u.sourceBytes ?? 0], [t('plugins.pluginOutputs'), u.outputBytes ?? 0],
    [t('plugins.runLogs'), u.logBytes ?? 0], [t('plugins.reservedForRuns'), u.reservedBytes ?? 0],
  ] : []
  const scale = limited ? u.quotaBytes : Math.max(total, 1)
  return <>
    <Heading page title={t('plugins.storageAndCleanup')} note={t('plugins.cleanupOnlyAffectsCopiesStored')}>
      <Link className="button" to={workspaceUrl(workspace) + '/plugins/images'}>{t('plugins.manageImages')}</Link>
      {caps.platform ? <button type="button" aria-haspopup="dialog" onClick={() => open('platform')}>{t('plugins.platformOverview')}</button> : null}
      <button type="button" aria-haspopup="dialog" disabled={!policy} onClick={() => open('policy')}>{t('plugins.changePolicy')}</button>
      <button type="button" className="primary" disabled={!policy || a.pending} onClick={() => a.act(async () => {
        set(await write<Preview>(base + '/cleanup/preview', { expectedRevision: policy!.revision }))
        return null
      })}>{t('plugins.previewCleanup')}</button>
    </Heading>
    {a.status}
    {job ? <CleanupJob base={base} id={job} /> : null}
    {usage.error ? <Failure error={usage.error} /> : u ? <section className="card" aria-label={t('plugins.storageUsage')}>
      <h2 className="section-title">{t('plugins.usage', { bytes: bytes(u.usedBytes), detail: limited ? bytes(u.quotaBytes) : t('plugins.noLimit') })}<Pill tone={percent >= 95 ? 'bad' : percent >= 80 ? 'warn' : 'ok'}>
        {percent >= 95 ? t('plugins.newPluginResourcesPaused') : percent >= 80 ? t('plugins.storageRunningLow') : t('plugins.storageOk')}</Pill></h2>
      <div className="bar" role="img" aria-label={limited ? t('plugins.usedIncludingReservations', { toFixed: percent.toFixed(1) }) : t('plugins.usageByType')}>
        {parts.map(([name, size], i) => size ? <i key={name} data-part={i} style={{ width: `${(100 * size) / scale}%` }} /> : null)}
      </div>
      <div className="actions legend">{parts.map(([name, size], i) => <span key={name}><b data-part={i} aria-hidden="true" />{name} {bytes(size)}</span>)}</div>
    </section> : <Loading label={t('plugins.loadingStorageUsage')} />}
    <h2 className="section-title">{t('plugins.retentionPolicy')}</h2>
    <p>{t('plugins.huskyWarnsAt80And')}</p>
    {retention.error ? <Failure error={retention.error} /> : policy ? <Table label={t('plugins.retentionPolicy')} columns={[t('plugins.resource'), t('plugins.setting')]}>
      {Object.entries(days()).filter(([k]) => k in policy).map(([k, label]) => <tr key={k}><td>{label}</td><td>{policy[k]}</td></tr>)}
      <tr><td>{t('plugins.workspaceQuota')}</td><td>{policy.quotaBytes ? bytes(policy.quotaBytes) : t('plugins.noLimit2')}</td></tr>
      <tr><td>{t('plugins.timeZone')}</td><td>{policy.timeZone ?? '—'}</td></tr>
    </Table> : null}
    <AuditLog base={base} />
    {panel === 'policy' && policy ? <PolicyDialog base={base} policy={policy} platform={caps.platform} onClose={() => open(undefined)} /> : null}
    {panel === 'platform' ? <Dialog title={t('plugins.platformOverviewAdminView')} onClose={() => open(undefined)}><Platform /></Dialog> : null}
    {preview && policy ? <CleanupDialog base={base} preview={preview} revision={policy.revision} onStarted={start} onClose={() => set(undefined)} /> : null}
  </>
}

function PolicyDialog({ base, policy: current, platform, onClose }: { base: string; policy: Policy; platform: boolean; onClose: () => void }) {
  const [policy] = useState(current)
  const { act, status, pending } = useAction(base)
  const quota = policy.quotaBytes / gib
  return <Dialog title={t('plugins.cleanupPolicy')} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const fields: Record<string, unknown> = { timeZone: String(data.get('timeZone')).trim() }
      for (const k of Object.keys(days())) if (k in policy) fields[k] = Number(data.get(k))
      const entered = Number(data.get('quota'))
      if (platform && entered !== quota) fields.quotaBytes = Math.round(entered * gib)
      void act(async () => {
        await write(base + '/retention', { ...fields, expectedRevision: policy.revision }, 'PUT')
        onClose()
        return live(() => t('plugins.saved'))
      })
    }}>
      {status}
      <fieldset disabled={pending}>
        {Object.entries(days()).filter(([k]) => k in policy).map(([k, label]) => <label key={k}>{label}
          <input name={k} type="number" min={1} max={3650} required defaultValue={policy[k]} /></label>)}
        <label>{t('plugins.workspaceQuotaGb', { detail: platform ? '' : t('plugins.setByPlatformAdmin') })}<input name="quota" type="number" min={0} step="any" required disabled={!platform} defaultValue={quota} /></label>
        <label>{t('plugins.timeZone')}<input name="timeZone" required defaultValue={policy.timeZone} /></label>
        <footer><button type="button" onClick={closeDialog}>{t('common.cancel')}</button><button className="primary">{t('common.save')}</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function ResourceTable({ label, rows }: { label: string; rows: Resource[] }) {
  return <Table label={label} columns={[t('plugins.item'), t('plugins.size'), t('common.status')]}>{rows.map((r) => <tr key={r.kind + r.id}>
    <td>{resources()[r.kind] ?? r.kind} <code title={r.id}>{r.id.slice(0, 12)}</code></td><td>{bytes(r.sizeBytes)}</td><td><Pill>{reasons()[r.reason] ?? r.reason}</Pill></td>
  </tr>)}</Table>
}

function CleanupDialog({ base, preview, revision, onStarted, onClose }: {
  base: string
  preview: Preview
  revision: number
  onStarted: (id: string) => void
  onClose: () => void
}) {
  const { act, status, pending } = useAction(base)
  return <Dialog title={t('plugins.cleanupPreview')} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      void act(async () => {
        const res = await write<{ id?: string; operationId?: string; cleanupId?: string }>(base + '/cleanup/execute',
          { previewId: preview.previewId, expectedRevision: revision })
        onStarted(res.cleanupId || res.id || res.operationId || '')
        onClose()
        return live(() => t('plugins.cleanupStarted'))
      })
    }}>
      <p>{t('plugins.onlyHuskyCopiesAreCleaned')}</p>
      {status}
      {preview.included.length ? <ResourceTable label={t('plugins.itemsToCleanUp')} rows={preview.included} /> : <p className="empty-note">{t('plugins.noExpiredItems')}</p>}
      {preview.excluded.length ? <details className="step"><summary><strong>{t('plugins.itemCountKept', { count: preview.excluded.length })}</strong></summary>
        <ResourceTable label={t('plugins.itemsKept')} rows={preview.excluded} /></details> : null}
      <footer>
        <button type="button" disabled={pending} onClick={closeDialog}>{t('common.close')}</button>
        {preview.included.length ? <button className="primary" disabled={pending}>{t('plugins.cleanUpAndFree', { bytes: bytes(preview.reclaimableBytes) })}</button> : null}
      </footer>
    </form>
  </Dialog>
}

function CleanupJob({ base, id }: { base: string; id: string }) {
  const q = useRead<{ status?: string; reclaimedBytes?: number }>(base, '/cleanup/' + enc(id), true, 5000)
  if (q.error) return <Failure error={q.error} />
  const state = q.data?.status
  return <div className="message ok" role="status"><div>
    {state === 'completed' || state === 'succeeded' ? t('plugins.cleanupFinished') : state === 'failed' ? t('plugins.cleanupFailedCheckCleanupResults') : t('plugins.cleanupInProgress')}
    <Details title={t('plugins.cleanupResults')} data={q.data} />
  </div></div>
}

function AuditLog({ base }: { base: string }) {
  const audit = useList<Audit>(base, '/audit')
  const { boards } = useWorkspace()
  const [search, filter] = useState('')
  const scopeOf = (resource: string) => {
    const board = boards.find((b) => resource.includes('/boards/' + b.id + '/'))
    return board ? boardName(board) : t('plugins.workspace')
  }
  const rows = audit.data?.map((r) => ({ ...r, action: describe(r.resource), place: scopeOf(r.resource) }))
    .filter((r) => [r.action, r.place, r.actor, r.resource].join(' ').toLowerCase().includes(search.toLowerCase()))
  return <>
    <h2 className="section-title">{t('plugins.auditLog')}</h2>
    <SearchBox label={t('plugins.searchActionsServicesOrUsers')} value={search} onChange={filter} />
    {audit.error ? <Failure error={audit.error} /> : <Table label={t('plugins.auditLog')} columns={[t('common.time'), t('plugins.action'), t('plugins.scope'), t('plugins.user')]}>
      {rows?.map((r) => <tr key={r.id}><td><Time value={r.createdAt} /></td><td title={r.resource}>{r.action}</td><td>{r.place}</td><td>{r.actor}</td></tr>)}
      {rows?.length ? null : <tr><td colSpan={4}>{audit.isPending ? t('common.loading') : t('plugins.noMatchingRecords')}</td></tr>}
    </Table>}
  </>
}

function Platform() {
  const base = '/platform/plugins'
  const { workspace } = useWorkspace()
  const usage = useList<Usage>(base, '/usage', true, 15000)
  const runners = useList<Runner>(base, '/runners', true, 15000)
  const a = useAction(base)
  const { ask, dialog } = useAsk()
  return <div className="wide">
    <Failure error={usage.error} />
    <Table label={t('plugins.workspaceUsage')} columns={[t('plugins.workspace'), t('plugins.used'), t('plugins.quota')]}>
      {usage.data?.map((u) => <tr key={u.workspaceId}>
        <td title={u.workspaceId}>{u.workspaceId === workspace.id ? workspace.name : u.workspaceId.slice(0, 8)}</td>
        <td>{bytes(u.usedBytes)}</td><td>{u.quotaBytes ? bytes(u.quotaBytes) : t('plugins.noLimit2')}</td>
      </tr>)}
    </Table>
    <h2 className="section-title">Runner</h2>
    {a.status}
    <Failure error={runners.error} />
    <Table label="Runner" columns={[t('common.name'), t('plugins.pool'), t('plugins.capacity'), t('common.status'), '']}>
      {runners.data?.map((r) => <tr key={r.id}>
        <td>{r.name}</td><td>{r.poolId}</td><td>{r.capacity}</td><td><Pill tone={r.status === 'online' ? 'ok' : 'warn'}>{runnerStates()[r.status] ?? r.status}</Pill></td>
        <td>{r.status === 'draining' ? null : <button type="button" disabled={a.pending}
          onClick={() => a.act(() => changeState(ask, t('plugins.drainRunner', { name: r.name }), base + '/runners/' + enc(r.id) + '/drain', r.revision))}>{t('plugins.drain')}</button>}</td>
      </tr>)}
      {runners.data?.length ? null : <tr><td colSpan={5}>{runners.isPending ? t('common.loading') : t('plugins.noRunnersAreRegistered')}</td></tr>}
    </Table>
    <details className="step">
      <summary><strong>{t('plugins.registerRunner')}</strong></summary>
      <form onSubmit={(e) => {
        e.preventDefault()
        const form = e.currentTarget
        const data = Object.fromEntries(new FormData(form))
        void a.act(async () => {
          await write<{ id: string }>(base + '/runners', { ...data, capacity: Number(data.capacity) })
          form.reset()
          return live(() => t('plugins.registered', { name: String(data.name) }))
        })
      }}>
        <fieldset disabled={a.pending}>
          <div className="field-pair">
            <label>{t('common.name')}<input name="name" required /></label>
            <label>{t('plugins.platform')}<select name="platform"><option>linux/amd64</option><option>linux/arm64</option></select></label>
            <label>{t('plugins.poolId')}<input name="poolId" required /></label>
            <label>{t('plugins.capacity')}<input name="capacity" type="number" min={1} max={32} required /></label>
          </div>
          <label>{t('plugins.certificateFingerprint')}<input name="fingerprint" required placeholder="sha256:…" /></label>
          <footer><button className="primary">{t('plugins.registerRunner')}</button></footer>
        </fieldset>
      </form>
    </details>
    {dialog}
  </div>
}
