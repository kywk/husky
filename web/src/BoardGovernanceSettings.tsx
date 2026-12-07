import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { ApiError, api } from './api'
import { FreezeSettings } from './FreezeSettings'
import type { GovernancePolicy } from './governanceContracts'
import { queries } from './queries'
import { useBoardSummary } from './routes'
import { LoadError, Loading, Notice } from './ui'

export function BoardGovernanceSettings() {
  const board = useBoardSummary()
  const policy = useQuery(queries.governancePolicy(board.workspaceId, board.id))

  return <section className="surface settings-form section-stack" aria-labelledby="governance-settings-heading">
    <h3 id="governance-settings-heading" className="settings-field-heading">
      <ShieldCheck size={16} aria-hidden="true" focusable="false" />發版治理
    </h3>
    {policy.isPending ? <Loading label="讀取治理政策…" />
      : policy.isError ? <LoadError error={policy.error} retry={() => void policy.refetch()} />
      : <SecondApproverForm policy={policy.data} />}
    <FreezeSettings />
  </section>
}

function SecondApproverForm({ policy }: { policy: GovernancePolicy }) {
  const board = useBoardSummary()
  const client = useQueryClient()
  const { queryKey } = queries.governancePolicy(board.workspaceId, board.id)
  const [draft, setDraft] = useState<boolean>()
  const checked = policy.secondApproverForced || (draft ?? policy.requireSecondApprover)
  const save = useMutation({
    mutationFn: () => api.updateGovernancePolicy(board.id, {
      expectedRevision: policy.revision, requireSecondApprover: checked,
    }),
    onSuccess: (updated) => {
      client.setQueryData(queryKey, updated)
      setDraft(undefined)
    },
    onError: () => {
      setDraft(undefined)
      void client.invalidateQueries({ queryKey })
    },
  })

  return <form className="form" onSubmit={(event) => { event.preventDefault(); save.mutate() }}>
    <label className="checkbox-label">
      <input type="checkbox" checked={checked} disabled={policy.secondApproverForced || save.isPending}
        aria-describedby="second-approver-hint"
        onChange={(event) => { save.reset(); setDraft(event.target.checked) }} />
      核准者不得為發版者
    </label>
    <p id="second-approver-hint" className="muted">
      {policy.secondApproverForced
        ? '部署設定要求所有看板啟用雙人規則，無法在看板關閉。'
        : '開啟後，正式發版與續作須由核准者以外的成員執行。'}
    </p>
    {save.error ? <Notice tone="danger">
      {save.error instanceof ApiError && save.error.code === 'revision_conflict'
        ? '治理政策已由其他人更新，已重新讀取，請確認後再儲存。' : save.error.message}
    </Notice> : null}
    {save.isSuccess ? <div role="status"><Notice tone="success">已儲存發版治理設定。</Notice></div> : null}
    {policy.secondApproverForced ? null : <div className="form-actions">
      <button className="button primary" disabled={save.isPending || checked === policy.requireSecondApprover}>
        {save.isPending ? '儲存中…' : '儲存治理設定'}
      </button>
    </div>}
  </form>
}
