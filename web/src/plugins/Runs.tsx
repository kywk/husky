import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { fetchApi, request } from '../api'
import type { DeploymentLine } from '../deploymentLineContracts'
import { compactId, shortName } from '../displayText'
import { queries } from '../queries'
import { boardUrl, runUrl } from '../routes'
import { Dialog, Loading, Time } from '../ui'
import { enc, scope, useList, useRead, write, type Flow, type PanelProps, type Run, type Version } from './api'
import { explain, explainCode } from './messages'
import { changeState, checkText, closeDialog, Details, Failure, Heading, Pill, runTone, shortId, useAction, useAsk } from './Shared'
import { flowPath, states, triggers } from './Summary'
import { labels, live, t } from '../i18n'

interface Output {
  id: string
  name: string
  stepId?: string
  locked: boolean
  expired: boolean
  revision: number
  digest: string
}
interface Detail extends Run {
  sha: string
  outputs: Output[]
}
const kinds = (): Record<string, string> => labels('plugins.kinds')
const filters = ['lineId', 'stageId', 'sourceRunId', 'status', 'kind']
const busyStates = ['queued', 'preparing', 'running']

function outcome(run: { execution: string; check?: string }) {
  if (run.execution === 'succeeded') return run.check === 'advisory' ? t('plugins.improvementsSuggested') : t('plugins.finished')
  return states()[run.execution] || run.execution
}
function placeOf(lines: DeploymentLine[] | undefined, run: { lineId: string; stageId: string }) {
  if (!run.lineId) return t('plugins.componentTest')
  const line = lines?.find((l) => l.id === run.lineId)
  const stage = line?.stages.find((s) => s.id === run.stageId)
  return `${line?.name ?? shortName(run.lineId)} / ${stage?.name ?? shortName(run.stageId)}`
}

export function Runs(props: PanelProps) {
  const { base, board, workspace, caps } = props
  const { runId } = useParams()
  const [params, set] = useSearchParams()
  const root = boardUrl(workspace, board!) + '/plugins'
  const url = root + '/runs'
  const query = new URLSearchParams([...params].filter(([k, v]) => filters.includes(k) && v))
  const list = useList<Run>(base, '/runs?' + query, true, 10000)
  const lines = useQuery(queries.lines(workspace, board!))
  const flows = useList<Flow>(base, '/flows')
  const [starting, start] = useState(false)
  const rows = list.data?.filter((r) => r.boardId === board) ?? []
  const current = runId ?? rows[0]?.id
  const line = lines.data?.lines.find((l) => l.id === params.get('lineId'))
  const apply = (name: string, value: string) => {
    const next = new URLSearchParams(query)
    if (value) next.set(name, value)
    else next.delete(name)
    if (name === 'lineId') next.delete('stageId')
    set(next, { replace: true })
  }
  const suffix = query.size ? '?' + query : ''
  return <>
    <Heading title={t('plugins.runs')} note={t('plugins.pluginResultsDontAffectOriginal')}>
      {caps.design !== false ? <Link className="button" to={root + '/flows'}>{t('plugins.backToFlow')}</Link> : null}
      {caps.operate ? <button type="button" aria-haspopup="dialog" onClick={() => start(true)}>{t('plugins.runManually')}</button> : null}
    </Heading>
    <div className="filters" role="group" aria-label={t('plugins.filterRuns')}>
      <select aria-label={t('plugins.releaseLine')} value={params.get('lineId') ?? ''} onChange={(e) => apply('lineId', e.target.value)}>
        <option value="">{t('plugins.allReleaseLines')}</option>
        {lines.data?.lines.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
      </select>
      <select aria-label={t('plugins.stage')} disabled={!line} value={params.get('stageId') ?? ''} onChange={(e) => apply('stageId', e.target.value)}>
        <option value="">{t('plugins.allStages')}</option>
        {line?.stages.filter((s) => s.kind !== 'tracking').map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
      </select>
      <select aria-label={t('common.status')} value={params.get('status') ?? ''} onChange={(e) => apply('status', e.target.value)}>
        <option value="">{t('plugins.allStatuses')}</option>
        {['succeeded', 'failed', 'timed_out', 'unknown', 'running', 'queued', 'canceled', 'skipped'].map((s) => <option key={s} value={s}>{states()[s]}</option>)}
      </select>
      <select aria-label={t('plugins.type')} value={params.get('kind') ?? ''} onChange={(e) => apply('kind', e.target.value)}>
        <option value="">{t('plugins.allTypes')}</option>
        {Object.entries(kinds()).map(([v, t]) => <option key={v} value={v}>{t}</option>)}
      </select>
      {params.get('sourceRunId') ? <span>{t('plugins.sourceBuild', { id: compactId(params.get('sourceRunId')) })}</span> : null}
      {query.size ? <button type="button" className="plain" onClick={() => set({}, { replace: true })}>{t('plugins.clearFilters')}</button> : null}
    </div>
    {list.error ? <Failure error={list.error} /> : list.isPending && !runId ? <Loading label={t('plugins.loadingRuns')} />
      : !current ? <p className="empty-note">{query.size ? t('plugins.noMatchingRuns') : t('plugins.noRunsYetEnabledFollow')}</p>
      : <div className="records">
        <nav aria-label={t('plugins.runs2')}>
          {rows.map((r) => <Link key={r.id} to={url + '/' + enc(r.id) + suffix} aria-current={r.id === current ? 'page' : undefined}>
            <strong>#{shortId(r.id)}<span>{outcome(r)}</span></strong>
            <small>{placeOf(lines.data?.lines, r)}</small>
            <small>{kinds()[r.kind] || r.kind} · <Time value={r.createdAt} /></small>
          </Link>)}
          {rows.length ? null : <p>{t('plugins.noMatchingRecords')}</p>}
        </nav>
        <RunDetail key={current} {...props} id={current} url={url} lines={lines.data?.lines} flows={flows.data} />
      </div>}
    {starting ? <ManualDialog base={base} url={url} flows={flows.data ?? []} error={flows.error} lines={lines.data?.lines} onClose={() => start(false)} /> : null}
  </>
}

function ManualDialog({ base, url, flows, error, lines, onClose }: {
  base: string
  url: string
  flows: Flow[]
  error: Error | null
  lines?: DeploymentLine[]
  onClose: () => void
}) {
  const a = useAction(base)
  const go = useNavigate()
  const enabled = flows.filter((f) => f.enabled)
  return <Dialog title={t('plugins.runPluginsManually')} busy={a.pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const form = new FormData(e.currentTarget)
      const f = enabled[Number(form.get('flow'))]
      if (!f) return
      void a.act(async () => {
        const res = await write<{ runId: string }>(base + flowPath(f.lineId, f.stageId) + '/runs', {
          sourceRunId: form.get('sourceRunId'), attemptId: form.get('attemptId'), reason: form.get('reason'), expectedRevision: f.revision,
        })
        if (res.runId) go(url + '/' + enc(res.runId))
        onClose()
        return live(() => t('plugins.submitted'))
      })
    }}>
      <p>{t('plugins.usesActiveFlowWithoutRedeploying')}</p>
      <Failure error={error} />
      {a.status}
      <fieldset disabled={a.pending}>
        <label>{t('plugins.activeFlow')}<select name="flow" required defaultValue={enabled.length ? 0 : ''}>
          {enabled.length ? null : <option value="" disabled>{t('plugins.noEnabledFlows')}</option>}
          {enabled.map((f, i) => <option key={f.lineId + f.stageId} value={i}>{placeOf(lines, f)}</option>)}
        </select></label>
        <label>{t('plugins.sourceBuildId')}<input name="sourceRunId" required autoComplete="off" /></label>
        <label>{t('plugins.deploymentAttemptId')}<input name="attemptId" required autoComplete="off" /></label>
        <label>{t('plugins.reason')}<input name="reason" required autoComplete="off" /></label>
        <footer>
          <button type="button" onClick={closeDialog}>{t('common.cancel')}</button>
          <button className="primary" disabled={!enabled.length}>{t('plugins.runPlugins')}</button>
        </footer>
      </fieldset>
    </form>
  </Dialog>
}

function RunDetail({ base, workspace, board, caps, id, url, lines, flows }: PanelProps & {
  id: string
  url: string
  lines?: DeploymentLine[]
  flows?: Flow[]
}) {
  const path = '/runs/' + enc(id)
  const q = useRead<Detail>(base, path, true, 5000)
  const versions = useList<Version>(scope(workspace), '/templates')
  const a = useAction(base)
  const { ask, dialog } = useAsk()
  const [logs, show] = useState(false)
  const r = q.data
  if (q.error) return <Failure error={q.error} />
  if (!r) return <Loading label={t('plugins.loadingRunResult')} />
  if (r.id !== id || r.boardId !== board) return <p className="message bad" role="alert">{t('plugins.runSourceDoesntMatch')}</p>
  const flow = flows?.find((f) => f.lineId === r.lineId && f.stageId === r.stageId)
  const sameFlow = flow?.revision === r.flowRevision ? flow : undefined
  const groupOf = (step: string) => (sameFlow?.groups.findIndex((g) => g.steps.some((s) => s.id === step)) ?? -1) + 1
  const named = new Set(r.steps?.map((s) => s.id))
  const loose = r.outputs?.filter((o) => !o.stepId || !named.has(o.stepId)) ?? []

  const command = (action: string, title: string, decision?: string) => a.act(async () => {
    const answer = await ask({
      title,
      text: action === 'retry' ? t('plugins.rerunsPluginsWithOriginalRun') : undefined,
      fields: [{ name: 'reason', label: t('plugins.reason') }, ...(decision === 'confirm' ? [{ name: 'evidence', label: t('plugins.verificationEvidence') }] : [])],
    })
    if (!answer) return null
    const res = await write<{ runId?: string }>(base + path + '/' + action, {
      reason: answer.reason, decision, evidence: answer.evidence, expectedRevision: r.revision,
    })
    return live(() => res.runId ? <>{t('plugins.submitted2')}<Link to={url + '/' + enc(res.runId)}>{t('plugins.viewNewRun', { id: shortId(res.runId) })}</Link></> : t('plugins.submitted'))
  })
  const outputs = (rows: Output[]) => rows.length ? <ul className="outputs">{rows.map((o) => {
    const root = base + path + '/outputs/' + enc(o.id)
    return <li key={o.id}>
      <span title={o.digest}>{t('plugins.pluginOutput', { name: o.name })}{o.locked ? <> <Pill>{t('plugins.kept')}</Pill></> : null}</span>
      {o.expired ? <small>{t('plugins.expiredOnlySummaryIsKept')}</small> : <span className="actions">
        <button type="button" className="plain" disabled={a.pending} onClick={() => a.act(async () => {
          const { response, ensureActive } = await fetchApi(root + '/download')
          const blob = await response.blob()
          ensureActive()
          const link = document.createElement('a')
          link.href = URL.createObjectURL(blob)
          link.download = o.name
          link.click()
          setTimeout(() => URL.revokeObjectURL(link.href), 10000)
          return live(() => t('plugins.downloaded', { name: o.name }))
        })}>{t('plugins.download')}</button>
        {caps.manage ? <button type="button" className="plain" disabled={a.pending} onClick={() =>
          a.act(() => changeState(ask, o.locked ? t('plugins.stopKeepingReport') : t('plugins.keepReport'), root + '/lock', o.revision, { locked: !o.locked }))}>
          {o.locked ? t('plugins.stopKeepingReport') : t('plugins.keepReport')}</button> : null}
      </span>}
    </li>
  })}</ul> : null

  return <section aria-label={t('plugins.runResult')}>
    <div className="row">
      <h3 className="panel-title">{t('plugins.runHeading', { id: shortId(id), placeOf: placeOf(lines, r) })}</h3>
      <span className="actions">
        {caps.operate ? r.execution === 'unknown' ? <>
          <button type="button" disabled={a.pending} onClick={() => command('reconcile', t('plugins.confirmDeliveryResult'), 'confirm')}>{t('plugins.confirmResult')}</button>
          <button type="button" disabled={a.pending} onClick={() => command('reconcile', t('plugins.abandonVerificationByName'), 'abandon')}>{t('plugins.abandonByName')}</button>
        </> : busyStates.includes(r.execution)
          ? <button type="button" disabled={a.pending} onClick={() => command('cancel', t('plugins.cancelRun'))}>{t('plugins.cancelRun')}</button>
          : <button type="button" className="primary" disabled={a.pending} onClick={() => command('retry', t('plugins.retryPlugins'))}>{t('plugins.retryPlugins')}</button> : null}
        <Pill tone={runTone(r.execution, r.check)}>{outcome(r)}</Pill>
      </span>
    </div>
    <p>{kinds()[r.kind] || r.kind}{sameFlow ? ' · ' + (triggers()[sameFlow.trigger] ?? sameFlow.trigger) : ''} · <Time value={r.createdAt} />{t('plugins.pluginResultsDontAffectOriginalDeployment')}</p>
    {a.status}
    {r.reason ? <p className="message warn">{explainCode(r.reason) ?? r.reason}</p> : null}
    {r.execution === 'unknown' ? <p className="message warn" role="alert">{t('plugins.deliveryResultIsUnverifiedAnd')}</p> : null}
    <div className="summary">
      {r.pipelineId ? <span>Pipeline #{r.pipelineId}</span> : null}
      {r.sha ? <span>SHA <code title={r.sha}>{r.sha.slice(0, 12)}</code></span> : null}
      {r.flowRevision ? <span>{t('plugins.flowRevision', { flowRevision: r.flowRevision })}</span> : null}
      {r.sourceRunId ? <Link to={runUrl(workspace, board!, r.sourceRunId)}>{t('plugins.sourceBuild2', { id: compactId(r.sourceRunId) })}</Link> : null}
    </div>
    {r.steps?.map((s) => {
      const version = versions.data?.find((v) => v.versionId === s.versionId)
      const group = groupOf(s.id)
      const files = r.outputs?.filter((o) => o.stepId === s.id) ?? []
      return <details key={s.id} className="step">
        <summary>
          {group ? <small>{t('plugins.group', { group })}</small> : null}
          <strong>{s.id === '@prepare' ? t('plugins.preparationScript') : version?.displayName ?? (s.versionId ? t('plugins.unknownComponent') : t('plugins.componentNotRun'))}</strong>
          <Pill tone={runTone(s.execution)}>{states()[s.execution] || s.execution}</Pill>
          <span>{[s.check || s.score != null ? checkText(s) : '', files.length ? t('plugins.outputCount', { count: files.length }) : ''].filter(Boolean).join(' · ') || '—'}</span>
        </summary>
        <p>{version ? t('plugins.version2', { version: version.version }) : ''}{s.reason ? ` · ${explainCode(s.reason) ?? s.reason}` : ''}
          {!s.reason && s.execution === 'succeeded' ? t('plugins.runEndedNormally') : ''}</p>
        {outputs(files)}
      </details>
    })}
    {loose.length ? <><h4>{t('plugins.otherOutputs')}</h4>{outputs(loose)}</> : null}
    {caps.edit ? <details className="step" onToggle={(e) => show(e.currentTarget.open)}>
      <summary><strong>{t('plugins.runLog')}</strong></summary>
      {logs ? <Logs path={base + path + '/logs'} live={busyStates.includes(r.execution)} /> : null}
    </details> : null}
    <Details data={r} title={t('plugins.runSnapshot')} />
    {dialog}
  </section>
}

function Logs({ path, live }: { path: string; live: boolean }) {
  const [lines, set] = useState<string[]>()
  const [error, fail] = useState('')
  useEffect(() => {
    const abort = new AbortController()
    let timer: number
    let cursor = ''
    async function poll() {
      try {
        const page = await request<{ items: (string | { message: string })[]; nextCursor?: string }>(
          path + '?after=' + enc(cursor), { signal: abort.signal })
        if (abort.signal.aborted) return
        const batch = page.items.map((x) => (typeof x === 'string' ? x : x.message))
        const incremental = !!cursor
        set((prev) => (incremental ? [...(prev ?? []), ...batch] : batch).slice(-2000))
        cursor = page.nextCursor || cursor
        timer = window.setTimeout(poll, live ? 3000 : 15000)
      } catch (e) {
        if (!abort.signal.aborted) {
          set([])
          fail(explain(e))
        }
      }
    }
    void poll()
    return () => {
      abort.abort()
      clearTimeout(timer)
    }
  }, [path, live])
  return <pre tabIndex={0} aria-label={t('plugins.runLog')}>{error || (lines ? lines.join('\n') || t('plugins.noLogYet') : t('plugins.loadingLog'))}</pre>
}
