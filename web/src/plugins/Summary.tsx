import { useQueryClient } from '@tanstack/react-query'
import { ArrowRight, ChevronRight, GitBranch } from 'lucide-react'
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
function result(r: Result) {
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
      g.steps.filter((s) => s.enabled).map((s) => ('displayName' in s && String(s.displayName)) || '未知元件'),
    ).filter((names) => names.length)
    const count = groups.flat().length
    const dirty = caps.data?.edit && client.getQueryData(draftKey(base, flowPath(line, stage)))
    const label = `後續流程 · ${flow?.enabled ? count : flow ? '已停用' : '尚未設定'}${dirty ? '（草稿）' : ''}`
    const flowLink = caps.data?.design === false ? <span className="lane-flow"><GitBranch size={14} aria-hidden="true" />{label}</span>
      : <Link className="lane-flow" to={url + '/flows?' + new URLSearchParams({ line, stage })}><GitBranch size={14} aria-hidden="true" />{label}</Link>
    return (
      <div className="lane-plugins">
        <div className="lane-links">
          {flowLink}
          {flow?.latest ? <Link className="lane-result" data-check={flow.latest.check || flow.latest.execution}
            to={url + '/runs/' + enc(flow.latest.id)} title={result(flow.latest)}>
            {flow.latest.execution === 'succeeded' && flow.latest.check ? states[flow.latest.check] ?? flow.latest.check
              : states[flow.latest.execution] || flow.latest.execution}
            <ChevronRight size={14} aria-hidden="true" />
          </Link> : null}
        </div>
        {count ? <div className="lane-steps" title="加號表示同時執行，箭頭表示依序執行">
          <small>{triggers[flow!.trigger]}{flow!.trigger === 'manual' ? '' : '後'}</small>
          {groups.map((names, i) => <span key={i}>{i ? <ArrowRight size={12} aria-hidden="true" /> : null}{names.join(' ＋ ')}</span>)}
        </div> : null}
      </div>
    )
  }
}
