import { compactId } from './displayText'
import './operations.css'
import { ChevronRight, Tag } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router'
import type { Archive } from './contracts'
import { queries } from './queries'
import { useBoardSummary } from './routes'
import { Empty, LoadError, Loading, Notice, PipelineLink, Sha, Time } from './ui'

export function ArchivePage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const selected = search.get('archive')
  const query = useQuery(queries.archives(board.workspaceId, board.id))
  if (query.isPending) return <Loading label="讀取發版封存…" />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  const archives = (query.data ?? []).slice().sort((a, b) => Date.parse(b.publishedAt) - Date.parse(a.publishedAt))

  return <section className="page-stack" aria-labelledby="archives-heading">
    <div className="section-heading"><h2 id="archives-heading">發版封存</h2></div>
    {selected && !archives.some((archive) => archive.id === selected)
      ? <Notice tone="warning">找不到指定的封存紀錄。</Notice> : null}
    {archives.length ? archives.map((archive) =>
      <ArchiveRecord key={`${archive.id}:${selected}`} archive={archive} expanded={archive.id === selected} />,
    ) : <Empty title="尚無發版封存">正式發版完成後可在這裡追溯當次快照。</Empty>}
  </section>
}

function ArchiveRecord({ archive, expanded }: { archive: Archive; expanded: boolean }) {
  return <details className="surface archive" open={expanded || undefined}>
    <summary>
      <Tag className="archive-tag" size={17} aria-hidden="true" />
      <strong>release/{archive.releaseKey} #{compactId(archive.runId)}</strong>
      <span className="muted"><Time value={archive.publishedAt} /></span>
      <ChevronRight className="archive-toggle" size={17} aria-hidden="true" />
    </summary>
    <div className="archive-body">
      <dl className="facts">
        <div><dt>基底 SHA</dt><dd><Sha value={archive.baseSha} full /></dd></div>
        <div><dt>候選 SHA</dt><dd><Sha value={archive.candidateSha} full /></dd></div>
        <div><dt>發版 main SHA</dt><dd><Sha value={archive.mainSha} full /></dd></div>
        <div><dt>產物</dt><dd><code title={archive.artifactId}>{compactId(archive.artifactId)}</code></dd></div>
        {archive.approval.batch ? <>
          <div><dt>部署線</dt><dd>{compactId(archive.approval.batch.lineId)}</dd></div>
          <div><dt>發版階段</dt><dd>{compactId(archive.approval.batch.releaseStageId)}</dd></div>
          <div><dt>驗收環境</dt><dd>{archive.approval.batch.verificationEnvironment}</dd></div>
          <div><dt>設定修訂版</dt><dd>{archive.approval.batch.configRevision}</dd></div>
        </> : null}
        <div><dt>{archive.approval.batch ? '驗收核准者' : 'UAT 核准者'}</dt><dd>{compactId(archive.approval.actorId)} · <Time value={archive.approval.approvedAt} /></dd></div>
        <div><dt>發版操作者</dt><dd>{compactId(archive.publishedBy)} · <Time value={archive.publishedAt} /></dd></div>
        <div><dt>部署 ID</dt><dd>{compactId(archive.deploymentId ?? '—')}</dd></div>
        <div><dt>CI/CD</dt><dd><PipelineLink pipeline={archive.pipeline} /></dd></div>
      </dl>
      <h3>納入工單</h3>
      {archive.cards?.length ? <ol className="archive-cards">
        {archive.cards.map((card) => <li key={card.cardId}>
          <strong>{card.ticketKey ?? '待辨識工單'}</strong>
          <p className="branch">{card.branchRef}</p>
          <Sha value={card.sha} full />
        </li>)}
      </ol> : <p className="muted">此快照沒有工單。</p>}
    </div>
  </details>
}
