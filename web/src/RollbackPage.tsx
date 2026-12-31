import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, api } from './api'
import type { Rollback, RollbackStatus, RollbackVersion, RollbackVersions } from './contracts'
import { compactId } from './displayText'
import './operations.css'
import { queries, rollbackActive } from './queries'
import { boardUrl, rollbackUrl, useBoardSummary } from './routes'
import { Dialog, Empty, LoadError, Loading, Notice, PipelineLink, Sha, StatusBadge, Time } from './ui'
import { common } from './i18n/common'
import { releases as t } from './i18n/releases'

const rollbackStatuses = (): Record<RollbackStatus, Parameters<typeof StatusBadge>[0]['value']> => ({
  queued: [t.rollbackQueued, 'info'],
  preparing: [t.preparingRollback, 'info'],
  deploying: [t.rollingBack, 'info'],
  succeeded: [t.rolledBack, 'success'],
  unknown: [t.rollbackDeploymentUnverified, 'warning'],
  abandoned: [t.rollbackAbandoned, 'neutral'],
  failed: [t.rollbackFailed, 'danger'],
})

type Operation = { kind: 'create'; version: RollbackVersion } | { kind: 'retry'; rollback: Rollback } | { kind: 'abandon'; rollback: Rollback }

export function RollbackPage() {
  const board = useBoardSummary()
  const client = useQueryClient()
  const [search, setSearch] = useSearchParams()
  const versionCursor = search.get('versions') ?? ''
  const historyCursor = search.get('history') ?? ''
  const abandonId = search.get('abandon') ?? ''
  const versions = useQuery(queries.rollbackVersions(board.workspaceId, board.id, versionCursor))
  // 進行中的退版只會是最新一筆，翻閱舊紀錄時仍以第一頁判斷。
  const recent = useQuery(queries.rollbacks(board.workspaceId, board.id))
  const history = useQuery(queries.rollbacks(board.workspaceId, board.id, historyCursor))
  const stuck = useQuery(queries.publish(board.workspaceId, board.id, abandonId))
  const [operation, setOperation] = useState<Operation>()
  const [reason, setReason] = useState('')
  const [acknowledged, setAcknowledged] = useState(false)
  const latest = recent.data?.items[0]
  const active = recent.data?.items.find(rollbackActive)
  const abandoning = stuck.data?.boardId === board.id && stuck.data.abandonable ? stuck.data : undefined
  const enabled = versions.data?.enabled === true

  const refresh = () => {
    const prefix = queries.board(board.workspaceId, board.id).queryKey
    void client.invalidateQueries({ queryKey: [...prefix, 'rollback'] })
    void client.invalidateQueries({ queryKey: queries.governancePolicy(board.workspaceId, board.id).queryKey })
  }
  // 退版結束時，現行版本與保留狀態會跟著改變。
  const progress = latest ? `${latest.id}:${latest.status}` : ''
  useEffect(() => {
    if (!progress) return
    const prefix = queries.board(board.workspaceId, board.id).queryKey
    void client.invalidateQueries({ queryKey: [...prefix, 'rollback', 'versions'] })
    void client.invalidateQueries({ queryKey: queries.governancePolicy(board.workspaceId, board.id).queryKey })
  }, [client, board.workspaceId, board.id, progress])

  const submit = useMutation({
    mutationFn: (next: Operation) => {
      if (next.kind === 'abandon') return api.abandonRollback(next.rollback.id, reason.trim())
      if (next.kind === 'retry') return api.retryRollback(board.id, next.rollback.id)
      return api.createRollback(board.id, {
        archiveId: next.version.archiveId, reason: reason.trim(), dataCompatibilityAcknowledged: true,
        ...(abandoning ? { abandonPublishId: abandoning.id } : {}),
      })
    },
    onSuccess: () => {
      setOperation(undefined)
      if (abandonId) void client.invalidateQueries({ queryKey: queries.publish(board.workspaceId, board.id, abandonId).queryKey })
      setSearch({}, { replace: true })
      refresh()
    },
    onError: refresh,
  })

  function begin(next: Operation) {
    submit.reset()
    setReason('')
    setAcknowledged(false)
    setOperation(next)
  }

  function pageLink(name: 'versions' | 'history', cursor?: string) {
    const next = new URLSearchParams(search)
    if (cursor) next.set(name, cursor)
    else next.delete(name)
    return `?${next}`
  }

  const base = boardUrl(board.workspaceId, board.id)
  const creating = operation?.kind === 'create'
  const givingUp = operation?.kind === 'abandon'
  const reasonLength = Array.from(reason.trim()).length
  const ready = operation?.kind === 'abandon'
    ? active?.id === operation.rollback.id && active?.status === 'unknown' && reasonLength > 0 && reasonLength <= 500
    : !active && enabled && (!creating || (Boolean(reason.trim()) && acknowledged && !(abandonId && stuck.isPending)))

  return <section className="page-stack" aria-labelledby="rollback-heading">
    <Link className="inline-link back-link" to={`${base}/archives`}><ArrowLeft size={16} aria-hidden="true" />{t.backToReleaseArchive}</Link>
    <div className="section-heading">
      <div><h2 id="rollback-heading">{t.rollback}</h2><p>{t.redeployArtifactThatPreviouslyRan}</p></div>
    </div>
    {versions.data && !enabled ? <Notice tone="info">{t.rollbackIsntEnabledForThis}</Notice> : null}
    {abandoning ? <Notice tone="warning">
      {t.submittingRollbackAlsoAbandonsRelease(compactId(abandoning.id))}
      <p><Link to={rollbackUrl(board.workspaceId, board.id)}>{t.keepThatJob}</Link></p>
    </Notice> : abandonId && !stuck.isPending ? <Notice tone="warning">
      {t.selectedReleaseJobCantBe}
    </Notice> : null}
    {active ? <Notice tone="info">{t.rollbackOfReleaseIsIn(active.releaseKey)}</Notice> : null}

    {versions.isPending ? <Loading label={t.loadingAvailableVersions} />
      : versions.isError ? <LoadError error={versions.error} retry={() => void versions.refetch()} />
      : enabled ? <>
        <CurrentVersions data={versions.data} />
        <section className="page-stack" aria-labelledby="versions-heading">
          <h3 id="versions-heading">{t.availableVersions}</h3>
          {versions.data.items.length ? <div className="table-wrap run-register" role="region" aria-label={t.availableVersionsTable} tabIndex={0}>
            <table>
              <thead><tr>
                <th scope="col">{t.version}</th><th scope="col">{t.releasedAtAndBy}</th><th scope="col">{t.productionTarget}</th>
                <th scope="col">{t.shaAndArtifact}</th><th scope="col">{common.actions}</th>
              </tr></thead>
              <tbody>{versions.data.items.map((version) => <tr key={version.archiveId}>
                <th scope="row"><Link to={`${base}/archives?archive=${encodeURIComponent(version.archiveId)}`}>release/{version.releaseKey}</Link></th>
                <td><div className="cell-stack"><Time value={version.publishedAt} /><span className="muted">{compactId(version.publishedBy)}</span></div></td>
                <td><code>{version.targetEnvironment}</code></td>
                <td><div className="cell-stack"><Sha value={version.sha} /><code title={version.artifactId}>{compactId(version.artifactId)}</code></div></td>
                <td><button className="button" type="button" disabled={Boolean(active) || submit.isPending}
                  onClick={() => begin({ kind: 'create', version })}>{t.rollBackToThisVersion}</button></td>
              </tr>)}</tbody>
            </table>
          </div> : <p className="muted">{versions.data.targets.length
            ? t.noVersionsAreAvailableRollback
            : t.thisBoardHasNoProduction}</p>}
          {versionCursor || versions.data.nextCursor ? <nav className="button-row" aria-label={t.availableVersionsPages}>
            {versionCursor ? <Link className="button" to={pageLink('versions')}>{t.backToLatestVersions}</Link> : null}
            {versions.data.nextCursor ? <Link className="button" to={pageLink('versions', versions.data.nextCursor)}>{t.olderVersions}</Link> : null}
          </nav> : null}
        </section>
      </> : null}

    <section className="page-stack" aria-labelledby="rollback-history-heading">
      <h3 id="rollback-history-heading">{t.rollbackHistory}</h3>
      {history.isPending ? <Loading label={t.loadingRollbackHistory} />
        : history.isError ? <LoadError error={history.error} retry={() => void history.refetch()} />
        : history.data.items.length ? <div className="table-wrap run-register" role="region" aria-label={t.rollbackHistoryTable} tabIndex={0}>
          <table>
            <thead><tr>
              <th scope="col">{t.requestedAtAndBy}</th><th scope="col">{t.versionAndTarget}</th><th scope="col">{t.progress}</th>
              <th scope="col">{t.reasonAndResult}</th><th scope="col">{common.actions}</th>
            </tr></thead>
            <tbody>{history.data.items.map((item) => <tr key={item.id}>
              <th scope="row"><div className="cell-stack"><Time value={item.requestedAt} /><span className="muted">{compactId(item.requestedBy)}</span></div></th>
              <td><div className="cell-stack">
                <span>release/{item.releaseKey} · <Sha value={item.sha} /></span><code>{item.targetEnvironment}</code>
              </div></td>
              <td><span role={item.id === latest?.id ? 'status' : undefined}><StatusBadge
                value={rollbackStatuses()[item.status]} /></span></td>
              <td><div className="cell-stack">
                <span>{t.reason2(item.requestReason)}</span>
                {item.reason ? <span className="muted">{item.reason}</span> : null}
                {item.abandonedReason ? <span>{t.abandonmentReason2(item.abandonedReason)}</span> : null}
                {item.abandonedAt ? <span className="muted"><Time value={item.abandonedAt} /> · {item.abandonedBy}</span> : null}
                {item.pipeline ? <PipelineLink pipeline={item.pipeline} /> : null}
              </div></td>
              <td>{item.status === 'unknown' ? <button className="button" type="button" disabled={submit.isPending}
                onClick={() => begin({ kind: 'abandon', rollback: item })}>{t.abandonRollback}</button> : null}
                {item.retryable && enabled ? <button className="button" type="button" disabled={Boolean(active) || submit.isPending}
                onClick={() => begin({ kind: 'retry', rollback: item })}>{t.retryRollback}</button> : null}</td>
            </tr>)}</tbody>
          </table>
        </div> : <Empty title={t.noRollbackHistory} />}
      {historyCursor || history.data?.nextCursor ? <nav className="button-row" aria-label={t.rollbackHistoryPages}>
        {historyCursor ? <Link className="button" to={pageLink('history')}>{common.backToLatest}</Link> : null}
        {history.data?.nextCursor ? <Link className="button" to={pageLink('history', history.data.nextCursor)}>{common.nextPage}</Link> : null}
      </nav> : null}
    </section>

    {operation ? <Dialog title={givingUp ? t.abandonRollback : creating ? t.confirmRollback : t.retryRollback} busy={submit.isPending} onClose={() => setOperation(undefined)}>
      <form className="form" onSubmit={(event) => {
        event.preventDefault()
        if (ready && !submit.isPending) submit.mutate(operation)
      }}>
        <VersionFacts version={operation.kind === 'create' ? operation.version : operation.rollback} />
        {operation.kind === 'create' ? <>
          <p>{t.rollbackOnlyRedeploysThisVersions}</p>
          {abandoning ? <p>{t.releaseJobWillAlsoBe(compactId(abandoning.id))}</p> : null}
          <label>{t.rollbackReason}
            <textarea required maxLength={500} rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label>
          <label className="checkbox-label">
            <input type="checkbox" required checked={acknowledged} onChange={(event) => setAcknowledged(event.target.checked)} />
            {t.iveCheckedThatOldVersion}
          </label>
        </> : givingUp ? <>
          <p>{t.checkProductionManuallyFirstAbandoning}</p>
          <label>{t.abandonmentReason1500Characters}
            <textarea required rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label>
          {reasonLength > 500 ? <Notice tone="danger">{t.abandonmentReasonIsLongerThan}</Notice> : null}
          {active?.status !== 'unknown' || active.id !== operation.rollback.id
            ? <Notice tone="warning">{t.rollbackStatusHasChangedClose}</Notice> : null}
        </> : <p>{t.startNewDeploymentAttemptWith}</p>}
        {submit.error ? <Notice tone="danger">
          {submit.error.message}
          {submit.error instanceof ApiError && submit.error.code === 'release_publishing'
            ? t.resolveItOnBatchsRelease : null}
        </Notice> : null}
        <div className="form-actions">
          <button className="button" type="button" autoFocus disabled={submit.isPending} onClick={() => setOperation(undefined)}>{common.cancel}</button>
          <button className="button primary" disabled={!ready || submit.isPending}>
            {submit.isPending ? common.submitting : givingUp ? t.confirmAbandonment2 : creating ? t.confirmRollback : t.confirmRetry}
          </button>
        </div>
      </form>
    </Dialog> : null}
  </section>
}

function CurrentVersions({ data }: { data: RollbackVersions }) {
  if (!data.targets.length) return null
  return <section className="surface section-stack" aria-labelledby="current-heading">
    <h3 id="current-heading">{t.currentProductionVersion}</h3>
    {data.targets.map(({ targetEnvironment, current }) => <dl className="facts" key={targetEnvironment}>
      <div><dt>{t.productionTarget}</dt><dd><code>{targetEnvironment}</code></dd></div>
      {current ? <>
        <div><dt>{t.version}</dt><dd>release/{current.releaseKey}</dd></div>
        <div><dt>SHA</dt><dd><Sha value={current.sha} /></dd></div>
        <div><dt>{common.artifact}</dt><dd><code title={current.artifactId}>{compactId(current.artifactId)}</code></dd></div>
        <div><dt>{common.deployedAt}</dt><dd><Time value={current.deployedAt} /></dd></div>
      </> : <div><dt>{t.version}</dt><dd>{t.cantBeVerifiedNowLast}</dd></div>}
    </dl>)}
  </section>
}

function VersionFacts({ version }: { version: Pick<RollbackVersion, 'releaseKey' | 'targetEnvironment' | 'sha' | 'artifactId'> }) {
  return <dl className="facts">
    <div><dt>{t.version}</dt><dd>release/{version.releaseKey}</dd></div>
    <div><dt>{t.productionTarget}</dt><dd><code>{version.targetEnvironment}</code></dd></div>
    <div><dt>SHA</dt><dd><Sha value={version.sha} full /></dd></div>
    <div><dt>{common.artifact}</dt><dd><code title={version.artifactId}>{compactId(version.artifactId)}</code></dd></div>
  </dl>
}
