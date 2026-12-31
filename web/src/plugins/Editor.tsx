import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, Play, Plus } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, request } from '../api'
import type { DeploymentLine } from '../deploymentLineContracts'
import { queries } from '../queries'
import { workspaceUrl } from '../routes'
import { Dialog, Loading } from '../ui'
import { enc, key, newId, scope, useList, useRead, write, type Flow, type PanelProps, type Step, type Version } from './api'
import { FlowCanvas } from './FlowCanvas'
import { brokenReference, categoryOf, firstIncomplete, latestVersions, placeStep, swapGroups } from './flowModel'
import { closeDialog, Details, Failure, Pill, SearchBox, TestResult, Tile, useAction } from './Shared'
import { StepInspector, type Defaults } from './StepInspector'
import { draftKey, flowPath, triggers } from './Summary'
import { live, t } from '../i18n'

export function Editor(props: PanelProps) {
  const { workspace, board, base } = props
  const client = useQueryClient()
  const lines = useQuery(queries.lines(workspace, board!))
  const [params, set] = useSearchParams()
  const options = lines.data?.lines ?? []
  const line = options.find((l) => l.id === params.get('line')) ?? (!params.has('line') ? options[0] : undefined)
  const stages = line?.stages.filter((s) => s.kind !== 'tracking') ?? []
  const stage = stages.find((s) => s.id === params.get('stage')) ?? (!params.has('stage') ? stages[0] : undefined)
  const path = flowPath(line?.id ?? '', stage?.id ?? '')
  const q = useRead<Flow>(base, path, !!stage)
  const flows = useList<Flow>(base, '/flows')
  const versions = useList<Version>(scope(workspace), '/templates')
  if (lines.error || versions.error) return <Failure error={lines.error || versions.error} />
  if (lines.isPending || versions.isPending) return <Loading label={t('flows.loadingFlow')} />

  // 計數與畫布一致，尚未儲存的草稿也計入。
  const count = (id: string, current?: Flow) => {
    const other = flowPath(line!.id, id)
    const flow = current ?? (props.caps.edit ? client.getQueryData<Flow>(draftKey(base, other)) : undefined)
      ?? flows.data?.find((f) => f.lineId === line!.id && f.stageId === id)
    return flow?.groups?.reduce((n, g) => n + g.steps.length, 0) ?? 0
  }
  const head = ({ pill, actions, current }: HeadSlots) => <header className="editor-head">
    <div className="row">
      <div className="actions">
        <h2>{t('flows.followUpFlow2')}</h2>
        <select aria-label={t('flows.releaseLine')} value={line?.id ?? ''} onChange={(e) => set({ line: e.target.value })}>
          {line ? null : <option value="" disabled>{t('flows.selectReleaseLine')}</option>}
          {options.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
        </select>
        {pill}
      </div>
      <div className="actions">{actions}</div>
    </div>
    <div className="stages ds-switch" role="group" aria-label={t('flows.deploymentStage')}>
      {stages.map((s) => <button className="ds-option" type="button" aria-pressed={s === stage} key={s.id} onClick={() => set({ line: line!.id, stage: s.id })}>
        {s.name}<b className="ds-tab-count" aria-label={t('flows.componentCount2', { count: count(s.id, s === stage ? current : undefined) })}>{count(s.id, s === stage ? current : undefined)}</b>
      </button>)}
    </div>
  </header>

  if (!stage) return <>{head({})}<p className="empty-note">{t('flows.selectStageThatDeploys')}</p></>
  if (q.error) return <>{head({})}<Failure error={q.error} /></>
  if (!q.data) return <>{head({})}<Loading label={t('flows.loadingFlow')} /></>
  return <Workbench key={path} {...props} path={path} stage={stage} saved={q.data} versions={versions.data} head={head} />
}

interface HeadSlots {
  pill?: ReactNode
  actions?: ReactNode
  current?: Flow
}
type WorkbenchProps = PanelProps & {
  path: string
  stage: DeploymentLine['stages'][number]
  saved: Flow
  versions: Version[]
  head: (slots: HeadSlots) => ReactNode
}
type Panel = { kind: 'choose'; target: number } | { kind: 'trigger' } | { kind: 'source' }

function Workbench({ base, path, stage, saved, versions, caps, workspace, head }: WorkbenchProps) {
  const client = useQueryClient()
  const draft = draftKey(base, path)
  // 受控欄位需要同步更新，另存一份供切換分頁後還原。
  const [local, setLocal] = useState(() => client.getQueryData<Flow>(draft))
  const [params, route] = useSearchParams()
  const [selected, select] = useState('')
  const [search, filter] = useState('')
  const [warning, warn] = useState<ReactNode>()
  const [panel, open] = useState<Panel>()
  const inspector = useRef<HTMLElement>(null)
  const action = useAction(base)
  const dirty = !!local && caps.edit
  const flow = dirty ? local : saved
  const groups = flow.groups ?? []
  const available = versions.filter((v) => v.status === 'published')
  const templates = latestVersions(available)
  const requested = caps.edit ? available.find((v) => v.versionId === params.get('version')) : undefined
  const find = (s: Step) => versions.find((v) => v.versionId === s.versionId)
  const steps = groups.flatMap((g) => g.steps)
  const step = steps.find((s) => s.id === selected) ?? steps[0]
  const index = groups.findIndex((g) => g.steps.includes(step))

  const used = [...new Set(steps.map((s) => s.versionId))].filter((id) => versions.some((v) => v.versionId === id))
  const defaults = useQueries({
    queries: used.map((id) => ({
      queryKey: [...key(base), '/defaults/' + enc(id)],
      queryFn: ({ signal }: { signal: AbortSignal }) => request<Defaults>(base + '/defaults/' + enc(id), { signal }),
      retry: false,
    })),
  })
  const defaultsOf = (id?: string) => defaults[used.indexOf(id ?? '')]

  const update = (change: Partial<Flow>) => {
    if (!caps.edit) return
    const next = { ...flow, ...change }
    setLocal(next)
    client.setQueryData(draft, next)
  }
  const reset = () => {
    setLocal(undefined)
    client.removeQueries({ queryKey: draft, exact: true })
    warn(undefined)
    action.clear()
  }
  function arrange(next: Flow['groups']) {
    const broken = brokenReference(next, find)
    if (broken) {
      warn(live(() => t('flows.stillUsesThisOutputRemove', { find: find(broken)?.displayName ?? t('flows.laterComponent') })))
      return false
    }
    warn(undefined)
    update({ groups: next })
    return true
  }
  function place(s: Step, target: number) {
    if (arrange(placeStep(groups, s, target, newId()))) select(target < 0 ? '' : s.id)
  }
  function add(versionId: string, target = groups.length) {
    if (!caps.edit || action.pending || !available.some((v) => v.versionId === versionId)) return
    place({ id: newId(), versionId, enabled: true, overrides: {}, onError: 'continue' }, target)
  }
  function choose(id: string) {
    select(id)
    if (window.matchMedia('(max-width: 960px)').matches) inspector.current?.scrollIntoView({ block: 'start' })
  }
  function submit(command: '' | '/validate' | '/test') {
    warn(undefined)
    const invalid = inspector.current?.querySelector<HTMLInputElement>(':is(input, select):invalid')
    if (invalid) return void invalid.reportValidity()
    if (command === '/test' && !steps.some((s) => s.enabled)) return warn(live(() => t('flows.addAndEnableAtLeast')))
    const incomplete = firstIncomplete(groups, find)
    if (incomplete) {
      action.clear()
      choose(incomplete.step.id)
      return warn(live(() => t('flows.isMissingRequiredInputChoose', { displayName: find(incomplete.step)?.displayName ?? '', join: incomplete.inputs.join(t('common.comma')) })))
    }
    void action.act(async () => {
      const { source, artifacts, trigger, enabled, topologyRevision, defaultsRevision, revision } = flow
      const payload = {
        source,
        artifacts: artifacts?.job || artifacts?.paths?.length ? artifacts : undefined,
        trigger, enabled, topologyRevision, defaultsRevision,
        expectedRevision: revision,
        groups: groups.map(({ id, steps }) => ({
          id,
          steps: steps.map(({ id, versionId, enabled, overrides, onError, bindings }) =>
            ({ id, versionId, enabled, overrides, onError, bindings })),
        })),
      }
      const res = await write<{ testRunId?: string; errors?: unknown[] }>(base + path + command, payload, command ? 'POST' : 'PUT')
      if (res.errors?.length) return <Details open title={t('flows.fixFlow')} data={res.errors} />
      if (res.testRunId) return <TestResult base={scope(workspace)} id={res.testRunId} />
      if (command) return live(() => t('flows.checkPassedYouCanSave'))
      setLocal(undefined)
      client.removeQueries({ queryKey: draft, exact: true })
      return live(() => t('flows.savedNewSettingsApplyTo'))
    })
  }
  const conflict = action.error instanceof ApiError && action.error.code === 'revision_conflict'

  return <>
    {head({
      current: flow,
      pill: caps.edit ? dirty ? <Pill tone="warn">{t('flows.unsaved')}</Pill> : null : <Pill>{t('flows.readOnly')}</Pill>,
      actions: caps.edit ? <fieldset className="actions" disabled={action.pending}>
        <label className="inline"><input type="checkbox" checked={!!flow.enabled} onChange={(e) => update({ enabled: e.target.checked })} />{t('flows.enableFlow')}</label>
        {dirty ? <button type="button" aria-label={t('flows.discardUnsavedDraft')} onClick={reset}>{t('flows.discard')}</button> : null}
        <button type="button" onClick={() => submit('/validate')}>{t('flows.check')}</button>
        <button type="button" title={t('flows.sendsNoNotificationsAndDoesnt')} onClick={() => submit('/test')}><Play size={16} aria-hidden="true" />{t('flows.isolatedTestRun2')}</button>
        <button type="button" className="primary" onClick={() => submit('')}>{t('flows.saveFlow')}</button>
      </fieldset> : <Pill tone={flow.enabled ? 'ok' : undefined}>{flow.enabled ? t('common.enabled') : t('flows.disabled')}</Pill>,
    })}
    <div className="editor-messages">
      {requested ? <div className="message" role="status">
        <div>{t('flows.addToDraft', { displayName: requested.displayName, version: requested.version, name: stage.name })}</div>
        <button type="button" className="primary" disabled={action.pending} onClick={() => {
          add(requested.versionId)
          params.delete('version')
          route(params, { replace: true })
        }}>{t('flows.addComponent')}</button>
      </div> : null}
      {warning ? <p className="message warn" role="alert">{warning}</p> : null}
      {action.status}
      {conflict ? <div className="message warn conflict">
        <div className="actions">
          <button type="button" onClick={() => client.invalidateQueries({ queryKey: draft.slice(1) })}>{t('flows.reloadCurrentSettings')}</button>
          <button type="button" onClick={() => {
            update({ revision: saved.revision, topologyRevision: saved.topologyRevision, defaultsRevision: saved.defaultsRevision })
            action.clear()
          }}>{t('flows.keepDraftOnLatestRevision')}</button>
        </div>
        <Details title={t('flows.serverVersion')} data={saved} />
        <Details title={t('flows.myDraft')} data={flow} />
      </div> : null}
    </div>
    <div className={'editor' + (caps.edit ? '' : ' viewer')}>
      {caps.edit ? <section className="palette" aria-label={t('flows.componentLibrary')}>
        <h3 className="panel-title">{t('flows.componentLibrary')}</h3>
        <SearchBox label={t('flows.searchComponents')} value={search} onChange={filter} />
        {templates.filter((v) => (v.displayName + v.category + categoryOf(v.category).label).toLowerCase().includes(search.toLowerCase()))
          .map((v) => <button type="button" className="item" key={v.versionId} disabled={action.pending} draggable
            aria-label={t('flows.addVersion', { displayName: v.displayName, label: categoryOf(v.category).label, version: v.version })} title={t('flows.dragIntoFlowOrSelect')}
            onDragStart={(e) => {
              e.dataTransfer.setData('version', v.versionId)
              e.dataTransfer.effectAllowed = 'copy'
            }}
            onClick={() => add(v.versionId)}>
            <Tile category={v.category} /><span>{v.displayName}<small>{categoryOf(v.category).label}</small></span>
            <Plus size={17} aria-hidden="true" />
          </button>)}
        {templates.length ? <p>{t('flows.dragIntoFlowOrSelectTo')}</p> : <p>{t('flows.noPublishedComponents')}</p>}
        <Link className="plain" to={workspaceUrl(workspace) + '/plugins/templates'}>{t('flows.manageComponentLibrary')}<ArrowUpRight size={14} aria-hidden="true" /></Link>
      </section> : null}
      <FlowCanvas stage={stage.name} flow={flow} find={find} selected={step?.id} disabled={action.pending} readOnly={!caps.edit}
        defaults={new Map(used.map((id) => [id, defaultsOf(id)?.data?.overrides ?? {}]))}
        onSelect={choose} onChoose={(target) => open({ kind: 'choose', target })}
        onDropStep={(id, target) => {
          const moved = steps.find((s) => s.id === id)
          if (moved && caps.edit && !action.pending) place(moved, target)
        }}
        onDropVersion={add} onTrigger={() => open({ kind: 'trigger' })} onSource={() => open({ kind: 'source' })} />
      <section className="inspector" aria-label={t('flows.componentSettings')} ref={inspector}>
        {step ? <StepInspector key={step.id} base={base} step={step} index={index} groups={groups} versions={versions}
          defaults={defaultsOf(step.versionId)?.data} defaultsError={defaultsOf(step.versionId)?.error ?? null}
          disabled={action.pending} readOnly={!caps.edit} onPlace={place}
          onReorder={(to) => arrange(swapGroups(groups, index, to))} onCopy={() => place({ ...step, id: newId() }, index)}
          onDefaults={(delta) => { if (dirty) update({ defaultsRevision: flow.defaultsRevision + delta }) }} />
          : <><h3 className="panel-title">{t('flows.componentSettings')}</h3><p>{t('flows.selectActionFromComponentLibrary')}</p></>}
      </section>
    </div>
    {panel?.kind === 'choose' ? <Dialog title={panel.target === groups.length ? t('flows.addNextGroup') : t('flows.addToGroupInParallel', { position: panel.target + 1 })} onClose={() => open(undefined)}>
      {templates.map((v) => <button type="button" className="item" key={v.versionId} onClick={(e) => {
        add(v.versionId, panel.target)
        closeDialog(e)
      }}>
        <Tile category={v.category} /><span>{v.displayName}<small>{categoryOf(v.category).label} · {v.version}</small></span>
        <Plus size={17} aria-hidden="true" />
      </button>)}
      {templates.length ? null : <p>{t('flows.noPublishedComponents')}</p>}
    </Dialog> : null}
    {panel?.kind === 'trigger' ? <Dialog title={t('flows.whenFollowUpFlowStarts')} onClose={() => open(undefined)}>
      <form onSubmit={(e) => {
        e.preventDefault()
        update({ trigger: String(new FormData(e.currentTarget).get('trigger')) })
        closeDialog(e)
      }}>
        <fieldset disabled={!caps.edit}>
          <label>{t('flows.stageEvent')}<select name="trigger" defaultValue={flow.trigger}>
            {Object.entries(triggers()).map(([v, t]) => <option value={v} key={v}>{t}</option>)}
          </select></label>
          <p>{t('flows.huskyReceivesAndVerifiesEvent')}</p>
          <DialogActions editable={caps.edit} />
        </fieldset>
      </form>
    </Dialog> : null}
    {panel?.kind === 'source' ? <SourceDialog flow={flow} scripts={available.filter((v) => !v.schema.connections?.length)} editable={caps.edit} onApply={update} onClose={() => open(undefined)} /> : null}
  </>
}

function DialogActions({ editable }: { editable: boolean }) {
  return editable ? <footer>
    <button type="button" onClick={closeDialog}>{t('flows.canceled')}</button>
    <button className="primary">{t('common.apply')}</button>
  </footer> : null
}

function SourceDialog({ flow, scripts, editable, onApply, onClose }: {
  flow: Flow
  scripts: Version[]
  editable: boolean
  onApply: (change: Partial<Flow>) => void
  onClose: () => void
}) {
  const [mode, setMode] = useState(flow.source?.mode ?? 'sha')
  return <Dialog title={t('flows.sourceCodeSettings')} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const paths = String(data.get('paths')).split(/[\n,]/).map((p) => p.trim()).filter(Boolean)
      onApply({
        source: mode === 'prepared' ? { mode, scriptVersionId: String(data.get('script')) } : { mode },
        artifacts: { job: String(data.get('job')).trim(), paths },
      })
      closeDialog(e)
    }}>
      <fieldset disabled={!editable}>
        <label>{t('flows.sourceMethod')}<select value={mode} onChange={(e) => setMode(e.target.value)}>
          <option value="sha">{t('flows.getAutomaticallyByVersion')}</option>
          <option value="prepared">{t('flows.approvedPreparationScript')}</option>
          <option value="none">{t('flows.dontGetSourceCode')}</option>
        </select></label>
        {mode === 'prepared' ? <label>{t('flows.preparationScriptVersion')}
          <select name="script" required defaultValue={flow.source?.scriptVersionId ?? ''}>
            <option value="" disabled>{t('common.selectOption')}</option>
            {scripts.map((v) => <option key={v.versionId} value={v.versionId}>{v.displayName} · {v.version}</option>)}
          </select>
        </label> : null}
        <p>{t('flows.pinnedToThisCommitSha')}</p>
        <hr />
        <label>{t('flows.finalArtifactJob')}<input name="job" defaultValue={flow.artifacts?.job ?? ''} autoComplete="off" /></label>
        <label>{t('flows.artifactPathsOnePerLine')}<textarea name="paths" rows={3} spellCheck={false} defaultValue={flow.artifacts?.paths?.join('\n') ?? ''} /></label>
        <DialogActions editable={editable} />
      </fieldset>
    </form>
  </Dialog>
}
