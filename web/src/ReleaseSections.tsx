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
import { common } from './i18n/common'
import { releases as t } from './i18n/releases'

const jobStatuses = (): Record<PublishStatus, Parameters<typeof StatusBadge>[0]['value']> => ({
  queued: [t.releaseQueued, 'info'],
  publishing: [t.releasing, 'info'],
  retryable: [t.releaseCanBeResumed, 'warning'],
  revalidation_required: [t.needsVerificationAgain, 'danger'],
  succeeded: [t.released, 'success'],
  abandoned: [t.productionDeploymentAbandoned, 'danger'],
})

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
    <h3 id="uat-heading">{scoped ? t.acceptanceApproval : t.uatApproval}</h3>
    {confirmed ? <p>{t.acceptanceEnvironment}<code>{verification}</code></p> : null}
    {actions.needsReapproval ? <Notice tone="warning">
      {t.previousApprovalPredatesRollbackApprove(verification)}
    </Notice> : null}
    {current ? <>
      <CandidateDetails candidate={current} href={runUrl(board.workspaceId, board.id, current.runId)} />
      <button className="button" type="button" disabled={locked || sameCandidate(receipt, current)}
        onClick={() => actions.begin({ kind: 'approve', candidate: current })}>
        <ShieldCheck size={17} aria-hidden="true" />{scoped ? t.approveCurrentAcceptanceCandidate : t.approveCurrentUatCandidate}
      </button>
    </> : <p className="muted">{t.youCanApproveOnceConfirms(verification)}</p>}
    {receipt ? <div role="status"><Notice tone="success">
      {t.recordedForBuild(compactId(receipt.runId), scoped ? t.acceptanceApproval : t.uatApproval2, compactId(receipt.actorId))}<Time value={receipt.approvedAt} />
      {receipt.targetConfigs?.production ? <p>{t.productionDeploymentTarget}<code>{receipt.targetConfigs.production.environment}</code></p> : null}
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
    <h3 id="publish-heading">{t.productionRelease}</h3>
    {secondApprover ? <Notice tone={ownApproval ? 'warning' : 'info'}>
      {t.thisBoardRequiresTwoPeople(ownApproval ? t.youApprovedThisCandidateAsk : '')}
    </Notice> : null}
    {freeze ? <Notice tone="warning">
      {t.releaseFreezeInEffectExpected(hotfix ? t.hotfixBatchesNeedOverrideReason : t.newReleaseJobsCantBe)}<Time value={freeze.endsAt} />{t.reasonExistingReleaseJobsCan(freeze.reason)}
    </Notice> : null}
    {query.isPending ? <Loading label={t.loadingCandidates} />
      : finishing ? <Loading label={t.checkingReleaseResult} />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : candidate ? <>
        <label className="candidate-select">{t.candidatesMatchingCurrentReleaseRevision}
          <select value={candidate.runId} onChange={(event) => setSelection(event.target.value)}>
            {candidates.map((item) => <option key={item.runId} value={item.runId}>
              {t.build(compactId(item.runId), compactId(item.artifactId))}
            </option>)}
          </select>
        </label>
        <CandidateDetails candidate={candidate} href={runUrl(board.workspaceId, board.id, candidate.runId)} />
        <p className="muted">{t.afterYouSubmitHuskyChecks(scoped ? t.acceptance : ' UAT ')}</p>
        <button className="button primary" type="button" disabled={locked || !mayStart}
          onClick={() => actions.begin({ kind: 'publish', candidate })}><Send size={16} aria-hidden="true" />{t.requestProductionRelease}</button>
      </> : <p className="muted">{t.thisBatchHasNoDeployment(scoped ? t.acceptance : ' UAT ')}</p>}
  </section>
}

export function PublishJobDetails({ board, actions, verification, locked, work, busy, canRollback }: SectionProps & {
  work: PublishJob
  busy: boolean
  canRollback: boolean
}) {
  const validation = validationMessage(work.code, verification)
  return <section className="surface section-stack" aria-labelledby="job-heading">
    <div className="heading-with-state"><h3 id="job-heading">{t.releaseJob2(compactId(work.id))}</h3>
      <span role="status"><StatusBadge value={work.status === 'publishing' && work.code === 'production_lookup_pending'
        ? [t.productionDeploymentUnverified, 'warning'] : jobStatuses()[work.status]} /></span>
    </div>
    <CandidateDetails candidate={work} href={runUrl(board.workspaceId, board.id, work.runId)} />
    {work.policy?.freezeOverride ? <p>{t.freezeOverriddenReason(work.policy.freezeOverride.reason)}</p> : null}
    {work.policy?.rollbackAcknowledgement ? <p>{t.rollbackNote(work.policy.rollbackAcknowledgement.note)}</p> : null}
    {work.mainSha ? <p>main SHA <Sha value={work.mainSha} full /></p> : null}
    {work.pipeline ? <p><PipelineLink pipeline={work.pipeline} /></p> : null}
    {validation ? <Notice tone="warning">{validation}</Notice> : null}
    {work.reason ? <p>{work.reason}</p> : null}
    {busy ? <p className="muted">{t.releaseResultUpdatesAutomaticallyWhile}</p> : null}
    {work.status === 'retryable' ? <button className="button" type="button" disabled={locked}
      onClick={() => actions.begin({ kind: 'resume', candidate: work })}>{t.resumeThisRelease}</button> : null}
    {work.abandonable ? <button className="button" type="button" disabled={locked}
      onClick={() => actions.begin({ kind: 'abandon', candidate: work })}>{t.abandonProductionDeployment}</button> : null}
    {work.abandonable && canRollback
      ? <Link className="button" to={rollbackUrl(board.workspaceId, board.id, work.id)}>{t.abandonAndRollBack}</Link> : null}
    {work.status === 'abandoned' ? <Notice tone="warning">
      {t.mainAlreadyContainsThisBatch(verification)}
    </Notice> : null}
    {work.status === 'succeeded' && work.archiveId
      ? <Link to={`${boardUrl(board.workspaceId, board.id)}/archives?archive=${encodeURIComponent(work.archiveId)}`}>{t.viewArchiveSnapshot}</Link> : null}
  </section>
}

export function CandidateDetails({ candidate, href }: { candidate: ReleaseCandidate; href: string }) {
  return <dl className="facts">
    <div><dt>{common.build}</dt><dd><Link to={href}>#{compactId(candidate.runId)}</Link></dd></div>
    {candidate.sha ? <div><dt>{common.candidateSha}</dt><dd><Sha value={candidate.sha} full /></dd></div> : null}
    <div><dt>{common.artifact}</dt><dd><code title={candidate.artifactId}>{compactId(candidate.artifactId)}</code></dd></div>
  </dl>
}
