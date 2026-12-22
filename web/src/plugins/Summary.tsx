import { useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { boardUrl } from '../routes'
import { scope, enc, useRead, useList, key, type Capabilities, type Flow, type Result } from './api'
export const triggers: Record<string, string> = {
  'deployment.succeeded': '部署成功',
  'deployment.failed': '部署失敗',
  'pipeline.succeeded': 'CI/CD 成功',
  'pipeline.failed': 'CI/CD 失敗',
  'pipeline.finished': 'CI/CD 結束',
  manual: '僅手動',
}
export const states: Record<string, string> = {
  unknown: '待核對',
  failed: '失敗',
  succeeded: '成功',
  advisory: '建議改善',
  passed: '符合',
  running: '執行中',
  queued: '排隊中',
  timed_out: '逾時',
  skipped: '略過',
  canceled: '取消',
  preparing: '準備中',
}
export function result(r: Result) {
  return [states[r.execution] || r.execution, r.check && (states[r.check] || r.check)].filter(Boolean).join(' · ')
}
export const flowPath = (line: string, stage: string) => '/flows/' + enc(line) + '/' + enc(stage)
export const draftKey = (base: string, path: string) => ['flowDraft', ...key(base), path]
export function useSummary(workspace: string, board: string) {
  const base = scope(workspace, board)
  const client = useQueryClient()
  const caps = useRead<Capabilities>(base, '/capabilities', true, 30000)
  const allowed = !caps.error && !!caps.data?.enabled && caps.data.read
  const flows = useList<Flow>(base, '/flows', allowed, 30000)
  const url = boardUrl(workspace, board) + '/plugins'
  return (line: string, stage: string) => {
    if (!allowed || flows.error || !flows.data) return null
    const flow = flows.data.find((f) => f.lineId === line && f.stageId === stage)
    const groups = (flow?.groups ?? []).map((g) =>
      g.steps.filter((s) => s.enabled).map((s) => ('displayName' in s && String(s.displayName)) || s.versionId),
    )
    const dirty = caps.data?.edit && client.getQueryData(draftKey(base, flowPath(line, stage)))
    return (
      <div style={{ fontSize: 13, padding: '6px 0', overflowWrap: 'anywhere' }}>
        <Link to={url + '/flows?' + new URLSearchParams({ line, stage })}>
          後續流程 · {flow?.enabled ? groups.flat().length + ' 個啟用' : flow ? '已停用' : '尚未設定'}
        </Link>
        {dirty ? ' · 草稿' : ''}
        {flow && (
          <div>
            {triggers[flow.trigger]} ·{' '}
            {groups
              .map((g) => g.join(' ＋ '))
              .filter(Boolean)
              .join(' → ')}
          </div>
        )}
        {flow?.latest && <Link to={url + '/runs/' + enc(flow.latest.id)}>{result(flow.latest)}</Link>}
      </div>
    )
  }
}
