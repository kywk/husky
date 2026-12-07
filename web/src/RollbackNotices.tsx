import { useQuery } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { Link } from 'react-router'
import type { RollbackHold } from './governanceContracts'
import { queries } from './queries'
import { rollbackUrl } from './routes'
import { Notice, Sha } from './ui'

interface Scope {
  workspaceId: string
  boardId: string
}

/** 部署啟用退版時才顯示的入口。 */
export function RollbackEntry({ workspaceId, boardId }: Scope) {
  const versions = useQuery(queries.rollbackVersions(workspaceId, boardId))
  return versions.data?.enabled
    ? <Link className="button" to={rollbackUrl(workspaceId, boardId)}><Undo2 size={16} aria-hidden="true" />退版</Link>
    : null
}

function holdSummary({ rollbackStatus }: RollbackHold) {
  if (rollbackStatus === 'succeeded') return '已退版至'
  if (rollbackStatus === 'failed') return '版本可能已變動，退版未完成：目標'
  return '正在退版至'
}

/** 退版保留期間，在服務看板各頁標示正式環境落後 main。 */
export function RollbackHoldNotice({ workspaceId, boardId }: Scope) {
  const policy = useQuery(queries.governancePolicy(workspaceId, boardId))
  const holds = policy.data?.rollbackHolds ?? []
  const versions = useQuery({ ...queries.rollbackVersions(workspaceId, boardId), enabled: holds.length > 0 })
  if (!holds.length) return null
  return <div className="rollback-hold" role="status" aria-label="退版保留">
    <Notice tone="warning">
      <strong>正式環境落後 main</strong>
      {holds.map((hold) => <p key={hold.id}>
        <code>{hold.targetEnvironment}</code> {holdSummary(hold)} release/{hold.releaseKey}（<Sha value={hold.sha} />）。原因：{hold.requestReason}
      </p>)}
      <p>下一次正式發版須重新核准並填寫退版處理說明，部署成功後解除。</p>
      {versions.data?.enabled
        ? <Link className="inline-link" to={rollbackUrl(workspaceId, boardId)}>查看退版紀錄</Link> : null}
    </Notice>
  </div>
}
