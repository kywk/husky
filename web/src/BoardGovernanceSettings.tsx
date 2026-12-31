import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { ApiError, api } from './api'
import { FreezeSettings } from './FreezeSettings'
import type { GovernancePolicy } from './governanceContracts'
import { queries } from './queries'
import { useBoardSummary } from './routes'
import { LoadError, Loading, Notice } from './ui'
import { t } from './i18n'

export function BoardGovernanceSettings() {
  const board = useBoardSummary()
  const policy = useQuery(queries.governancePolicy(board.workspaceId, board.id))

  return <section className="surface settings-form section-stack" aria-labelledby="governance-settings-heading">
    <h3 id="governance-settings-heading" className="settings-field-heading">
      <ShieldCheck size={16} aria-hidden="true" focusable="false" />{t('settings.releaseGovernance')}
    </h3>
    {policy.isPending ? <Loading label={t('settings.loadingGovernancePolicy')} />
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
      {t('settings.approverCantAlsoRelease')}
    </label>
    <p id="second-approver-hint" className="muted">
      {policy.secondApproverForced
        ? t('settings.deploymentRequiresTwoPersonRule')
        : t('settings.whenEnabledSomeoneOtherThan')}
    </p>
    {save.error ? <Notice tone="danger">
      {save.error instanceof ApiError && save.error.code === 'revision_conflict'
        ? t('settings.someoneElseUpdatedGovernancePolicy') : save.error.message}
    </Notice> : null}
    {save.isSuccess ? <div role="status"><Notice tone="success">{t('settings.releaseGovernanceSettingsSaved')}</Notice></div> : null}
    {policy.secondApproverForced ? null : <div className="form-actions">
      <button className="button primary" disabled={save.isPending || checked === policy.requireSecondApprover}>
        {save.isPending ? t('common.saving') : t('settings.saveGovernanceSettings')}
      </button>
    </div>}
  </form>
}
