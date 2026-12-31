import { useQuery } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { Link } from 'react-router'
import type { RollbackHold } from './governanceContracts'
import { queries } from './queries'
import { rollbackUrl } from './routes'
import { Notice, Sha } from './ui'
import { t } from './i18n'

interface Scope {
  workspaceId: string
  boardId: string
}

/** 部署啟用退版時才顯示的入口。 */
export function RollbackEntry({ workspaceId, boardId }: Scope) {
  const versions = useQuery(queries.rollbackVersions(workspaceId, boardId))
  return versions.data?.enabled
    ? <Link className="button" to={rollbackUrl(workspaceId, boardId)}><Undo2 size={16} aria-hidden="true" />{t('shell.rollBack')}</Link>
    : null
}

function holdSummary({ rollbackStatus }: RollbackHold) {
  if (rollbackStatus === 'succeeded') return t('shell.rolledBackTo')
  if (rollbackStatus === 'failed') return t('shell.versionMayHaveChangedAnd')
  return t('shell.rollingBackTo')
}

/** 退版保留期間，在服務看板各頁標示正式環境落後 main。 */
export function RollbackHoldNotice({ workspaceId, boardId }: Scope) {
  const policy = useQuery(queries.governancePolicy(workspaceId, boardId))
  const holds = policy.data?.rollbackHolds ?? []
  const versions = useQuery({ ...queries.rollbackVersions(workspaceId, boardId), enabled: holds.length > 0 })
  if (!holds.length) return null
  return <div className="rollback-hold" role="status" aria-label={t('shell.rollbackHold')}>
    <Notice tone="warning">
      <strong>{t('shell.productionIsBehindMain')}</strong>
      {holds.map((hold) => <p key={hold.id}>
        <code>{hold.targetEnvironment}</code>{t('shell.release', { holdSummary: holdSummary(hold), releaseKey: hold.releaseKey })}<Sha value={hold.sha} />{t('shell.reason', { requestReason: hold.requestReason })}
      </p>)}
      <p>{t('shell.nextProductionReleaseNeedsNew')}</p>
      {versions.data?.enabled
        ? <Link className="inline-link" to={rollbackUrl(workspaceId, boardId)}>{t('shell.viewRollbackHistory')}</Link> : null}
    </Notice>
  </div>
}
