import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api } from './api'
import type { Freeze } from './governanceContracts'
import { queries } from './queries'
import { useBoardSummary } from './routes'
import { Dialog, LoadError, Loading, Notice, Time } from './ui'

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
    <h4 id="freeze-heading">發版凍結期</h4>
    <p className="muted">凍結期內無法建立新的發版工作；已建立的工作仍可續作。這裡列出本看板與整個工作區進行中及未來的凍結期。</p>
    {freezes.isPending ? <Loading label="讀取凍結期…" />
      : freezes.isError ? <LoadError error={freezes.error} retry={() => void freezes.refetch()} />
      : items.length === 0 ? <p className="muted">目前沒有進行中或未來的凍結期。</p>
      : <ul className="section-stack" aria-labelledby="freeze-heading">{items.map((freeze) => <li key={freeze.id}>
        <div><strong>{freeze.boardId ? '本看板' : '整個工作區'}</strong> · <Time value={freeze.startsAt} /> 至 <Time value={freeze.endsAt} /></div>
        <div>原因：{freeze.reason}</div>
        <button className="button" type="button" onClick={() => setCancelling(freeze)}>取消凍結期</button>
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
    <label>適用範圍
      <select name="scope" defaultValue="board">
        <option value="board">本看板</option>
        <option value="workspace">整個工作區</option>
      </select>
    </label>
    <p id="freeze-time-zone" className="muted">開始與結束時間請依瀏覽器本機時區（{timeZone}）輸入，送出時會自動轉換為 UTC。</p>
    <label>開始時間<input type="datetime-local" aria-describedby="freeze-time-zone" name="startsAt" required /></label>
    <label>結束時間<input type="datetime-local" aria-describedby="freeze-time-zone" name="endsAt" required /></label>
    <label>凍結原因<input name="reason" required maxLength={500} /></label>
    {invalidRange ? <Notice tone="danger">結束時間須晚於開始時間與現在。</Notice> : null}
    {create.error ? <Notice tone="danger">{create.error.message}</Notice> : null}
    {create.isSuccess ? <div role="status"><Notice tone="success">已建立凍結期。</Notice></div> : null}
    <div className="form-actions"><button className="button primary" disabled={create.isPending}>
      {create.isPending ? '建立中…' : '建立凍結期'}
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

  return <Dialog title="取消凍結期" busy={cancel.isPending} onClose={onClose}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      cancel.mutate(String(new FormData(event.currentTarget).get('reason')))
    }}>
      <p>{freeze.boardId ? '本看板' : '整個工作區'}的凍結期，原定 <Time value={freeze.endsAt} /> 結束。取消後即可發版，紀錄保留。</p>
      <label>取消原因<input name="reason" required maxLength={500} autoFocus /></label>
      {cancel.error ? <Notice tone="danger">{cancel.error.message}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" disabled={cancel.isPending} onClick={onClose}>保留凍結期</button>
        <button className="button primary" disabled={cancel.isPending}>{cancel.isPending ? '取消中…' : '確認取消'}</button>
      </div>
    </form>
  </Dialog>
}
