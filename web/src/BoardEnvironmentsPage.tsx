import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Server } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { overviewQuery } from './controlCenterQueries'
import type { Target } from './controlCenterContracts'
import { compactId } from './displayText'
import type { BoardSummary } from './contracts'
import { DeploymentVersionTickets } from './DeploymentVersionTickets'
import { batchesByTarget } from './lineBoard'
import { queries } from './queries'
import { RollbackEntry } from './RollbackNotices'
import { boardUrl, runUrl, useBoardSummary } from './routes'
import { TargetDetails } from './TargetPanel'
import { TargetSettingsDialog } from './TargetSettingsDialog'
import { Empty, HotfixBadge, LoadError, Loading, Notice, PipelineLink, Sha, Time } from './ui'
import './board-environments.css'
import { t } from './i18n'

const legacyProduction = '@legacy-prod'
const localTracking = 'LOCAL'

export function BoardEnvironmentsPage() {
  const board = useBoardSummary()
  const [search, setSearch] = useSearchParams()
  const [editingId, setEditingId] = useState<string>()
  const targetId = search.get('target') ?? ''
  const lines = useQuery(queries.lines(board.workspaceId, board.id))
  const base = boardUrl(board.workspaceId, board.id)
  const data = lines.data
  const unboundProduction = data?.lines.some(({ stages }) => stages.some(({ kind, targetId }) => kind === 'release' && !targetId))
  const showProduction = unboundProduction || targetId === legacyProduction
  const target = data?.targets.find(({ id }) => id === targetId)
  const isLocal = targetId === localTracking
  const missingTarget = Boolean(targetId && !target && targetId !== legacyProduction && !isLocal)
  const editingTarget = !targetId || targetId === editingId ? data?.targets.find(({ id }) => id === editingId) : undefined
  // 總覽一次回傳所有目標的現行版本。讀取失敗時仍可展開各目標取得明細。
  const overview = useQuery({ ...overviewQuery(board.workspaceId), enabled: !targetId })
  const current = useMemo(() => new Map(overview.data?.rows.find(({ boardId }) => boardId === board.id)?.cells
    .flatMap((cell) => cell.targets.map((item) => [item.targetId, { item, tickets: cell.targets.length === 1 ? cell.totalTickets : null }] as const))), [overview.data, board.id])
  const batches = useMemo(() => data && batchesByTarget(data), [data])

  function selectTarget(value: string) {
    setEditingId(undefined)
    const next = new URLSearchParams(search)
    if (value) next.set('target', value)
    else next.delete('target')
    setSearch(next)
  }

  return <section className="page-stack board-environments" aria-labelledby="environments-heading">
    <div className="sheet">
      <div className="sheet-bar">
        <h2 id="environments-heading"><Server size={18} aria-hidden="true" />{t('environments.environments')}</h2>
        <div className="button-row">
          <RollbackEntry workspaceId={board.workspaceId} boardId={board.id} />
          <Link className="button" to={`${base}/archives`}>{t('environments.viewReleaseArchive')}</Link>
          {data && !lines.isError ? <label className="environment-filter"><span className="visually-hidden">{t('common.deploymentTarget')}</span>
        <select value={targetId} onChange={(event) => selectTarget(event.target.value)}>
          <option value="">{t('environments.allTargets')}</option>
          <option value={localTracking}>LOCAL</option>
          {missingTarget ? <option value={targetId} disabled>{t('environments.deploymentTargetNotFound')}</option> : null}
          {data.targets.map((target) => <option key={target.id} value={target.id}>
            {target.name === target.environment ? target.name : `${target.name} · ${target.environment}`}
          </option>)}
          {showProduction ? <option value={legacyProduction}>{t('environments.productionReleases')}</option> : null}
        </select>
      </label> : null}
        </div>
      </div>
    {lines.isPending ? <Loading label={t('common.loadingDeploymentTargets')} /> : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void lines.refetch()} /> : null}
    {data && !lines.isError ? <>
      {missingTarget ? <Notice tone="warning">{t('environments.deploymentTargetNotFoundSelect')}</Notice> : null}
      {!data.targets.length && !showProduction && !targetId ? <Empty title={t('environments.noPhysicalDeploymentTargets')}>
        {t('environments.addTargetInReleaseLine')}
      </Empty> : null}
      {isLocal ? <Empty title={t('environments.localBranchTracking')}>
        <p>{t('environments.ticketsWaitInLocalUntil')}</p>
        <Link to={base}>{t('environments.backToServiceBoard')}</Link>
      </Empty> : null}
      {(targetId ? target ? [target] : [] : data.targets).map((item) => {
        const group = batches?.get(item.id)
        const releaseGroups = [
          { title: t('environments.acceptanceBatches'), items: group?.verification ?? [] },
          { title: t('environments.productionReleaseBatches'), items: group?.release ?? [] },
        ]
        return <TargetRecord key={item.id + (targetId ? '/selected' : '')} title={item.name} environment={item.environment} initiallyOpen={Boolean(targetId)}
          state={current.get(item.id)}>
          <TargetDetails board={board} target={item} data={data} onSettings={() => setEditingId(item.id)}
            renderVersion={(runId, sha) => <DeploymentVersionTickets key={`${runId}/${sha}`} board={board} runId={runId} sha={sha} />} />
          {releaseGroups.map(({ title, items }) => items.length ? <section className="section-stack" key={title}>
            <h3>{title}</h3>
            <ul className="release-batch-links">{items.map((batch) => <li key={batch.id}>
              <Link to={`${base}/releases/${encodeURIComponent(batch.id)}`}>release/{batch.releaseKey}</Link>
              {batch.priority === 'hotfix' ? <> <HotfixBadge /></> : null}
            </li>)}</ul>
          </section> : null)}
        </TargetRecord>
      })}
      {showProduction && (!targetId || targetId === legacyProduction) ? <TargetRecord
        key={targetId || 'production'} title={t('environments.productionReleases')} initiallyOpen={targetId === legacyProduction}>
        <ProductionArchive board={board} />
      </TargetRecord> : null}
    </> : null}
    </div>
    {data && editingTarget ? <TargetSettingsDialog key={editingTarget.id} board={board} data={data}
      target={editingTarget} onClose={() => setEditingId(undefined)} /> : null}
  </section>
}

const targetStates = (): Record<Target['state'], [string, string]> => ({
  empty: [t('common.noDeployment'), ''], confirmed: [t('environments.deployed'), 'success'], deploying: [t('common.deploying'), 'info'], unknown: [t('common.unverified'), 'warning'],
})

function TargetRecord({ title, environment, state, initiallyOpen, children }: {
  title: string
  state?: { item: Target; tickets: number | null }
  environment?: string
  initiallyOpen: boolean
  children: ReactNode
}) {
  const [open, setOpen] = useState(initiallyOpen)
  const version = state?.item.current
  const status = state && targetStates()[state.item.state]
  return <details className="sheet-row environment-record" open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>
      <span><strong>{title}</strong>{environment && environment !== title ? <small>{environment}</small> : null}</span>
      <span>{version ? <><code title={version.sha}>{version.label || version.sha.slice(0, 12)}</code>
        <small>{t('common.build2', { runId: compactId(version.runId) })}</small></> : null}</span>
      <span>{status ? <span className="state-dot" data-tone={status[1]}>{status[0]}</span> : null}</span>
      <span className="muted">{state?.tickets != null ? t('environments.ticketCount', { count: state.tickets }) : null}</span>
      <ChevronRight className="row-chevron" size={16} aria-hidden="true" />
    </summary>
    {open ? <div className="environment-record-body section-stack">{children}</div> : null}
  </details>
}

function ProductionArchive({ board }: { board: BoardSummary }) {
  const list = useQuery(queries.archivePage(board.workspaceId, board.id, ''))
  const id = list.isSuccess ? list.data.items[0]?.id : undefined
  const detail = useQuery({ ...queries.archive(board.workspaceId, board.id, id ?? ''), enabled: Boolean(id) })
  if (list.isPending || (id && detail.isPending)) return <Loading label={t('environments.loadingLatestReleaseArchive')} />
  if (list.isError) return <LoadError error={list.error} retry={() => void list.refetch()} />
  if (detail.isError) return <LoadError error={detail.error} retry={() => void detail.refetch()} />
  const archive = detail.data
  if (!archive) return <p className="muted">{t('environments.noReleaseArchives')}</p>
  const deployment = archive.productionDeployment
  return <div className="section-stack">
    <h3>{t('environments.latestReleaseArchiveRelease', { releaseKey: archive.releaseKey })}</h3>
    {deployment ? <dl className="facts">
      <div><dt>{t('common.gitlabEnvironment')}</dt><dd>{deployment.environment}</dd></div>
      <div><dt>{t('common.build')}</dt><dd><Link to={runUrl(board.workspaceId, board.id, archive.runId)}>#{archive.runId}</Link></dd></div>
      <div><dt>{t('environments.versionSha')}</dt><dd><Sha value={deployment.sha} full /></dd></div>
      <div><dt>{t('common.deployedAt')}</dt><dd><Time value={deployment.deployedAt} /></dd></div>
      <div><dt>{t('common.artifact')}</dt><dd><code>{deployment.artifactId}</code></dd></div>
      <div><dt>CI/CD</dt><dd><PipelineLink pipeline={deployment.pipeline} /></dd></div>
    </dl> : <p className="muted">{t('environments.thisArchiveHasNoProduction')}</p>}
    <Link to={`${boardUrl(board.workspaceId, board.id)}/archives?${new URLSearchParams({ archive: archive.id })}`}>
      {t('environments.viewArchivedTicketsAndRelease')}
    </Link>
  </div>
}
