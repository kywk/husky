import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { queries } from './queries'
import { useBoard } from './routes'
import { Notice, Time } from './ui'

export function BoardSyncNotice() {
  const { board } = useBoard()
  const { data, isError } = useQuery(queries.boardSync(board.workspaceId, board.id))
  let notice: ReactNode = null

  if (isError) {
    notice = <Notice tone="warning">暫時無法確認分支同步狀態。</Notice>
  } else if (data) {
    const { scanError, eventError, lastSuccessfulScanAt } = data
    if (scanError || eventError) {
      notice = <Notice tone="warning">
        <p><strong>分支同步異常</strong></p>
        {scanError ? <p>分支巡檢失敗。{scanError}</p> : null}
        {eventError ? <p>GitLab 事件處理失敗。{eventError}</p> : null}
        <p>{lastSuccessfulScanAt
          ? <>最後成功巡檢於 <Time value={lastSuccessfulScanAt} /></>
          : '尚無成功巡檢紀錄。'}</p>
      </Notice>
    } else if (!lastSuccessfulScanAt) {
      notice = <Notice tone="info">尚無成功巡檢紀錄。</Notice>
    }
  }

  return <div role="status" aria-label="分支同步狀態" aria-atomic="true">{notice}</div>
}
