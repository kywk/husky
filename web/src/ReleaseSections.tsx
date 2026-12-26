import type { UseQueryResult } from '@tanstack/react-query'
import { Send, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import type { Board, PublishJob, PublishStatus } from './contracts'
import { compactId } from './displayText'
import type { Freeze } from './governanceContracts'
import { validationMessage, sameCandidate, type ReleaseCandidate } from './releaseModel'
import { boardUrl, rollbackUrl, runUrl } from './routes'
import { LoadError, Loading, Notice, PipelineLink, Sha, StatusBadge, Time } from './ui'
import type { ReleaseActions } from './useReleaseActions'

const jobStatuses = {
  queued: ['發版排隊中', 'info'],
  publishing: ['發版處理中', 'info'],
  retryable: ['可續作發版', 'warning'],
  revalidation_required: ['需重新驗證', 'danger'],
  succeeded: ['發版完成', 'success'],
  abandoned: ['已放棄正式部署', 'danger'],
} satisfies Record<PublishStatus, Parameters<typeof StatusBadge>[0]['value']>

interface SectionProps {
  board: Board
  actions: ReleaseActions
  verification: string
  /** 看板資料過期或有操作進行中。 */
  locked: boolean
}

export function ReleaseApproval({ board, actions, verification, locked, scoped, confirmed, current }: SectionProps & {
  scoped: boolean
  confirmed: boolean
  current?: ReleaseCandidate
}) {
  const { receipt } = actions
  return <section className="surface section-stack" aria-labelledby="uat-heading">
    <h3 id="uat-heading">{scoped ? '驗收核准' : 'UAT 核准'}</h3>
    {confirmed ? <p>驗收環境 <code>{verification}</code></p> : null}
    {actions.needsReapproval ? <Notice tone="warning">
      先前的核准早於退版，請重新核准要發版的候選。{verification} 現行版本不是該候選時，須先重新部署再核准。
    </Notice> : null}
    {current ? <>
      <CandidateDetails candidate={current} href={runUrl(board.workspaceId, board.id, current.runId)} />
      <button className="button" type="button" disabled={locked || sameCandidate(receipt, current)}
        onClick={() => actions.begin({ kind: 'approve', candidate: current })}>
        <ShieldCheck size={17} aria-hidden="true" />{scoped ? '核准現行驗收候選' : '核准 UAT 現行候選'}
      </button>
    </> : <p className="muted">{verification} 確認部署此 release 的候選後，即可核准。</p>}
    {receipt ? <div role="status"><Notice tone="success">
      已記錄組版 #{compactId(receipt.runId)} 的{scoped ? '驗收核准' : ' UAT 核准'}。{compactId(receipt.actorId)} · <Time value={receipt.approvedAt} />
      {receipt.targetConfigs?.production ? <p>正式部署目標 <code>{receipt.targetConfigs.production.environment}</code></p> : null}
    </Notice></div> : null}
  </section>
}

export function ReleasePublish({ board, actions, locked, scoped, candidates, query, finishing, mayStart, freeze, hotfix, secondApprover }: Omit<SectionProps, 'verification'> & {
  scoped: boolean
  candidates: ReleaseCandidate[]
  query: UseQueryResult
  finishing: boolean
  mayStart: boolean
  freeze?: Freeze
  hotfix: boolean
  secondApprover: boolean
}) {
  const [selection, setSelection] = useState('')
  const candidate = candidates.find((item) => item.runId === selection) ?? candidates[0]
  const { ownApproval } = actions
  return <section className="surface section-stack" aria-labelledby="publish-heading">
    <h3 id="publish-heading">正式發版</h3>
    {secondApprover ? <Notice tone={ownApproval ? 'warning' : 'info'}>
      此看板啟用雙人規則，核准者不得為發版者。{ownApproval ? '你已核准這個候選，請由另一位成員發版。' : null}
    </Notice> : null}
    {freeze ? <Notice tone="warning">
      發版凍結期中，{hotfix ? 'Hotfix 批次須填理由覆寫，且由核准者以外的成員發版' : '無法建立新的發版工作'}，預計 <Time value={freeze.endsAt} /> 解除。原因：{freeze.reason}。已建立的發版工作仍可續作。
    </Notice> : null}
    {query.isPending ? <Loading label="讀取候選版本…" />
      : finishing ? <Loading label="確認發版結果…" />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : candidate ? <>
        <label className="candidate-select">符合目前 release 修訂版的候選
          <select value={candidate.runId} onChange={(event) => setSelection(event.target.value)}>
            {candidates.map((item) => <option key={item.runId} value={item.runId}>
              組版 #{compactId(item.runId)} · {compactId(item.artifactId)}
            </option>)}
          </select>
        </label>
        <CandidateDetails candidate={candidate} href={runUrl(board.workspaceId, board.id, candidate.runId)} />
        <p className="muted">送出後，Husky 會核對{scoped ? '驗收' : ' UAT '}紀錄、release 內容與 main 基底。</p>
        <button className="button primary" type="button" disabled={locked || !mayStart}
          onClick={() => actions.begin({ kind: 'publish', candidate })}><Send size={16} aria-hidden="true" />申請正式發版</button>
      </> : <p className="muted">此批次尚無符合目前內容的{scoped ? '驗收' : ' UAT '}部署產物。</p>}
  </section>
}

export function PublishJobDetails({ board, actions, verification, locked, work, busy, canRollback }: SectionProps & {
  work: PublishJob
  busy: boolean
  canRollback: boolean
}) {
  const validation = validationMessage(work.code, verification)
  return <section className="surface section-stack" aria-labelledby="job-heading">
    <div className="heading-with-state"><h3 id="job-heading">發版工作 #{compactId(work.id)}</h3>
      <span role="status"><StatusBadge value={work.status === 'publishing' && work.code === 'production_lookup_pending'
        ? ['正式部署待核對', 'warning'] : jobStatuses[work.status]} /></span>
    </div>
    <CandidateDetails candidate={work} href={runUrl(board.workspaceId, board.id, work.runId)} />
    {work.policy?.freezeOverride ? <p>已覆寫凍結期，理由：{work.policy.freezeOverride.reason}</p> : null}
    {work.policy?.rollbackAcknowledgement ? <p>退版處理說明：{work.policy.rollbackAcknowledgement.note}</p> : null}
    {work.mainSha ? <p>main SHA <Sha value={work.mainSha} full /></p> : null}
    {work.pipeline ? <p><PipelineLink pipeline={work.pipeline} /></p> : null}
    {validation ? <Notice tone="warning">{validation}</Notice> : null}
    {work.reason ? <p>{work.reason}</p> : null}
    {busy ? <p className="muted">頁面開啟時會自動更新發版結果。</p> : null}
    {work.status === 'retryable' ? <button className="button" type="button" disabled={locked}
      onClick={() => actions.begin({ kind: 'resume', candidate: work })}>續作同一批發版</button> : null}
    {work.abandonable ? <button className="button" type="button" disabled={locked}
      onClick={() => actions.begin({ kind: 'abandon', candidate: work })}>放棄正式部署</button> : null}
    {work.abandonable && canRollback
      ? <Link className="button" to={rollbackUrl(board.workspaceId, board.id, work.id)}>放棄並退版</Link> : null}
    {work.status === 'abandoned' ? <Notice tone="warning">
      main 已包含本批內容，正式環境未完成部署。列表與卡片保留、未建立封存；請待重新組版後部署 {verification} 並重新核准，再申請發版。
    </Notice> : null}
    {work.status === 'succeeded' && work.archiveId
      ? <Link to={`${boardUrl(board.workspaceId, board.id)}/archives?archive=${encodeURIComponent(work.archiveId)}`}>查看封存快照</Link> : null}
  </section>
}

export function CandidateDetails({ candidate, href }: { candidate: ReleaseCandidate; href: string }) {
  return <dl className="facts">
    <div><dt>組版</dt><dd><Link to={href}>#{compactId(candidate.runId)}</Link></dd></div>
    {candidate.sha ? <div><dt>候選 SHA</dt><dd><Sha value={candidate.sha} full /></dd></div> : null}
    <div><dt>產物</dt><dd><code title={candidate.artifactId}>{compactId(candidate.artifactId)}</code></dd></div>
  </dl>
}
