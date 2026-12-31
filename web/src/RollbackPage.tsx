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
import { serverText, t } from './i18n'

const rollbackStatuses = (): Record<RollbackStatus, Parameters<typeof StatusBadge>[0]['value']> => ({
  queued: [t('releases.rollbackQueued'), 'info'],
  preparing: [t('releases.preparingRollback'), 'info'],
  deploying: [t('releases.rollingBack'), 'info'],
  succeeded: [t('releases.rolledBack'), 'success'],
  unknown: [t('releases.rollbackDeploymentUnverified'), 'warning'],
  abandoned: [t('releases.rollbackAbandoned'), 'neutral'],
  failed: [t('releases.rollbackFailed'), 'danger'],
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
    <Link className="inline-link back-link" to={`${base}/archives`}><ArrowLeft size={16} aria-hidden="true" />{t('releases.backToReleaseArchive')}</Link>
    <div className="section-heading">
      <div><h2 id="rollback-heading">{t('releases.rollback')}</h2><p>{t('releases.redeployArtifactThatPreviouslyRan')}</p></div>
    </div>
    {versions.data && !enabled ? <Notice tone="info">{t('releases.rollbackIsntEnabledForThis')}</Notice> : null}
    {abandoning ? <Notice tone="warning">
      {t('releases.submittingRollbackAlsoAbandonsRelease', { id: compactId(abandoning.id) })}
      <p><Link to={rollbackUrl(board.workspaceId, board.id)}>{t('releases.keepThatJob')}</Link></p>
    </Notice> : abandonId && !stuck.isPending ? <Notice tone="warning">
      {t('releases.selectedReleaseJobCantBe')}
    </Notice> : null}
    {active ? <Notice tone="info">{t('releases.rollbackOfReleaseIsIn', { releaseKey: active.releaseKey })}</Notice> : null}

    {versions.isPending ? <Loading label={t('releases.loadingAvailableVersions')} />
      : versions.isError ? <LoadError error={versions.error} retry={() => void versions.refetch()} />
      : enabled ? <>
        <CurrentVersions data={versions.data} />
        <section className="page-stack" aria-labelledby="versions-heading">
          <h3 id="versions-heading">{t('releases.availableVersions')}</h3>
          {versions.data.items.length ? <div className="table-wrap run-register" role="region" aria-label={t('releases.availableVersionsTable')} tabIndex={0}>
            <table>
              <thead><tr>
                <th scope="col">{t('releases.version')}</th><th scope="col">{t('releases.releasedAtAndBy')}</th><th scope="col">{t('releases.productionTarget')}</th>
                <th scope="col">{t('releases.shaAndArtifact')}</th><th scope="col">{t('common.actions')}</th>
              </tr></thead>
              <tbody>{versions.data.items.map((version) => <tr key={version.archiveId}>
                <th scope="row"><Link to={`${base}/archives?archive=${encodeURIComponent(version.archiveId)}`}>release/{version.releaseKey}</Link></th>
                <td><div className="cell-stack"><Time value={version.publishedAt} /><span className="muted">{compactId(version.publishedBy)}</span></div></td>
                <td><code>{version.targetEnvironment}</code></td>
                <td><div className="cell-stack"><Sha value={version.sha} /><code title={version.artifactId}>{compactId(version.artifactId)}</code></div></td>
                <td><button className="button" type="button" disabled={Boolean(active) || submit.isPending}
                  onClick={() => begin({ kind: 'create', version })}>{t('releases.rollBackToThisVersion')}</button></td>
              </tr>)}</tbody>
            </table>
          </div> : <p className="muted">{versions.data.targets.length
            ? t('releases.noVersionsAreAvailableRollback')
            : t('releases.thisBoardHasNoProduction')}</p>}
          {versionCursor || versions.data.nextCursor ? <nav className="button-row" aria-label={t('releases.availableVersionsPages')}>
            {versionCursor ? <Link className="button" to={pageLink('versions')}>{t('releases.backToLatestVersions')}</Link> : null}
            {versions.data.nextCursor ? <Link className="button" to={pageLink('versions', versions.data.nextCursor)}>{t('releases.olderVersions')}</Link> : null}
          </nav> : null}
        </section>
      </> : null}

    <section className="page-stack" aria-labelledby="rollback-history-heading">
      <h3 id="rollback-history-heading">{t('releases.rollbackHistory')}</h3>
      {history.isPending ? <Loading label={t('releases.loadingRollbackHistory')} />
        : history.isError ? <LoadError error={history.error} retry={() => void history.refetch()} />
        : history.data.items.length ? <div className="table-wrap run-register" role="region" aria-label={t('releases.rollbackHistoryTable')} tabIndex={0}>
          <table>
            <thead><tr>
              <th scope="col">{t('releases.requestedAtAndBy')}</th><th scope="col">{t('releases.versionAndTarget')}</th><th scope="col">{t('releases.progress')}</th>
              <th scope="col">{t('releases.reasonAndResult')}</th><th scope="col">{t('common.actions')}</th>
            </tr></thead>
            <tbody>{history.data.items.map((item) => <tr key={item.id}>
              <th scope="row"><div className="cell-stack"><Time value={item.requestedAt} /><span className="muted">{compactId(item.requestedBy)}</span></div></th>
              <td><div className="cell-stack">
                <span>release/{item.releaseKey} · <Sha value={item.sha} /></span><code>{item.targetEnvironment}</code>
              </div></td>
              <td><span role={item.id === latest?.id ? 'status' : undefined}><StatusBadge
                value={rollbackStatuses()[item.status]} /></span></td>
              <td><div className="cell-stack">
                <span>{t('releases.reason2', { requestReason: item.requestReason })}</span>
                {item.reason ? <span className="muted">{serverText(item)}</span> : null}
                {item.abandonedReason ? <span>{t('releases.abandonmentReason2', { abandonedReason: item.abandonedReason })}</span> : null}
                {item.abandonedAt ? <span className="muted"><Time value={item.abandonedAt} /> · {item.abandonedBy}</span> : null}
                {item.pipeline ? <PipelineLink pipeline={item.pipeline} /> : null}
              </div></td>
              <td>{item.status === 'unknown' ? <button className="button" type="button" disabled={submit.isPending}
                onClick={() => begin({ kind: 'abandon', rollback: item })}>{t('releases.abandonRollback')}</button> : null}
                {item.retryable && enabled ? <button className="button" type="button" disabled={Boolean(active) || submit.isPending}
                onClick={() => begin({ kind: 'retry', rollback: item })}>{t('releases.retryRollback')}</button> : null}</td>
            </tr>)}</tbody>
          </table>
        </div> : <Empty title={t('releases.noRollbackHistory')} />}
      {historyCursor || history.data?.nextCursor ? <nav className="button-row" aria-label={t('releases.rollbackHistoryPages')}>
        {historyCursor ? <Link className="button" to={pageLink('history')}>{t('common.backToLatest')}</Link> : null}
        {history.data?.nextCursor ? <Link className="button" to={pageLink('history', history.data.nextCursor)}>{t('common.nextPage')}</Link> : null}
      </nav> : null}
    </section>

    {operation ? <Dialog title={givingUp ? t('releases.abandonRollback') : creating ? t('releases.confirmRollback') : t('releases.retryRollback')} busy={submit.isPending} onClose={() => setOperation(undefined)}>
      <form className="form" onSubmit={(event) => {
        event.preventDefault()
        if (ready && !submit.isPending) submit.mutate(operation)
      }}>
        <VersionFacts version={operation.kind === 'create' ? operation.version : operation.rollback} />
        {operation.kind === 'create' ? <>
          <p>{t('releases.rollbackOnlyRedeploysThisVersions')}</p>
          {abandoning ? <p>{t('releases.releaseJobWillAlsoBe', { id: compactId(abandoning.id) })}</p> : null}
          <label>{t('releases.rollbackReason')}
            <textarea required maxLength={500} rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label>
          <label className="checkbox-label">
            <input type="checkbox" required checked={acknowledged} onChange={(event) => setAcknowledged(event.target.checked)} />
            {t('releases.iveCheckedThatOldVersion')}
          </label>
        </> : givingUp ? <>
          <p>{t('releases.checkProductionManuallyFirstAbandoning')}</p>
          <label>{t('releases.abandonmentReason1500Characters')}
            <textarea required rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label>
          {reasonLength > 500 ? <Notice tone="danger">{t('releases.abandonmentReasonIsLongerThan')}</Notice> : null}
          {active?.status !== 'unknown' || active.id !== operation.rollback.id
            ? <Notice tone="warning">{t('releases.rollbackStatusHasChangedClose')}</Notice> : null}
        </> : <p>{t('releases.startNewDeploymentAttemptWith')}</p>}
        {submit.error ? <Notice tone="danger">
          {submit.error.message}
          {submit.error instanceof ApiError && submit.error.code === 'release_publishing'
            ? t('releases.resolveItOnBatchsRelease') : null}
        </Notice> : null}
        <div className="form-actions">
          <button className="button" type="button" autoFocus disabled={submit.isPending} onClick={() => setOperation(undefined)}>{t('common.cancel')}</button>
          <button className="button primary" disabled={!ready || submit.isPending}>
            {submit.isPending ? t('common.submitting') : givingUp ? t('releases.confirmAbandonment2') : creating ? t('releases.confirmRollback') : t('releases.confirmRetry')}
          </button>
        </div>
      </form>
    </Dialog> : null}
  </section>
}

function CurrentVersions({ data }: { data: RollbackVersions }) {
  if (!data.targets.length) return null
  return <section className="surface section-stack" aria-labelledby="current-heading">
    <h3 id="current-heading">{t('releases.currentProductionVersion')}</h3>
    {data.targets.map(({ targetEnvironment, current }) => <dl className="facts" key={targetEnvironment}>
      <div><dt>{t('releases.productionTarget')}</dt><dd><code>{targetEnvironment}</code></dd></div>
      {current ? <>
        <div><dt>{t('releases.version')}</dt><dd>release/{current.releaseKey}</dd></div>
        <div><dt>SHA</dt><dd><Sha value={current.sha} /></dd></div>
        <div><dt>{t('common.artifact')}</dt><dd><code title={current.artifactId}>{compactId(current.artifactId)}</code></dd></div>
        <div><dt>{t('common.deployedAt')}</dt><dd><Time value={current.deployedAt} /></dd></div>
      </> : <div><dt>{t('releases.version')}</dt><dd>{t('releases.cantBeVerifiedNowLast')}</dd></div>}
    </dl>)}
  </section>
}

function VersionFacts({ version }: { version: Pick<RollbackVersion, 'releaseKey' | 'targetEnvironment' | 'sha' | 'artifactId'> }) {
  return <dl className="facts">
    <div><dt>{t('releases.version')}</dt><dd>release/{version.releaseKey}</dd></div>
    <div><dt>{t('releases.productionTarget')}</dt><dd><code>{version.targetEnvironment}</code></dd></div>
    <div><dt>SHA</dt><dd><Sha value={version.sha} full /></dd></div>
    <div><dt>{t('common.artifact')}</dt><dd><code title={version.artifactId}>{compactId(version.artifactId)}</code></dd></div>
  </dl>
}
