import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api } from './api'
import type { Freeze } from './governanceContracts'
import { queries } from './queries'
import { useBoardSummary } from './routes'
import { Dialog, LoadError, Loading, Notice, Time } from './ui'
import { t } from './i18n'

// 凍結期異動後，治理政策的 activeFreeze 與操作紀錄一併重新讀取。
function useRefreshFreezes() {
  const board = useBoardSummary()
  const client = useQueryClient()
  return () => {
    void client.invalidateQueries({ queryKey: queries.freezes(board.workspaceId).queryKey })
    void client.invalidateQueries({ queryKey: [...queries.board(board.workspaceId, board.id).queryKey, 'governance'] })
  }
}

export function FreezeSettings() {
  const board = useBoardSummary()
  const freezes = useQuery(queries.freezes(board.workspaceId))
  const [cancelling, setCancelling] = useState<Freeze>()
  const items = freezes.data?.items.filter(({ boardId }) => !boardId || boardId === board.id) ?? []

  return <div className="section-stack" role="group" aria-labelledby="freeze-heading">
    <h4 id="freeze-heading">{t('settings.releaseFreezes')}</h4>
    <p className="muted">{t('settings.newReleaseJobsCantBe')}</p>
    {freezes.isPending ? <Loading label={t('settings.loadingFreezes')} />
      : freezes.isError ? <LoadError error={freezes.error} retry={() => void freezes.refetch()} />
      : items.length === 0 ? <p className="muted">{t('settings.noCurrentOrUpcomingFreezes')}</p>
      : <ul className="section-stack" aria-labelledby="freeze-heading">{items.map((freeze) => <li key={freeze.id}>
        <div><strong>{freeze.boardId ? t('common.thisBoard') : t('common.entireWorkspace')}</strong> · <Time value={freeze.startsAt} />{t('settings.to')}<Time value={freeze.endsAt} /></div>
        <div>{t('settings.reason', { reason: freeze.reason })}</div>
        <button className="button" type="button" onClick={() => setCancelling(freeze)}>{t('settings.cancelFreeze')}</button>
      </li>)}</ul>}
    <CreateFreezeForm />
    {cancelling ? <CancelFreezeDialog freeze={cancelling} onClose={() => setCancelling(undefined)} /> : null}
  </div>
}

function CreateFreezeForm() {
  const board = useBoardSummary()
  const refresh = useRefreshFreezes()
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const [invalidRange, setInvalidRange] = useState(false)
  const create = useMutation({
    mutationFn: (form: FormData) => api.createFreeze(board.workspaceId, {
      boardId: form.get('scope') === 'board' ? board.id : undefined,
      startsAt: new Date(String(form.get('startsAt'))).toISOString(),
      endsAt: new Date(String(form.get('endsAt'))).toISOString(),
      reason: String(form.get('reason')),
    }),
    onSuccess: refresh,
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const element = event.currentTarget
    const form = new FormData(element)
    const endsAt = new Date(String(form.get('endsAt'))).getTime()
    const invalid = !(endsAt > new Date(String(form.get('startsAt'))).getTime() && endsAt > Date.now())
    setInvalidRange(invalid)
    if (!invalid) create.mutate(form, { onSuccess: () => element.reset() })
  }

  return <form className="form" onSubmit={submit} onChange={() => { setInvalidRange(false); create.reset() }}>
    <label>{t('settings.appliesTo')}
      <select name="scope" defaultValue="board">
        <option value="board">{t('common.thisBoard')}</option>
        <option value="workspace">{t('common.entireWorkspace')}</option>
      </select>
    </label>
    <p id="freeze-time-zone" className="muted">{t('settings.enterStartAndEndTimes', { timeZone })}</p>
    <label>{t('settings.startTime')}<input type="datetime-local" aria-describedby="freeze-time-zone" name="startsAt" required /></label>
    <label>{t('settings.endTime')}<input type="datetime-local" aria-describedby="freeze-time-zone" name="endsAt" required /></label>
    <label>{t('settings.freezeReason')}<input name="reason" required maxLength={500} /></label>
    {invalidRange ? <Notice tone="danger">{t('settings.endTimeMustBeLater')}</Notice> : null}
    {create.error ? <Notice tone="danger">{create.error.message}</Notice> : null}
    {create.isSuccess ? <div role="status"><Notice tone="success">{t('settings.freezeCreated')}</Notice></div> : null}
    <div className="form-actions"><button className="button primary" disabled={create.isPending}>
      {create.isPending ? t('common.creating') : t('settings.createFreeze')}
    </button></div>
  </form>
}

function CancelFreezeDialog({ freeze, onClose }: { freeze: Freeze; onClose: () => void }) {
  const board = useBoardSummary()
  const refresh = useRefreshFreezes()
  const cancel = useMutation({
    mutationFn: (reason: string) => api.cancelFreeze(board.workspaceId, freeze.id, reason),
    onSuccess: () => { refresh(); onClose() },
    onError: refresh,
  })

  return <Dialog title={t('settings.cancelFreeze')} busy={cancel.isPending} onClose={onClose}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      cancel.mutate(String(new FormData(event.currentTarget).get('reason')))
    }}>
      <p>{t('settings.isFrozenUntil', { detail: freeze.boardId ? t('common.thisBoard') : t('common.entireWorkspace') })}<Time value={freeze.endsAt} />{t('settings.cancelingAllowsReleasesRightAway')}</p>
      <label>{t('settings.cancellationReason')}<input name="reason" required maxLength={500} autoFocus /></label>
      {cancel.error ? <Notice tone="danger">{cancel.error.message}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" disabled={cancel.isPending} onClick={onClose}>{t('settings.keepFreeze')}</button>
        <button className="button primary" disabled={cancel.isPending}>{cancel.isPending ? t('settings.canceling') : t('settings.confirmCancellation')}</button>
      </div>
    </form>
  </Dialog>
}
