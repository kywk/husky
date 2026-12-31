import { ApiError } from './api'
import type { Board, PublishJob } from './contracts'
import type { GovernancePolicy } from './governanceContracts'
import { CandidateDetails } from './ReleaseSections'
import { hasCode, validationMessage, type Operation } from './releaseModel'
import { runUrl } from './routes'
import { Dialog, Notice, Time } from './ui'
import type { ReleaseActions } from './useReleaseActions'
import { common } from './i18n/common'
import { releases as t } from './i18n/releases'

export function ReleaseOperationDialog({ operation, board, policy, work, actions, valid, scoped, verification, overriding, secondApprover }: {
  operation: Operation
  board: Board
  policy?: GovernancePolicy
  work?: PublishJob
  actions: ReleaseActions
  valid: boolean
  scoped: boolean
  verification: string
  overriding: boolean
  secondApprover: boolean
}) {
  const { pending, error, acknowledging, reasons } = actions
  const { kind, candidate } = operation
  const freeze = policy?.activeFreeze
  const hold = policy?.rollbackHolds?.find((item) => item.id === actions.holdId)
  const title = { approve: scoped ? t.approveAcceptance : t.approveUat, resume: t.resumeRelease, abandon: t.confirmAbandonment, publish: t.confirmProductionRelease }[kind]
  return <Dialog title={title} busy={pending} onClose={actions.cancel}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (valid && !pending) actions.submit({ work, overriding, secondApprover })
    }}>
      <CandidateDetails candidate={candidate} href={runUrl(board.workspaceId, board.id, candidate.runId)} />
      {kind === 'publish' ? <p>{t.thisUpdatesMainWithVerified}</p> : null}
      {kind === 'publish' && overriding ? <>
        <p>{t.releaseFreezeIsInEffect}</p>
        <ReasonField label={t.freezeOverrideReason} field={reasons.override} />
      </> : null}
      {acknowledging ? <>
        <p>{t.productionIsBehindMainBecause}
          {hold ? <>{t.openParenthesis}<code>{hold.targetEnvironment}</code>{t.rolledBackToReleaseRollback(hold.releaseKey, hold.requestReason)}</> : null}{t.explainHowThisBatchAddresses}</p>
        <ReasonField label={t.rollbackNote2} field={reasons.rollback} />
      </> : null}
      {kind === 'abandon' ? <>
        <p>{t.abandoningClosesThisReleaseJob}</p>
        <ReasonField label={t.abandonmentReason} field={reasons.abandon} />
      </> : null}
      {error ? <Notice tone="danger">
        {hasCode(error, 'release_frozen') && freeze
          ? <>{t.releaseFreezeIsInEffectUntil}<Time value={freeze.endsAt} />{t.reason(freeze.reason)}</>
          : hasCode(error, 'approval_predates_rollback')
            ? t.thisApprovalPredatesRollbackCancel
            : validationMessage(error instanceof ApiError ? error.code : undefined, verification) ?? error.message}
      </Notice> : null}
      {!valid && !error ? <Notice tone="warning">{t.candidateOrJobStatusHas}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" autoFocus disabled={pending} onClick={actions.cancel}>{common.cancel}</button>
        <button className="button primary" disabled={pending || !valid || actions.missingReason(overriding)}>
          {pending ? common.submitting : title}
        </button>
      </div>
    </form>
  </Dialog>
}

function ReasonField({ label, field: [value, setValue] }: { label: string; field: readonly [string, (value: string) => void] }) {
  return <label>{label}
    <textarea required maxLength={500} rows={3} value={value} onChange={(event) => setValue(event.target.value)} />
  </label>
}
