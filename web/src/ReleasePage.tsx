import { compactId } from './displayText'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Send, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { ApiError, api, apiSessionScope, isUnavailable } from './api'
import type { Board, Candidate, PublishInput, PublishStatus, ReleasePriority } from './contracts'
import { queries } from './queries'
import { RelatedServices } from './RelatedServices'
import { boardUrl, rollbackUrl, runUrl, useBoard } from './routes'
import { Dialog, Empty, HotfixBadge, LoadError, Loading, Notice, PipelineLink, Sha, StatusBadge, Time, listName } from './ui'

interface ReleaseCandidate extends Candidate {
  sha?: string
}

interface Operation {
  kind: 'approve' | 'publish' | 'resume' | 'abandon'
  candidate: ReleaseCandidate
}

const jobStatuses = {
  queued: ['發版排隊中', 'info'],
  publishing: ['發版處理中', 'info'],
  retryable: ['可續作發版', 'warning'],
  revalidation_required: ['需重新驗證', 'danger'],
  succeeded: ['發版完成', 'success'],
  abandoned: ['已放棄正式部署', 'danger'],
} satisfies Record<PublishStatus, Parameters<typeof StatusBadge>[0]['value']>

function sameCandidate(left: Candidate | undefined, right: Candidate) {
  return left?.runId === right.runId && left.artifactId === right.artifactId
}

function validationMessage(code?: string, verification = 'UAT') {
  if (code === 'main_changed') return `main 基底已變動。請重組版、部署 ${verification}，再重新核准 ${verification}。`
  if (code === 'candidate_changed') return `release 內容或目標設定已變動。請核對設定、部署新候選並重新核准 ${verification}。`
}

export function ReleasePage() {
  const { board, stale } = useBoard()
  const { releaseId } = useParams()
  return releaseId ? <ReleaseOperations key={releaseId} releaseId={releaseId} board={board} stale={stale} /> : null
}

function ReleaseOperations({ releaseId, board, stale }: { releaseId: string; board: Board; stale: boolean }) {
  const [search, setSearch] = useSearchParams()
  const id = search.get('publish') ?? ''
  const job = useQuery(queries.publish(board.workspaceId, board.id, id))
  // 發版成功即封存批次，看板快取稍後才更新。先依發版工作收起批次，避免繼續查詢已封存的候選。
  const archived = job.data?.status === 'succeeded' && job.data.boardId === board.id && job.data.releaseListId === releaseId
  const release = archived ? undefined : board.lists.find((list) => list.kind === 'release' && list.id === releaseId)
  const releaseScope = release?.releaseScope
  const client = useQueryClient()
  const legacy = useQuery(queries.legacyReleaseCandidates(board.workspaceId, board.id, releaseId, releaseScope ? undefined : release?.revision))
  const configured = useQuery(queries.releaseCandidates(board.workspaceId, board.id, releaseId, Boolean(releaseScope)))
  const policy = useQuery(queries.governancePolicy(board.workspaceId, board.id))
  const secondApprover = Boolean(policy.data?.secondApproverForced || policy.data?.requireSecondApprover)
  const freeze = policy.data?.activeFreeze
  const hotfix = release?.priority === 'hotfix'
  const overriding = Boolean(freeze) && hotfix
  const [overrideReason, setOverrideReason] = useState('')
  const [selection, setSelection] = useState('')
  const [operation, setOperation] = useState<Operation>()
  const [needsRevalidation, setNeedsRevalidation] = useState<Candidate>()
  const [abandonReason, setAbandonReason] = useState('')
  const [holdId, setHoldId] = useState('')
  const [rollbackNote, setRollbackNote] = useState('')
  const [needsReapproval, setNeedsReapproval] = useState(false)
  const rollback = useQuery({
    ...queries.rollbackVersions(board.workspaceId, board.id),
    enabled: Boolean(job.data?.abandonable),
  })
  const refreshPolicy = () =>
    void client.invalidateQueries({ queryKey: queries.governancePolicy(board.workspaceId, board.id).queryKey })
  const approval = useMutation({
    mutationFn: (candidate: Candidate) => api.approve(releaseId, candidate),
    onSuccess: () => {
      setNeedsReapproval(false)
      setOperation(undefined)
    },
  })
  const publish = useMutation({
    mutationFn: (input: PublishInput) => api.publish(releaseId, input),
    onError: (error, candidate) => {
      if (error instanceof ApiError && validationMessage(error.code)) setNeedsRevalidation(candidate)
      if (!(error instanceof ApiError)) return
      if (error.code === 'rollback_acknowledgement_required') {
        const required = (error.details as { holdId?: string } | undefined)?.holdId ?? ''
        if (required !== holdId) setRollbackNote('')
        setHoldId(required)
        refreshPolicy()
      }
      if (error.code === 'approval_predates_rollback') {
        // 讓同一人可以重新核准同一候選，之後不再帶舊的核准 ID。
        approval.reset()
        setNeedsReapproval(true)
        refreshPolicy()
      }
      if (error.code === 'release_frozen' || error.code === 'rollback_in_progress') refreshPolicy()
    },
    onSuccess: (work) => {
      if (work.boardId !== board.id || work.releaseListId !== releaseId) {
        throw new Error('API 回應的發版工作與目前 release 不符。')
      }
      client.setQueryData(queries.publish(board.workspaceId, board.id, work.id).queryKey, work)
      setSearch({ publish: work.id }, { replace: true })
      setHoldId('')
      setRollbackNote('')
      setNeedsReapproval(false)
      setOperation(undefined)
    },
  })
  const priority = useMutation({
    mutationFn: (value: ReleasePriority) =>
      api.setReleasePriority(releaseId, { expectedRevision: board.revision, priority: value }),
    onSuccess: (updated) => {
      client.setQueryData<Board>(queries.board(board.workspaceId, board.id).queryKey,
        (cached) => cached && cached.revision > updated.revision ? cached : updated)
      void client.invalidateQueries({ queryKey: queries.lines(board.workspaceId, board.id).queryKey, exact: true })
    },
    onError: () => void client.invalidateQueries({ queryKey: queries.board(board.workspaceId, board.id).queryKey, exact: true }),
  })
  const abandon = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => api.abandonPublish(id, reason),
    onSuccess: (work) => {
      client.setQueryData(queries.publish(board.workspaceId, board.id, work.id).queryKey, work)
      setOperation(undefined)
    },
  })
  if (!release && !id) return <Empty title="Release 無法開啟">
    <Link to={`${boardUrl(board.workspaceId, board.id)}/archives`}>查看發版封存</Link>
  </Empty>

  const returnedJob = job.data
  const work = !job.isError && returnedJob?.boardId === board.id && returnedJob.releaseListId === releaseId
    && returnedJob.id === id ? returnedJob : undefined
  const uat = board.environments.UAT
  const legacyCurrent = uat?.state === 'confirmed' && uat.current?.listId === releaseId && uat.current.artifactId
    ? { runId: uat.current.runId, artifactId: uat.current.artifactId, sha: uat.current.sha } : undefined
  const batch = configured.data?.batch
  const scopedCandidates = releaseScope && batch?.lineId === releaseScope.lineId && batch.stageId === releaseScope.stageId
    && batch.releaseStageId === releaseScope.releaseStageId && !configured.isError ? configured.data : undefined
  const verification = releaseScope ? scopedCandidates?.batch.verificationEnvironment ?? '驗收環境' : 'UAT'
  const approvalLabel = releaseScope ? '驗收核准' : 'UAT 核准'
  const current = releaseScope ? scopedCandidates?.current : legacyCurrent
  const staleCandidate = work?.status === 'revalidation_required' || work?.status === 'abandoned' ? work : needsRevalidation
  const legacyCandidates = legacy.data && legacy.data.listRevision === release?.revision && !legacy.isError ? legacy.data.candidates : []
  const available = releaseScope ? scopedCandidates?.candidates ?? [] : legacyCandidates
  const candidates = available.filter((item) => !sameCandidate(staleCandidate, item))
  const candidateQuery = releaseScope ? configured : legacy
  const candidate = candidates.find((item) => item.runId === selection) ?? candidates[0]
  const jobBusy = work?.status === 'queued' || work?.status === 'publishing'
  // 候選可能比發版工作先反映封存，此時等工作的下一次更新。
  const finishing = jobBusy && isUnavailable(candidateQuery.error)
  const mayStart = !id || work?.status === 'revalidation_required' || work?.status === 'succeeded'
    || work?.status === 'abandoned'
  const pending = approval.isPending || publish.isPending || abandon.isPending
  const base = boardUrl(board.workspaceId, board.id)
  const returnToBoard = releaseScope ? `${base}?line=${encodeURIComponent(releaseScope.lineId)}` : base
  const approvalReceipt = approval.data
  const ownApproval = approvalReceipt?.actorId === apiSessionScope().userId
  const operationError = operation?.kind === 'approve' ? approval.error
    : operation?.kind === 'abandon' ? abandon.error : publish.error
  const validOperation = operation && !stale && (
    operation.kind === 'approve' ? sameCandidate(current, operation.candidate)
      : operation.kind === 'resume' ? work?.status === 'retryable' && sameCandidate(work, operation.candidate)
      : operation.kind === 'abandon' ? Boolean(work?.abandonable) && sameCandidate(work, operation.candidate)
      : mayStart && candidates.some((item) => sameCandidate(item, operation.candidate))
  )
  const nextAction = operation?.kind === 'approve' ? (releaseScope ? '核准驗收' : '核准 UAT')
    : operation?.kind === 'resume' ? '續作發版' : operation?.kind === 'abandon' ? '確認放棄' : '確認正式發版'

  const hold = policy.data?.rollbackHolds?.find((item) => item.id === holdId)
  const acknowledging = operation?.kind === 'publish' && Boolean(holdId)

  function begin(next: Operation) {
    if (next.kind === 'abandon') {
      abandon.reset()
      setAbandonReason('')
    } else if (next.kind !== 'approve') {
      publish.reset()
      setOverrideReason('')
    }
    setOperation(next)
  }

  function submit() {
    if (!operation || !validOperation || pending) return
    const { runId, artifactId } = operation.candidate
    if (operation.kind === 'approve') {
      approval.mutate({ runId, artifactId })
      return
    }
    if (operation.kind === 'abandon') {
      if (work && abandonReason.trim()) abandon.mutate({ id: work.id, reason: abandonReason.trim() })
      return
    }
    const override = operation.kind === 'publish' && overriding
    if (override && !overrideReason.trim()) return
    if (acknowledging && !rollbackNote.trim()) return
    publish.mutate({
      ...(override ? { freezeOverride: { reason: overrideReason.trim() } } : {}),
      ...(acknowledging ? { rollbackAcknowledgement: { holdId, note: rollbackNote.trim() } } : {}),
      runId,
      artifactId,
      approvalId: (operation.kind === 'resume' ? work?.approvalId : undefined)
        // 雙人規則下自己的核准不能用來發版，交由伺服器挑選其他人的核准。
        ?? (sameCandidate(approvalReceipt, operation.candidate) && !((secondApprover || override) && ownApproval)
          ? approvalReceipt?.id : undefined),
    })
  }

  return <section className="page-stack" aria-labelledby="release-heading">
    <Link className="inline-link back-link" to={returnToBoard}><ArrowLeft size={16} aria-hidden="true" />回到看板</Link>
    <div className="section-heading">
      <div><h2 id="release-heading">{release ? listName(release) : '發版工作'}</h2>
        {release ? <p>欄位修訂版 {release.revision} {hotfix ? <HotfixBadge /> : null}</p> : null}</div>
      {release ? <button className="button" type="button"
        disabled={stale || pending || priority.isPending || jobBusy || work?.status === 'retryable'}
        onClick={() => priority.mutate(hotfix ? 'normal' : 'hotfix')}>{hotfix ? '取消 Hotfix' : '標為 Hotfix'}</button> : null}
    </div>
    {priority.error ? <Notice tone="danger">
      {priority.error instanceof ApiError && priority.error.code === 'release_publishing' ? '此批次仍有發版工作，無法變更優先權。'
        : priority.error instanceof ApiError && priority.error.code === 'revision_conflict' ? '看板內容已有更新，請確認後再試一次。'
        : priority.error.message}
    </Notice> : null}
    {hotfix ? <p className="muted">Hotfix 批次在部署佇列優先，仍須部署 {verification} 並核准。進行中的部署不會中斷。</p> : null}
    {release ? <>
      <section className="surface section-stack" aria-labelledby="uat-heading">
        <h3 id="uat-heading">{approvalLabel}</h3>
        {releaseScope && scopedCandidates ? <p>驗收環境 <code>{verification}</code></p> : null}
        {needsReapproval ? <Notice tone="warning">
          先前的核准早於退版，請重新核准要發版的候選。{verification} 現行版本不是該候選時，須先重新部署再核准。
        </Notice> : null}
        {current ? <>
          <CandidateDetails candidate={current} href={runUrl(board.workspaceId, board.id, current.runId)} />
          <button className="button" type="button" disabled={stale || pending || sameCandidate(approvalReceipt, current)}
            onClick={() => begin({ kind: 'approve', candidate: current })}>
            <ShieldCheck size={17} aria-hidden="true" />{releaseScope ? '核准現行驗收候選' : '核准 UAT 現行候選'}
          </button>
        </> : <p className="muted">{verification} 確認部署此 release 的候選後，即可核准。</p>}
        {approvalReceipt ? <div role="status"><Notice tone="success">
          已記錄組版 #{compactId(approvalReceipt.runId)} 的{releaseScope ? '驗收核准' : ' UAT 核准'}。{compactId(approvalReceipt.actorId)} · <Time value={approvalReceipt.approvedAt} />
          {approvalReceipt.targetConfigs?.production ? <p>正式部署目標 <code>{approvalReceipt.targetConfigs.production.environment}</code></p> : null}
        </Notice></div> : null}
      </section>
      <RelatedServices workspaceId={board.workspaceId} boardId={board.id} releaseId={releaseId} revision={release.revision} />
      <section className="surface section-stack" aria-labelledby="publish-heading">
        <h3 id="publish-heading">正式發版</h3>
        {secondApprover ? <Notice tone={ownApproval ? 'warning' : 'info'}>
          此看板啟用雙人規則，核准者不得為發版者。{ownApproval ? '你已核准這個候選，請由另一位成員發版。' : null}
        </Notice> : null}
        {freeze ? <Notice tone="warning">
          發版凍結期中，{hotfix ? 'Hotfix 批次須填理由覆寫，且由核准者以外的成員發版' : '無法建立新的發版工作'}，預計 <Time value={freeze.endsAt} /> 解除。原因：{freeze.reason}。已建立的發版工作仍可續作。
        </Notice> : null}
        {candidateQuery.isPending ? <Loading label="讀取候選版本…" />
          : finishing ? <Loading label="確認發版結果…" />
          : candidateQuery.isError ? <LoadError error={candidateQuery.error} retry={() => void candidateQuery.refetch()} />
          : candidate ? <>
            <label className="candidate-select">符合目前 release 修訂版的候選
              <select value={candidate.runId} onChange={(event) => setSelection(event.target.value)}>
                {candidates.map((item) => <option key={item.runId} value={item.runId}>
                  組版 #{compactId(item.runId)} · {compactId(item.artifactId)}
                </option>)}
              </select>
            </label>
            <CandidateDetails candidate={candidate} href={runUrl(board.workspaceId, board.id, candidate.runId)} />
            <p className="muted">送出後，Husky 會核對{releaseScope ? '驗收' : ' UAT '}紀錄、release 內容與 main 基底。</p>
            <button className="button primary" type="button" disabled={stale || pending || !mayStart}
              onClick={() => begin({ kind: 'publish', candidate })}><Send size={16} aria-hidden="true" />申請正式發版</button>
          </> : <p className="muted">此批次尚無符合目前內容的{releaseScope ? '驗收' : ' UAT '}部署產物。</p>}
      </section>
    </> : null}
    {id && job.isPending ? <Loading label="讀取發版工作…" /> : null}
    {job.isError ? <LoadError error={job.error} retry={() => void job.refetch()} /> : null}
    {returnedJob && !job.isError && !work ? <Notice tone="danger">此發版工作無法開啟。</Notice> : null}
    {work ? <section className="surface section-stack" aria-labelledby="job-heading">
      <div className="heading-with-state"><h3 id="job-heading">發版工作 #{compactId(work.id)}</h3>
        <span role="status"><StatusBadge value={work.status === 'publishing' && work.code === 'production_lookup_pending'
          ? ['正式部署待核對', 'warning'] : jobStatuses[work.status]} /></span>
      </div>
      <CandidateDetails candidate={work} href={runUrl(board.workspaceId, board.id, work.runId)} />
      {work.policy?.freezeOverride ? <p>已覆寫凍結期，理由：{work.policy.freezeOverride.reason}</p> : null}
      {work.policy?.rollbackAcknowledgement ? <p>退版處理說明：{work.policy.rollbackAcknowledgement.note}</p> : null}
      {work.mainSha ? <p>main SHA <Sha value={work.mainSha} full /></p> : null}
      {work.pipeline ? <p><PipelineLink pipeline={work.pipeline} /></p> : null}
      {validationMessage(work.code, verification) ? <Notice tone="warning">{validationMessage(work.code, verification)}</Notice> : null}
      {work.reason ? <p>{work.reason}</p> : null}
      {jobBusy ? <p className="muted">頁面開啟時會自動更新發版結果。</p> : null}
      {work.status === 'retryable' ? <button className="button" type="button" disabled={stale || pending}
        onClick={() => begin({ kind: 'resume', candidate: work })}>續作同一批發版</button> : null}
      {work.abandonable ? <button className="button" type="button" disabled={stale || pending}
        onClick={() => begin({ kind: 'abandon', candidate: work })}>放棄正式部署</button> : null}
      {work.abandonable && rollback.data?.enabled
        ? <Link className="button" to={rollbackUrl(board.workspaceId, board.id, work.id)}>放棄並退版</Link> : null}
      {work.status === 'abandoned' ? <Notice tone="warning">
        main 已包含本批內容，正式環境未完成部署。列表與卡片保留、未建立封存；請待重新組版後部署 {verification} 並重新核准，再申請發版。
      </Notice> : null}
      {work.status === 'succeeded' && work.archiveId
        ? <Link to={`${base}/archives?archive=${encodeURIComponent(work.archiveId)}`}>查看封存快照</Link> : null}
    </section> : null}
    {operation ? <Dialog title={nextAction} busy={pending} onClose={() => setOperation(undefined)}>
      <form className="form" onSubmit={(event) => { event.preventDefault(); submit() }}>
        <CandidateDetails candidate={operation.candidate} href={runUrl(board.workspaceId, board.id, operation.candidate.runId)} />
        {operation.kind === 'publish' ? <p>這項操作會以已驗證候選更新 main，並沿用該次產物。</p> : null}
        {operation.kind === 'publish' && overriding ? <>
          <p>目前在發版凍結期。覆寫後仍須由核准者以外的成員發版，理由會記入操作紀錄。</p>
          <label>覆寫凍結期理由
            <textarea required maxLength={500} rows={3} value={overrideReason}
              onChange={(event) => setOverrideReason(event.target.value)} />
          </label>
        </> : null}
        {acknowledging ? <>
          <p>正式環境因退版而落後 main
            {hold ? <>（<code>{hold.targetEnvironment}</code> 已退至 release/{hold.releaseKey}，退版原因：{hold.requestReason}）</> : null}。
            請說明本批如何處理問題，內容會記入發版工作與封存。</p>
          <label>退版處理說明
            <textarea required maxLength={500} rows={3} value={rollbackNote}
              onChange={(event) => setRollbackNote(event.target.value)} />
          </label>
        </> : null}
        {operation.kind === 'abandon' ? <>
          <p>放棄後此發版工作結案且無法續作。main 已快轉的內容不會復原，本批不會封存。</p>
          <label>放棄原因
            <textarea required maxLength={500} rows={3} value={abandonReason}
              onChange={(event) => setAbandonReason(event.target.value)} />
          </label>
        </> : null}
        {operationError ? <Notice tone="danger">
          {operationError instanceof ApiError && operationError.code === 'release_frozen' && freeze
            ? <>目前在發版凍結期，預計 <Time value={freeze.endsAt} /> 解除。原因：{freeze.reason}</>
            : operationError instanceof ApiError && operationError.code === 'approval_predates_rollback'
              ? '這個核准早於退版。請取消後重新核准同一候選，再申請發版。'
            : (operationError instanceof ApiError ? validationMessage(operationError.code, verification) : undefined) ?? operationError.message}
        </Notice> : null}
        {!validOperation && !operationError
          ? <Notice tone="warning">候選或工作狀態已有更新，請取消後選擇最新狀態。</Notice> : null}
        <div className="form-actions">
          <button className="button" type="button" autoFocus disabled={pending}
            onClick={() => setOperation(undefined)}>取消</button>
          <button className="button primary"
            disabled={pending || !validOperation || (operation.kind === 'abandon' && !abandonReason.trim())
              || (operation.kind === 'publish' && overriding && !overrideReason.trim())
              || (acknowledging && !rollbackNote.trim())}>
            {pending ? '提交中…' : nextAction}
          </button>
        </div>
      </form>
    </Dialog> : null}
  </section>
}

function CandidateDetails({ candidate, href }: { candidate: ReleaseCandidate; href: string }) {
  return <dl className="facts">
    <div><dt>組版</dt><dd><Link to={href}>#{compactId(candidate.runId)}</Link></dd></div>
    {candidate.sha ? <div><dt>候選 SHA</dt><dd><Sha value={candidate.sha} full /></dd></div> : null}
    <div><dt>產物</dt><dd><code title={candidate.artifactId}>{compactId(candidate.artifactId)}</code></dd></div>
  </dl>
}
