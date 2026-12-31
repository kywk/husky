import { useQueryClient } from '@tanstack/react-query'
import { ArrowRight, ChevronRight, GitBranch } from 'lucide-react'
import { Link } from 'react-router'
import { boardUrl } from '../routes'
import { scope, enc, useRead, useList, key, type Capabilities, type Flow, type Result } from './api'
import { labels, t } from '../i18n'
export const triggers = (): Record<string, string> => labels('flows.triggers')
export const states = (): Record<string, string> => labels('flows.states')
function result(r: Result) {
  return [states()[r.execution] || r.execution, r.check && (states()[r.check] || r.check)].filter(Boolean).join(' · ')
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
      g.steps.filter((s) => s.enabled).map((s) => ('displayName' in s && String(s.displayName)) || t('flows.unknownComponent')),
    ).filter((names) => names.length)
    const count = groups.flat().length
    const dirty = caps.data?.edit && client.getQueryData(draftKey(base, flowPath(line, stage)))
    const label = t('flows.followUpFlow', { detail: flow?.enabled ? count : flow ? t('flows.disabled') : t('flows.notSetUp'), detail2: dirty ? t('flows.draft') : '' })
    const flowLink = caps.data?.design === false ? <span className="lane-flow"><GitBranch size={14} aria-hidden="true" />{label}</span>
      : <Link className="lane-flow" to={url + '/flows?' + new URLSearchParams({ line, stage })}><GitBranch size={14} aria-hidden="true" />{label}</Link>
    return (
      <div className="lane-plugins">
        <div className="lane-links">
          {flowLink}
          {flow?.latest ? <Link className="lane-result" data-check={flow.latest.check || flow.latest.execution}
            to={url + '/runs/' + enc(flow.latest.id)} title={result(flow.latest)}>
            {flow.latest.execution === 'succeeded' && flow.latest.check ? states()[flow.latest.check] ?? flow.latest.check
              : states()[flow.latest.execution] || flow.latest.execution}
            <ChevronRight size={14} aria-hidden="true" />
          </Link> : null}
        </div>
        {count ? <div className="lane-steps" title={t('flows.plusSignMeansComponentsRun')}>
          <small>{flow!.trigger === 'manual' ? triggers().manual : t('flows.afterTrigger', { trigger: triggers()[flow!.trigger] })}</small>
          {groups.map((names, i) => <span key={i}>{i ? <ArrowRight size={12} aria-hidden="true" /> : null}{names.join(' ＋ ')}</span>)}
        </div> : null}
      </div>
    )
  }
}
