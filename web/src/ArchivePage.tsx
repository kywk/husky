import { compactId } from './displayText'
import './operations.css'
import { CursorPagination } from './CursorPagination'
import { ChevronRight, Tag } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import type { Archive, ArchiveSummary } from './contracts'
import { queries } from './queries'
import { RollbackEntry } from './RollbackNotices'
import { boardUrl, useBoardSummary } from './routes'
import { Empty, LoadError, Loading, PipelineLink, Sha, Time } from './ui'
import { common } from './i18n/common'
import { releases as t } from './i18n/releases'

export function ArchivePage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const archiveId = search.get('archive')
  const cursor = search.get('cursor') ?? ''
  const listPath = `${boardUrl(board.workspaceId, board.id)}/archives`

  return <section className="page-stack" aria-labelledby="archives-heading">
    <div className="sheet">
      <div className="sheet-bar">
        <h2 id="archives-heading"><Tag size={18} aria-hidden="true" />{t.releaseArchive}</h2>
        <div className="button-row">
          <RollbackEntry workspaceId={board.workspaceId} boardId={board.id} />
          {archiveId ? <Link className="button" to={listPath}>{t.backToArchives}</Link> : null}
        </div>
      </div>
      {archiveId ? <ArchiveDetail key={archiveId} archiveId={archiveId} standalone />
        : <ArchiveList key={cursor} cursor={cursor} listPath={listPath} />}
    </div>
  </section>
}

function ArchiveList({ cursor, listPath }: { cursor: string; listPath: string }) {
  const board = useBoardSummary()
  const query = useQuery(queries.archivePage(board.workspaceId, board.id, cursor))
  const nextCursor = query.isSuccess ? query.data.nextCursor : undefined

  return <>
    {query.isPending ? <Loading label={t.loadingReleaseArchives} />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : query.data.items.length ? query.data.items.map((archive) =>
        <ArchiveRecord key={archive.id} archive={archive}>
          <ArchiveDetail archiveId={archive.id} />
        </ArchiveRecord>,
      ) : <Empty title={cursor ? t.noReleaseArchivesOnThis : t.noReleaseArchives}>
        {cursor ? null : t.afterProductionReleaseCompletesIts}
      </Empty>}
    <CursorPagination label={t.releaseArchivePages} cursor={cursor} nextCursor={nextCursor}
      pagePath={value => value ? `${listPath}?cursor=${encodeURIComponent(value)}` : listPath} />
  </>
}

function ArchiveRecord({ archive, initiallyOpen = false, children }: {
  archive: ArchiveSummary
  initiallyOpen?: boolean
  children: ReactNode
}) {
  const [expanded, setExpanded] = useState(initiallyOpen)
  return <details className="sheet-row archive" open={expanded} onToggle={(event) => setExpanded(event.currentTarget.open)}>
    <summary>
      <strong>release/{archive.releaseKey} #{compactId(archive.runId)}</strong>
      <span className="state-dot" data-tone="success">{common.archived}</span>
      <span className="muted"><Time value={archive.publishedAt} /></span>
      <ChevronRight className="row-chevron" size={16} aria-hidden="true" />
    </summary>
    {expanded ? children : null}
  </details>
}

function ArchiveDetail({ archiveId, standalone = false }: { archiveId: string; standalone?: boolean }) {
  const board = useBoardSummary()
  const query = useQuery(queries.archive(board.workspaceId, board.id, archiveId))
  if (query.isPending) return <Loading label={t.loadingArchiveSnapshot} />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  const snapshot = <ArchiveSnapshot archive={query.data} />
  return standalone ? <ArchiveRecord archive={query.data} initiallyOpen>{snapshot}</ArchiveRecord> : snapshot
}

function ArchiveSnapshot({ archive }: { archive: Archive }) {
  const production = archive.approval.targetConfigs?.production
  return <div className="archive-body">
    <dl className="facts">
      <div><dt>{t.baseSha}</dt><dd><Sha value={archive.baseSha} full /></dd></div>
      <div><dt>{common.candidateSha}</dt><dd><Sha value={archive.candidateSha} full /></dd></div>
      <div><dt>{t.releasedMainSha}</dt><dd><Sha value={archive.mainSha} full /></dd></div>
      <div><dt>{common.artifact}</dt><dd><code title={archive.artifactId}>{compactId(archive.artifactId)}</code></dd></div>
      {archive.approval.batch ? <>
        <div><dt>{t.releaseLine}</dt><dd>{compactId(archive.approval.batch.lineId)}</dd></div>
        <div><dt>{t.releaseStage}</dt><dd>{compactId(archive.approval.batch.releaseStageId)}</dd></div>
        <div><dt>{t.acceptanceEnvironment3}</dt><dd>{archive.approval.batch.verificationEnvironment}</dd></div>
        <div><dt>{t.settingsRevision}</dt><dd>{archive.approval.batch.configRevision}</dd></div>
      </> : null}
      <div><dt>{archive.approval.batch ? t.acceptanceApprover : t.uatApprover}</dt><dd>{compactId(archive.approval.actorId)} · <Time value={archive.approval.approvedAt} /></dd></div>
      <div><dt>{t.releasedBy}</dt><dd>{compactId(archive.publishedBy)} · <Time value={archive.publishedAt} /></dd></div>
      {archive.policy ? <div><dt>{t.twoPersonRule}</dt><dd>{archive.policy.secondApproverRequired ? common.enabled : common.notEnabled}</dd></div> : null}
      {archive.policy?.freezeOverride ? <div><dt>{t.freezeOverride}</dt><dd>{archive.policy.freezeOverride.reason}</dd></div> : null}
      {archive.policy?.rollbackAcknowledgement ? <div><dt>{t.rollbackNote2}</dt><dd>{archive.policy.rollbackAcknowledgement.note}</dd></div> : null}
      <div><dt>{common.deploymentId}</dt><dd>{compactId(archive.deploymentId ?? '—')}</dd></div>
      <div><dt>CI/CD</dt><dd><PipelineLink pipeline={archive.pipeline} /></dd></div>
      {production ? <>
        <div><dt>{t.productionDeploymentTarget2}</dt><dd><code>{production.environment}</code></dd></div>
        <div><dt>{t.productionTargetSettingsRevision}</dt><dd>{production.configurationRevision ?? '—'}</dd></div>
        {production.ci.deploymentJob ? <div><dt>{t.productionDeploymentJob}</dt><dd><code>{production.ci.deploymentJob}</code></dd></div> : null}
      </> : null}
    </dl>
    <h3>{t.includedTickets}</h3>
    {archive.cards?.length ? <ol className="archive-cards">
      {archive.cards.map((card) => <li key={card.cardId}>
        <strong>{card.ticketKey ?? common.unidentifiedTicket}</strong>
        <p className="branch">{card.branchRef}</p>
        <Sha value={card.sha} full />
      </li>)}
    </ol> : <p className="muted">{t.thisSnapshotHasNoTickets}</p>}
  </div>
}
