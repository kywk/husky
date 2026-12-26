import { useQuery } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { Link, useParams, useSearchParams } from 'react-router'
import { isUnavailable } from './api'
import type { Board } from './contracts'
import { queries } from './queries'
import { RelatedServices } from './RelatedServices'
import { ReleaseOperationDialog } from './ReleaseOperationDialog'
import { PublishJobDetails, ReleaseApproval, ReleasePublish } from './ReleaseSections'
import { hasCode, isValidOperation, releaseCandidates, sameCandidate } from './releaseModel'
import { boardUrl, useBoard } from './routes'
import { Empty, HotfixBadge, LoadError, Loading, Notice, listName } from './ui'
import { useReleaseActions } from './useReleaseActions'

export function ReleasePage() {
  const { board, stale } = useBoard()
  const { releaseId } = useParams()
  return releaseId ? <ReleaseOperations key={releaseId} releaseId={releaseId} board={board} stale={stale} /> : null
}

function ReleaseOperations({ releaseId, board, stale }: { releaseId: string; board: Board; stale: boolean }) {
  const [search, setSearch] = useSearchParams()
  const id = search.get('publish') ?? ''
  const job = useQuery(queries.publish(board.workspaceId, board.id, id))
  const ownJob = job.data?.boardId === board.id && job.data.releaseListId === releaseId ? job.data : undefined
  // 發版成功即封存批次，看板快取稍後才更新。先依發版工作收起批次，避免繼續查詢已封存的候選。
  const release = ownJob?.status === 'succeeded' ? undefined
    : board.lists.find((list) => list.kind === 'release' && list.id === releaseId)
  const releaseScope = release?.releaseScope
  const legacy = useQuery(queries.legacyReleaseCandidates(board.workspaceId, board.id, releaseId, releaseScope ? undefined : release?.revision))
  const configured = useQuery(queries.releaseCandidates(board.workspaceId, board.id, releaseId, Boolean(releaseScope)))
  const policy = useQuery(queries.governancePolicy(board.workspaceId, board.id))
  const rollback = useQuery({
    ...queries.rollbackVersions(board.workspaceId, board.id),
    enabled: Boolean(job.data?.abandonable),
  })
  const actions = useReleaseActions({ board, releaseId, onPublished: (publish) => setSearch({ publish }, { replace: true }) })
  const base = boardUrl(board.workspaceId, board.id)
  if (!release && !id) return <Empty title="Release 無法開啟">
    <Link to={`${base}/archives`}>查看發版封存</Link>
  </Empty>

  const { operation, priority } = actions
  const secondApprover = Boolean(policy.data?.secondApproverForced || policy.data?.requireSecondApprover)
  const freeze = policy.data?.activeFreeze
  const hotfix = release?.priority === 'hotfix'
  const overriding = Boolean(freeze) && hotfix
  const locked = stale || actions.pending

  const work = !job.isError && ownJob?.id === id ? ownJob : undefined
  const jobBusy = work?.status === 'queued' || work?.status === 'publishing'
  const mayStart = !id || work?.status === 'revalidation_required' || work?.status === 'succeeded'
    || work?.status === 'abandoned'
  const { scoped, verification, confirmed, current, available } = releaseCandidates({
    board, releaseId, release,
    configured: configured.isError ? undefined : configured.data,
    legacy: legacy.isError ? undefined : legacy.data,
  })
  const rejected = work?.status === 'revalidation_required' || work?.status === 'abandoned' ? work : actions.needsRevalidation
  const candidates = available.filter((item) => !sameCandidate(rejected, item))
  const candidateQuery = scoped ? configured : legacy
  const section = { board, actions, verification, locked }

  return <section className="page-stack" aria-labelledby="release-heading">
    <Link className="inline-link back-link" to={releaseScope ? `${base}?line=${encodeURIComponent(releaseScope.lineId)}` : base}>
      <ArrowLeft size={16} aria-hidden="true" />回到看板
    </Link>
    <div className="section-heading">
      <div><h2 id="release-heading">{release ? listName(release) : '發版工作'}</h2>
        {release ? <p>欄位修訂版 {release.revision} {hotfix ? <HotfixBadge /> : null}</p> : null}</div>
      {release ? <button className="button" type="button"
        disabled={locked || priority.isPending || jobBusy || work?.status === 'retryable'}
        onClick={() => priority.mutate(hotfix ? 'normal' : 'hotfix')}>{hotfix ? '取消 Hotfix' : '標為 Hotfix'}</button> : null}
    </div>
    {priority.error ? <Notice tone="danger">
      {hasCode(priority.error, 'release_publishing') ? '此批次仍有發版工作，無法變更優先權。'
        : hasCode(priority.error, 'revision_conflict') ? '看板內容已有更新，請確認後再試一次。'
        : priority.error.message}
    </Notice> : null}
    {hotfix ? <p className="muted">Hotfix 批次在部署佇列優先，仍須部署 {verification} 並核准。進行中的部署不會中斷。</p> : null}
    {release ? <>
      <ReleaseApproval {...section} scoped={scoped} confirmed={confirmed} current={current} />
      <RelatedServices workspaceId={board.workspaceId} boardId={board.id} releaseId={releaseId} revision={release.revision} />
      <ReleasePublish board={board} actions={actions} locked={locked} scoped={scoped} candidates={candidates} query={candidateQuery}
        // 候選可能比發版工作先反映封存，此時等工作的下一次更新。
        finishing={jobBusy && isUnavailable(candidateQuery.error)}
        mayStart={mayStart} freeze={freeze} hotfix={hotfix} secondApprover={secondApprover} />
    </> : null}
    {id && job.isPending ? <Loading label="讀取發版工作…" /> : null}
    {job.isError ? <LoadError error={job.error} retry={() => void job.refetch()} /> : null}
    {job.data && !job.isError && !work ? <Notice tone="danger">此發版工作無法開啟。</Notice> : null}
    {work ? <PublishJobDetails {...section} work={work} busy={jobBusy} canRollback={Boolean(rollback.data?.enabled)} /> : null}
    {operation ? <ReleaseOperationDialog operation={operation} board={board} policy={policy.data} work={work} actions={actions}
      valid={!stale && isValidOperation(operation, { current, work, candidates, mayStart })}
      scoped={scoped} verification={verification} overriding={overriding} secondApprover={secondApprover} /> : null}
  </section>
}
