import { ApiError } from './api'
import type { Board, PublishJob } from './contracts'
import type { GovernancePolicy } from './governanceContracts'
import { CandidateDetails } from './ReleaseSections'
import { hasCode, validationMessage, type Operation } from './releaseModel'
import { runUrl } from './routes'
import { Dialog, Notice, Time } from './ui'
import type { ReleaseActions } from './useReleaseActions'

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
  const title = { approve: scoped ? '核准驗收' : '核准 UAT', resume: '續作發版', abandon: '確認放棄', publish: '確認正式發版' }[kind]
  return <Dialog title={title} busy={pending} onClose={actions.cancel}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (valid && !pending) actions.submit({ work, overriding, secondApprover })
    }}>
      <CandidateDetails candidate={candidate} href={runUrl(board.workspaceId, board.id, candidate.runId)} />
      {kind === 'publish' ? <p>這項操作會以已驗證候選更新 main，並沿用該次產物。</p> : null}
      {kind === 'publish' && overriding ? <>
        <p>目前在發版凍結期。覆寫後仍須由核准者以外的成員發版，理由會記入操作紀錄。</p>
        <ReasonField label="覆寫凍結期理由" field={reasons.override} />
      </> : null}
      {acknowledging ? <>
        <p>正式環境因退版而落後 main
          {hold ? <>（<code>{hold.targetEnvironment}</code> 已退至 release/{hold.releaseKey}，退版原因：{hold.requestReason}）</> : null}。
          請說明本批如何處理問題，內容會記入發版工作與封存。</p>
        <ReasonField label="退版處理說明" field={reasons.rollback} />
      </> : null}
      {kind === 'abandon' ? <>
        <p>放棄後此發版工作結案且無法續作。main 已快轉的內容不會復原，本批不會封存。</p>
        <ReasonField label="放棄原因" field={reasons.abandon} />
      </> : null}
      {error ? <Notice tone="danger">
        {hasCode(error, 'release_frozen') && freeze
          ? <>目前在發版凍結期，預計 <Time value={freeze.endsAt} /> 解除。原因：{freeze.reason}</>
          : hasCode(error, 'approval_predates_rollback')
            ? '這個核准早於退版。請取消後重新核准同一候選，再申請發版。'
            : validationMessage(error instanceof ApiError ? error.code : undefined, verification) ?? error.message}
      </Notice> : null}
      {!valid && !error ? <Notice tone="warning">候選或工作狀態已有更新，請取消後選擇最新狀態。</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" autoFocus disabled={pending} onClick={actions.cancel}>取消</button>
        <button className="button primary" disabled={pending || !valid || actions.missingReason(overriding)}>
          {pending ? '提交中…' : title}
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
