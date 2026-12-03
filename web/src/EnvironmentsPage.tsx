import { useQuery } from '@tanstack/react-query'
import { Settings2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { batchScope } from './lineBoard'
import { queries } from './queries'
import { boardEnvironmentsUrl, boardUrl, useBoardSummary } from './routes'
import { isFormalTarget } from './targetCI'
import { TargetRuntimePanel } from './TargetPanel'
import { TargetSettingsDialog } from './TargetSettingsDialog'
import { Empty, LoadError, Loading } from './ui'

const legacyProduction = '@legacy-prod'

export function EnvironmentsPage() {
  const board = useBoardSummary()
  const [search, setSearch] = useSearchParams()
  const [editingId, setEditingId] = useState<string>()
  const config = useQuery(queries.lines(board.workspaceId, board.id))
  if (config.isPending) return <Loading label="讀取實體部署目標…" />
  if (config.isError) return <LoadError error={config.error} retry={() => void config.refetch()} />

  const data = config.data
  const targetId = search.get('target') ?? data.targets[0]?.id ?? 'LOCAL'
  const target = data.targets.find(({ id }) => id === targetId)
  const base = boardUrl(board.workspaceId, board.id)
  const isFormal = target && (isFormalTarget(data, target.id, target.environment) || target.ci?.triggerMode === 'approval_only')
  const activeBatches = isFormal ? data.releaseBatches.filter((batch) => {
    const scope = batchScope(batch)
    const stage = data.lines.find(({ id }) => id === scope.lineId)?.stages.find(({ id }) => id === scope.releaseStageId)
    return stage?.targetId === target.id
  }) : []

  return <section className="page-stack" aria-labelledby="environments-heading">
    <div className="section-heading">
      <h2 id="environments-heading">環境部署</h2>
      <div className="environment-controls">
        <label htmlFor="environment-filter">部署目標
          <select id="environment-filter" value={targetId} onChange={(event) => {
            setEditingId(undefined)
            setSearch({ target: event.target.value })
          }}>
            <option value="LOCAL">LOCAL</option>
            {data.targets.map((item) => <option key={item.id} value={item.id}>{item.name}（{item.environment}）</option>)}
            {targetId === legacyProduction ? <option value={legacyProduction}>正式發版紀錄</option> : null}
            {!target && targetId !== 'LOCAL' && targetId !== legacyProduction ? <option value={targetId}>找不到所選目標</option> : null}
          </select>
        </label>
        {target ? <button className="button" type="button" aria-haspopup="dialog" onClick={() => setEditingId(target.id)}>
          <Settings2 size={16} aria-hidden="true" />環境設定
        </button> : null}
      </div>
    </div>
    {target ? <>
      <TargetRuntimePanel key={target.id} target={target} board={board} data={data} />
      <nav className="button-row" aria-label="目標相關紀錄">
        <Link className="button" to={`${base}/runs?target=${encodeURIComponent(target.id)}`}>查看此目標的組版紀錄</Link>
        {isFormal ? <Link className="button" to={`${base}/archives`}>發版封存</Link> : null}
        {activeBatches.map((batch) => <Link className="button" key={batch.id} to={`${base}/releases/${encodeURIComponent(batch.id)}`}>
          管理 release/{batch.releaseKey}
        </Link>)}
      </nav>
      {editingId === target.id ? <TargetSettingsDialog key={target.id} target={target} board={board} data={data}
        onClose={() => setEditingId(undefined)} /> : null}
    </> : targetId === legacyProduction ? <Empty title="正式發版紀錄">
      <Link to={`${base}/archives`}>查看發版封存</Link>
    </Empty> : targetId === 'LOCAL' ? <Empty title="LOCAL 分支追蹤">
      <p>工單留在 LOCAL 待安排。異動只更新看板上的規劃。</p>
      <Link to={base}>回到服務看板</Link>
    </Empty> : <Empty title="找不到此部署目標">
      <Link to={boardEnvironmentsUrl(board.workspaceId, board.id)}>返回環境部署</Link>
    </Empty>}
  </section>
}
