import { useState } from 'react'
import { Link } from 'react-router'
import { useWorkspace, boardName, workspaceUrl } from '../routes'
import { Dialog, Loading, Time } from '../ui'
import { enc, useList, useRead, write, type PanelProps } from './api'
import { runnerStates, type Runner } from './Assets'
import { bytes, changeState, closeDialog, Details, Failure, Heading, Pill, SearchBox, Table, useAction, useAsk } from './Shared'
import { live } from '../i18n'
import { common } from '../i18n/common'
import { plugins as t } from '../i18n/plugins'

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
const days = (): Record<string, string> => t.days
const resources = (): Record<string, string> => t.resources
const reasons = (): Record<string, string> => t.reasons
const verbs: [RegExp, () => string][] = [
  [/\/flows\/[^/]+\/[^/]+\/validate$/, () => t.checkFlow], [/\/flows\/[^/]+\/[^/]+\/test$/, () => t.testFlowInIsolation], [/\/flows\/[^/]+\/[^/]+\/runs$/, () => t.runPluginsManually],
  [/^PUT .*\/flows\//, () => t.saveFlow], [/^PUT .*\/defaults\//, () => t.updateBoardDefaults],
  [/\/drafts\/[^/]+\/validate$/, () => t.checkComponentDraft], [/\/drafts\/[^/]+\/publish$/, () => t.publishComponent], [/\/drafts\/[^/]+\/test$/, () => t.testComponentDraft],
  [/^PUT .*\/drafts\//, () => t.saveComponentDraft], [/^POST .*\/templates$/, () => t.createComponentDraft], [/\/versions\/[^/]+\/disable$/, () => t.disableComponentVersion],
  [/\/images\/[^/]+\/approve$/, () => t.approveImage], [/\/images\/[^/]+\/lock$/, () => t.changeImageLock], [/^POST .*\/images$/, () => t.addImage],
  [/\/credentials\/[^/]+\/revoke$/, () => t.revokeCredential2], [/\/credentials/, () => t.updateCredentialReference], [/\/runner-bindings$/, () => t.bindRunner], [/\/grants$/, () => t.updatePluginPermissions],
  [/\/retention$/, () => t.changeRetentionPolicy], [/\/cleanup\/preview$/, () => t.previewCleanup], [/\/cleanup\/execute$/, () => t.runCleanup],
  [/\/runs\/[^/]+\/retry$/, () => t.retryPlugins], [/\/runs\/[^/]+\/cancel$/, () => t.cancelRun], [/\/runs\/[^/]+\/reconcile$/, () => t.verifyDeliveryResult], [/\/outputs\/[^/]+\/lock$/, () => t.changeReportRetention],
]
const describe = (resource: string) => verbs.find(([pattern]) => pattern.test(resource))?.[1]() ?? resource

export function Operations({ base, workspace, caps }: PanelProps) {
  const usage = useRead<Usage>(base, '/usage', caps.manage, 15000)
  const retention = useRead<Policy>(base, '/retention', caps.manage)
  const [panel, open] = useState<'policy' | 'platform'>()
  const [preview, set] = useState<Preview>()
  const [job, start] = useState('')
  const a = useAction(base)
  if (!caps.manage) return <p className="empty-note">{t.youDontHavePermissionToManageStorage}</p>
  const policy = retention.data
  const u = usage.data
  const total = u ? u.usedBytes + (u.reservedBytes ?? 0) : 0
  const limited = !!u && u.quotaBytes > 0
  const percent = limited ? (100 * total) / u.quotaBytes : 0
  const parts: [string, number][] = u ? [
    [t.dockerImages, u.imageBytes ?? 0], [t.sourceCache, u.sourceBytes ?? 0], [t.pluginOutputs, u.outputBytes ?? 0],
    [t.runLogs, u.logBytes ?? 0], [t.reservedForRuns, u.reservedBytes ?? 0],
  ] : []
  const scale = limited ? u.quotaBytes : Math.max(total, 1)
  return <>
    <Heading page title={t.storageAndCleanup} note={t.cleanupOnlyAffectsCopiesStored}>
      <Link className="button" to={workspaceUrl(workspace) + '/plugins/images'}>{t.manageImages}</Link>
      {caps.platform ? <button type="button" aria-haspopup="dialog" onClick={() => open('platform')}>{t.platformOverview}</button> : null}
      <button type="button" aria-haspopup="dialog" disabled={!policy} onClick={() => open('policy')}>{t.changePolicy}</button>
      <button type="button" className="primary" disabled={!policy || a.pending} onClick={() => a.act(async () => {
        set(await write<Preview>(base + '/cleanup/preview', { expectedRevision: policy!.revision }))
        return null
      })}>{t.previewCleanup}</button>
    </Heading>
    {a.status}
    {job ? <CleanupJob base={base} id={job} /> : null}
    {usage.error ? <Failure error={usage.error} /> : u ? <section className="card" aria-label={t.storageUsage}>
      <h2 className="section-title">{t.usage(bytes(u.usedBytes), limited ? bytes(u.quotaBytes) : t.noLimit)}<Pill tone={percent >= 95 ? 'bad' : percent >= 80 ? 'warn' : 'ok'}>
        {percent >= 95 ? t.newPluginResourcesPaused : percent >= 80 ? t.storageRunningLow : t.storageOk}</Pill></h2>
      <div className="bar" role="img" aria-label={limited ? t.usedIncludingReservations(percent.toFixed(1)) : t.usageByType}>
        {parts.map(([name, size], i) => size ? <i key={name} data-part={i} style={{ width: `${(100 * size) / scale}%` }} /> : null)}
      </div>
      <div className="actions legend">{parts.map(([name, size], i) => <span key={name}><b data-part={i} aria-hidden="true" />{name} {bytes(size)}</span>)}</div>
    </section> : <Loading label={t.loadingStorageUsage} />}
    <h2 className="section-title">{t.retentionPolicy}</h2>
    <p>{t.huskyWarnsAt80And}</p>
    {retention.error ? <Failure error={retention.error} /> : policy ? <Table label={t.retentionPolicy} columns={[t.resource, t.setting]}>
      {Object.entries(days()).filter(([k]) => k in policy).map(([k, label]) => <tr key={k}><td>{label}</td><td>{policy[k]}</td></tr>)}
      <tr><td>{t.workspaceQuota}</td><td>{policy.quotaBytes ? bytes(policy.quotaBytes) : t.noLimit2}</td></tr>
      <tr><td>{t.timeZone}</td><td>{policy.timeZone ?? '—'}</td></tr>
    </Table> : null}
    <AuditLog base={base} />
    {panel === 'policy' && policy ? <PolicyDialog base={base} policy={policy} platform={caps.platform} onClose={() => open(undefined)} /> : null}
    {panel === 'platform' ? <Dialog title={t.platformOverviewAdminView} onClose={() => open(undefined)}><Platform /></Dialog> : null}
    {preview && policy ? <CleanupDialog base={base} preview={preview} revision={policy.revision} onStarted={start} onClose={() => set(undefined)} /> : null}
  </>
}

function PolicyDialog({ base, policy: current, platform, onClose }: { base: string; policy: Policy; platform: boolean; onClose: () => void }) {
  const [policy] = useState(current)
  const { act, status, pending } = useAction(base)
  const quota = policy.quotaBytes / gib
  return <Dialog title={t.cleanupPolicy} busy={pending} onClose={onClose}>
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
        return live(() => t.saved)
      })
    }}>
      {status}
      <fieldset disabled={pending}>
        {Object.entries(days()).filter(([k]) => k in policy).map(([k, label]) => <label key={k}>{label}
          <input name={k} type="number" min={1} max={3650} required defaultValue={policy[k]} /></label>)}
        <label>{t.workspaceQuotaGb(platform ? '' : t.setByPlatformAdmin)}<input name="quota" type="number" min={0} step="any" required disabled={!platform} defaultValue={quota} /></label>
        <label>{t.timeZone}<input name="timeZone" required defaultValue={policy.timeZone} /></label>
        <footer><button type="button" onClick={closeDialog}>{common.cancel}</button><button className="primary">{common.save}</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function ResourceTable({ label, rows }: { label: string; rows: Resource[] }) {
  return <Table label={label} columns={[t.item, t.size, common.status]}>{rows.map((r) => <tr key={r.kind + r.id}>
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
  return <Dialog title={t.cleanupPreview} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      void act(async () => {
        const res = await write<{ id?: string; operationId?: string; cleanupId?: string }>(base + '/cleanup/execute',
          { previewId: preview.previewId, expectedRevision: revision })
        onStarted(res.cleanupId || res.id || res.operationId || '')
        onClose()
        return live(() => t.cleanupStarted)
      })
    }}>
      <p>{t.onlyHuskyCopiesAreCleaned}</p>
      {status}
      {preview.included.length ? <ResourceTable label={t.itemsToCleanUp} rows={preview.included} /> : <p className="empty-note">{t.noExpiredItems}</p>}
      {preview.excluded.length ? <details className="step"><summary><strong>{t.itemCountKept(preview.excluded.length)}</strong></summary>
        <ResourceTable label={t.itemsKept} rows={preview.excluded} /></details> : null}
      <footer>
        <button type="button" disabled={pending} onClick={closeDialog}>{common.close}</button>
        {preview.included.length ? <button className="primary" disabled={pending}>{t.cleanUpAndFree(bytes(preview.reclaimableBytes))}</button> : null}
      </footer>
    </form>
  </Dialog>
}

function CleanupJob({ base, id }: { base: string; id: string }) {
  const q = useRead<{ status?: string; reclaimedBytes?: number }>(base, '/cleanup/' + enc(id), true, 5000)
  if (q.error) return <Failure error={q.error} />
  const state = q.data?.status
  return <div className="message ok" role="status"><div>
    {state === 'completed' || state === 'succeeded' ? t.cleanupFinished : state === 'failed' ? t.cleanupFailedCheckCleanupResults : t.cleanupInProgress}
    <Details title={t.cleanupResults} data={q.data} />
  </div></div>
}

function AuditLog({ base }: { base: string }) {
  const audit = useList<Audit>(base, '/audit')
  const { boards } = useWorkspace()
  const [search, filter] = useState('')
  const scopeOf = (resource: string) => {
    const board = boards.find((b) => resource.includes('/boards/' + b.id + '/'))
    return board ? boardName(board) : t.workspace
  }
  const rows = audit.data?.map((r) => ({ ...r, action: describe(r.resource), place: scopeOf(r.resource) }))
    .filter((r) => [r.action, r.place, r.actor, r.resource].join(' ').toLowerCase().includes(search.toLowerCase()))
  return <>
    <h2 className="section-title">{t.auditLog}</h2>
    <SearchBox label={t.searchActionsServicesOrUsers} value={search} onChange={filter} />
    {audit.error ? <Failure error={audit.error} /> : <Table label={t.auditLog} columns={[common.time, t.action, t.scope, t.user]}>
      {rows?.map((r) => <tr key={r.id}><td><Time value={r.createdAt} /></td><td title={r.resource}>{r.action}</td><td>{r.place}</td><td>{r.actor}</td></tr>)}
      {rows?.length ? null : <tr><td colSpan={4}>{audit.isPending ? common.loading : t.noMatchingRecords}</td></tr>}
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
    <Table label={t.workspaceUsage} columns={[t.workspace, t.used, t.quota]}>
      {usage.data?.map((u) => <tr key={u.workspaceId}>
        <td title={u.workspaceId}>{u.workspaceId === workspace.id ? workspace.name : u.workspaceId.slice(0, 8)}</td>
        <td>{bytes(u.usedBytes)}</td><td>{u.quotaBytes ? bytes(u.quotaBytes) : t.noLimit2}</td>
      </tr>)}
    </Table>
    <h2 className="section-title">Runner</h2>
    {a.status}
    <Failure error={runners.error} />
    <Table label="Runner" columns={[common.name, t.pool, t.capacity, common.status, '']}>
      {runners.data?.map((r) => <tr key={r.id}>
        <td>{r.name}</td><td>{r.poolId}</td><td>{r.capacity}</td><td><Pill tone={r.status === 'online' ? 'ok' : 'warn'}>{runnerStates()[r.status] ?? r.status}</Pill></td>
        <td>{r.status === 'draining' ? null : <button type="button" disabled={a.pending}
          onClick={() => a.act(() => changeState(ask, t.drainRunner(r.name), base + '/runners/' + enc(r.id) + '/drain', r.revision))}>{t.drain}</button>}</td>
      </tr>)}
      {runners.data?.length ? null : <tr><td colSpan={5}>{runners.isPending ? common.loading : t.noRunnersAreRegistered}</td></tr>}
    </Table>
    <details className="step">
      <summary><strong>{t.registerRunner}</strong></summary>
      <form onSubmit={(e) => {
        e.preventDefault()
        const form = e.currentTarget
        const data = Object.fromEntries(new FormData(form))
        void a.act(async () => {
          await write<{ id: string }>(base + '/runners', { ...data, capacity: Number(data.capacity) })
          form.reset()
          return live(() => t.registered(String(data.name)))
        })
      }}>
        <fieldset disabled={a.pending}>
          <div className="field-pair">
            <label>{common.name}<input name="name" required /></label>
            <label>{t.platform}<select name="platform"><option>linux/amd64</option><option>linux/arm64</option></select></label>
            <label>{t.poolId}<input name="poolId" required /></label>
            <label>{t.capacity}<input name="capacity" type="number" min={1} max={32} required /></label>
          </div>
          <label>{t.certificateFingerprint}<input name="fingerprint" required placeholder="sha256:…" /></label>
          <footer><button className="primary">{t.registerRunner}</button></footer>
        </fieldset>
      </form>
    </details>
    {dialog}
  </div>
}
