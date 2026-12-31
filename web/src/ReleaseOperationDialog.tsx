import { ApiError } from './api'
import type { Board, PublishJob } from './contracts'
import type { GovernancePolicy } from './governanceContracts'
import { CandidateDetails } from './ReleaseSections'
import { hasCode, validationMessage, type Operation } from './releaseModel'
import { runUrl } from './routes'
import { Dialog, Notice, Time } from './ui'
import type { ReleaseActions } from './useReleaseActions'
import { t } from './i18n'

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
  const title = { approve: scoped ? t('releases.approveAcceptance') : t('releases.approveUat'), resume: t('releases.resumeRelease'), abandon: t('releases.confirmAbandonment'), publish: t('releases.confirmProductionRelease') }[kind]
  return <Dialog title={title} busy={pending} onClose={actions.cancel}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (valid && !pending) actions.submit({ work, overriding, secondApprover })
    }}>
      <CandidateDetails candidate={candidate} href={runUrl(board.workspaceId, board.id, candidate.runId)} />
      {kind === 'publish' ? <p>{t('releases.thisUpdatesMainWithVerified')}</p> : null}
      {kind === 'publish' && overriding ? <>
        <p>{t('releases.releaseFreezeIsInEffect')}</p>
        <ReasonField label={t('releases.freezeOverrideReason')} field={reasons.override} />
      </> : null}
      {acknowledging ? <>
        <p>{t('releases.productionIsBehindMainBecause')}
          {hold ? <>{t('releases.openParenthesis')}<code>{hold.targetEnvironment}</code>{t('releases.rolledBackToReleaseRollback', { releaseKey: hold.releaseKey, requestReason: hold.requestReason })}</> : null}{t('releases.explainHowThisBatchAddresses')}</p>
        <ReasonField label={t('releases.rollbackNote2')} field={reasons.rollback} />
      </> : null}
      {kind === 'abandon' ? <>
        <p>{t('releases.abandoningClosesThisReleaseJob')}</p>
        <ReasonField label={t('releases.abandonmentReason')} field={reasons.abandon} />
      </> : null}
      {error ? <Notice tone="danger">
        {hasCode(error, 'release_frozen') && freeze
          ? <>{t('releases.releaseFreezeIsInEffectUntil')}<Time value={freeze.endsAt} />{t('releases.reason', { reason: freeze.reason })}</>
          : hasCode(error, 'approval_predates_rollback')
            ? t('releases.thisApprovalPredatesRollbackCancel')
            : validationMessage(error instanceof ApiError ? error.code : undefined, verification) ?? error.message}
      </Notice> : null}
      {!valid && !error ? <Notice tone="warning">{t('releases.candidateOrJobStatusHas')}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" autoFocus disabled={pending} onClick={actions.cancel}>{t('common.cancel')}</button>
        <button className="button primary" disabled={pending || !valid || actions.missingReason(overriding)}>
          {pending ? t('common.submitting') : title}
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
