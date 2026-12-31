import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { queries } from './queries'
import { useBoard } from './routes'
import { Notice, Time } from './ui'
import { board as t } from './i18n/board'

export function BoardSyncNotice() {
  const { board } = useBoard()
  const { data, isError } = useQuery(queries.boardSync(board.workspaceId, board.id))
  let notice: ReactNode = null

  if (isError) {
    notice = <Notice tone="warning">{t.branchSyncStatusIsTemporarily}</Notice>
  } else if (data) {
    const { scanError, eventError, lastSuccessfulScanAt } = data
    if (scanError || eventError) {
      notice = <Notice tone="warning">
        <p><strong>{t.branchSyncProblem}</strong></p>
        {scanError ? <p>{t.branchScanFailed(scanError)}</p> : null}
        {eventError ? <p>{t.gitlabEventProcessingFailed(eventError)}</p> : null}
        <p>{lastSuccessfulScanAt
          ? <>{t.lastSuccessfulScanAt}<Time value={lastSuccessfulScanAt} /></>
          : t.noSuccessfulScanYet}</p>
      </Notice>
    } else if (!lastSuccessfulScanAt) {
      notice = <Notice tone="info">{t.noSuccessfulScanYet}</Notice>
    }
  }

  return <div role="status" aria-label={t.branchSyncStatus} aria-atomic="true">{notice}</div>
}
