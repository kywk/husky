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
  if (lines.isPending || versions.isPending) return <Loading label="讀取流程…" />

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
        <h2>後續流程</h2>
        <select aria-label="發佈線" value={line?.id ?? ''} onChange={(e) => set({ line: e.target.value })}>
          {line ? null : <option value="" disabled>選擇發佈線</option>}
          {options.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
        </select>
        {pill}
      </div>
      <div className="actions">{actions}</div>
    </div>
    <div className="stages ds-switch" role="group" aria-label="部署階段">
      {stages.map((s) => <button className="ds-option" type="button" aria-pressed={s === stage} key={s.id} onClick={() => set({ line: line!.id, stage: s.id })}>
        {s.name}<b className="ds-tab-count" aria-label={`${count(s.id, s === stage ? current : undefined)} 個元件`}>{count(s.id, s === stage ? current : undefined)}</b>
      </button>)}
    </div>
  </header>

  if (!stage) return <>{head({})}<p className="empty-note">請選擇可部署階段。</p></>
  if (q.error) return <>{head({})}<Failure error={q.error} /></>
  if (!q.data) return <>{head({})}<Loading label="讀取流程…" /></>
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
  const [warning, warn] = useState('')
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
    warn('')
    action.clear()
  }
  function arrange(next: Flow['groups']) {
    const broken = brokenReference(next, find)
    if (broken) {
      warn(`「${find(broken)?.displayName ?? '下游元件'}」仍引用這個輸出，請先取消引用。`)
      return false
    }
    warn('')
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
    warn('')
    const invalid = inspector.current?.querySelector<HTMLInputElement>(':is(input, select):invalid')
    if (invalid) return void invalid.reportValidity()
    if (command === '/test' && !steps.some((s) => s.enabled)) return warn('請先加入並啟用至少一個元件。')
    const incomplete = firstIncomplete(groups, find)
    if (incomplete) {
      action.clear()
      choose(incomplete.step.id)
      return warn(`「${find(incomplete.step)?.displayName}」缺少必要輸入 ${incomplete.inputs.join('、')}。請在元件設定指定前組輸出。`)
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
      if (res.errors?.length) return <Details open title="請修正流程" data={res.errors} />
      if (res.testRunId) return <TestResult base={scope(workspace)} id={res.testRunId} />
      if (command) return '檢查通過，可以儲存。'
      setLocal(undefined)
      client.removeQueries({ queryKey: draft, exact: true })
      return '已儲存。新設定只套用於後續事件。'
    })
  }
  const conflict = action.error instanceof ApiError && action.error.code === 'revision_conflict'

  return <>
    {head({
      current: flow,
      pill: caps.edit ? dirty ? <Pill tone="warn">未儲存</Pill> : null : <Pill>唯讀</Pill>,
      actions: caps.edit ? <fieldset className="actions" disabled={action.pending}>
        <label className="inline"><input type="checkbox" checked={!!flow.enabled} onChange={(e) => update({ enabled: e.target.checked })} />啟用流程</label>
        {dirty ? <button type="button" aria-label="捨棄未儲存草稿" onClick={reset}>捨棄</button> : null}
        <button type="button" onClick={() => submit('/validate')}>檢查</button>
        <button type="button" title="不外送通知，也不影響部署" onClick={() => submit('/test')}><Play size={16} aria-hidden="true" />隔離試跑</button>
        <button type="button" className="primary" onClick={() => submit('')}>儲存流程</button>
      </fieldset> : <Pill tone={flow.enabled ? 'ok' : undefined}>{flow.enabled ? '已啟用' : '已停用'}</Pill>,
    })}
    <div className="editor-messages">
      {requested ? <div className="message" role="status">
        <div>將 {requested.displayName} {requested.version} 加到 {stage.name} 的草稿？</div>
        <button type="button" className="primary" disabled={action.pending} onClick={() => {
          add(requested.versionId)
          params.delete('version')
          route(params, { replace: true })
        }}>確認加入</button>
      </div> : null}
      {warning ? <p className="message warn" role="alert">{warning}</p> : null}
      {action.status}
      {conflict ? <div className="message warn conflict">
        <div className="actions">
          <button type="button" onClick={() => client.invalidateQueries({ queryKey: draft.slice(1) })}>重讀目前設定</button>
          <button type="button" onClick={() => {
            update({ revision: saved.revision, topologyRevision: saved.topologyRevision, defaultsRevision: saved.defaultsRevision })
            action.clear()
          }}>保留草稿，採用最新修訂</button>
        </div>
        <Details title="伺服器版本" data={saved} />
        <Details title="我的草稿" data={flow} />
      </div> : null}
    </div>
    <div className={'editor' + (caps.edit ? '' : ' viewer')}>
      {caps.edit ? <section className="palette" aria-label="元件庫">
        <h3 className="panel-title">元件庫</h3>
        <SearchBox label="搜尋元件" value={search} onChange={filter} />
        {templates.filter((v) => (v.displayName + v.category + categoryOf(v.category).label).toLowerCase().includes(search.toLowerCase()))
          .map((v) => <button type="button" className="item" key={v.versionId} disabled={action.pending} draggable
            aria-label={`加入 ${v.displayName}，${categoryOf(v.category).label}，版本 ${v.version}`} title="拖到流程中，或按一下加在最後一組之後"
            onDragStart={(e) => {
              e.dataTransfer.setData('version', v.versionId)
              e.dataTransfer.effectAllowed = 'copy'
            }}
            onClick={() => add(v.versionId)}>
            <Tile category={v.category} /><span>{v.displayName}<small>{categoryOf(v.category).label}</small></span>
            <Plus size={17} aria-hidden="true" />
          </button>)}
        {templates.length ? <p>拖到流程中，或按 ＋ 加在最後一組之後。</p> : <p>尚無已發布的元件。</p>}
        <Link className="plain" to={workspaceUrl(workspace) + '/plugins/templates'}>管理元件庫<ArrowUpRight size={14} aria-hidden="true" /></Link>
      </section> : null}
      <FlowCanvas stage={stage.name} flow={flow} find={find} selected={step?.id} disabled={action.pending} readOnly={!caps.edit}
        defaults={new Map(used.map((id) => [id, defaultsOf(id)?.data?.overrides ?? {}]))}
        onSelect={choose} onChoose={(target) => open({ kind: 'choose', target })}
        onDropStep={(id, target) => {
          const moved = steps.find((s) => s.id === id)
          if (moved && caps.edit && !action.pending) place(moved, target)
        }}
        onDropVersion={add} onTrigger={() => open({ kind: 'trigger' })} onSource={() => open({ kind: 'source' })} />
      <section className="inspector" aria-label="元件設定" ref={inspector}>
        {step ? <StepInspector key={step.id} base={base} step={step} index={index} groups={groups} versions={versions}
          defaults={defaultsOf(step.versionId)?.data} defaultsError={defaultsOf(step.versionId)?.error ?? null}
          disabled={action.pending} readOnly={!caps.edit} onPlace={place}
          onReorder={(to) => arrange(swapGroups(groups, index, to))} onCopy={() => place({ ...step, id: newId() }, index)}
          onDefaults={(delta) => { if (dirty) update({ defaultsRevision: flow.defaultsRevision + delta }) }} />
          : <><h3 className="panel-title">元件設定</h3><p>從元件庫選取一個動作，開始編排流程。</p></>}
      </section>
    </div>
    {panel?.kind === 'choose' ? <Dialog title={panel.target === groups.length ? '新增下一組' : `平行加入第 ${panel.target + 1} 組`} onClose={() => open(undefined)}>
      {templates.map((v) => <button type="button" className="item" key={v.versionId} onClick={(e) => {
        add(v.versionId, panel.target)
        closeDialog(e)
      }}>
        <Tile category={v.category} /><span>{v.displayName}<small>{categoryOf(v.category).label} · {v.version}</small></span>
        <Plus size={17} aria-hidden="true" />
      </button>)}
      {templates.length ? null : <p>尚無已發布的元件。</p>}
    </Dialog> : null}
    {panel?.kind === 'trigger' ? <Dialog title="何時啟動後續流程" onClose={() => open(undefined)}>
      <form onSubmit={(e) => {
        e.preventDefault()
        update({ trigger: String(new FormData(e.currentTarget).get('trigger')) })
        closeDialog(e)
      }}>
        <fieldset disabled={!caps.edit}>
          <label>階段事件<select name="trigger" defaultValue={flow.trigger}>
            {Object.entries(triggers).map(([v, t]) => <option value={v} key={v}>{t}</option>)}
          </select></label>
          <p>由 Husky 接收並核對事件，不必修改原專案。</p>
          <DialogActions editable={caps.edit} />
        </fieldset>
      </form>
    </Dialog> : null}
    {panel?.kind === 'source' ? <SourceDialog flow={flow} scripts={available.filter((v) => !v.schema.connections?.length)} editable={caps.edit} onApply={update} onClose={() => open(undefined)} /> : null}
  </>
}

function DialogActions({ editable }: { editable: boolean }) {
  return editable ? <footer>
    <button type="button" onClick={closeDialog}>取消</button>
    <button className="primary">套用</button>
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
  return <Dialog title="原始碼設定" onClose={onClose}>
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
        <label>取得方式<select value={mode} onChange={(e) => setMode(e.target.value)}>
          <option value="sha">依版本自動取得</option>
          <option value="prepared">核准的準備腳本</option>
          <option value="none">不取得原始碼</option>
        </select></label>
        {mode === 'prepared' ? <label>準備腳本版本
          <select name="script" required defaultValue={flow.source?.scriptVersionId ?? ''}>
            <option value="" disabled>請選擇</option>
            {scripts.map((v) => <option key={v.versionId} value={v.versionId}>{v.displayName} · {v.version}</option>)}
          </select>
        </label> : null}
        <p>固定使用此次 Commit SHA，隔離準備後唯讀提供給元件。</p>
        <hr />
        <label>最終產物 Job<input name="job" defaultValue={flow.artifacts?.job ?? ''} autoComplete="off" /></label>
        <label>產物路徑（每行一條）<textarea name="paths" rows={3} spellCheck={false} defaultValue={flow.artifacts?.paths?.join('\n') ?? ''} /></label>
        <DialogActions editable={editable} />
      </fieldset>
    </form>
  </Dialog>
}
