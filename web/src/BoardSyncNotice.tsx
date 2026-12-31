import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { queries } from './queries'
import { useBoard } from './routes'
import { Notice, Time } from './ui'
import { t } from './i18n'

export function BoardSyncNotice() {
  const { board } = useBoard()
  const { data, isError } = useQuery(queries.boardSync(board.workspaceId, board.id))
  let notice: ReactNode = null

  if (isError) {
    notice = <Notice tone="warning">{t('board.branchSyncStatusIsTemporarily')}</Notice>
  } else if (data) {
    const { scanError, eventError, lastSuccessfulScanAt } = data
    if (scanError || eventError) {
      notice = <Notice tone="warning">
        <p><strong>{t('board.branchSyncProblem')}</strong></p>
        {scanError ? <p>{t('board.branchScanFailed', { scanError })}</p> : null}
        {eventError ? <p>{t('board.gitlabEventProcessingFailed', { eventError })}</p> : null}
        <p>{lastSuccessfulScanAt
          ? <>{t('board.lastSuccessfulScanAt')}<Time value={lastSuccessfulScanAt} /></>
          : t('board.noSuccessfulScanYet')}</p>
      </Notice>
    } else if (!lastSuccessfulScanAt) {
      notice = <Notice tone="info">{t('board.noSuccessfulScanYet')}</Notice>
    }
  }

  return <div role="status" aria-label={t('board.branchSyncStatus')} aria-atomic="true">{notice}</div>
}
