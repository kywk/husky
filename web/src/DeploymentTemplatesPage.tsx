import { compactId, shortName } from './displayText'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent } from 'react'
import { Link } from 'react-router'
import { ApiError, api, isUnavailable } from './api'
import type { ApplyDeploymentTemplate, DeploymentTemplateDraft, DeploymentTemplateVersion } from './deploymentTemplateContracts'
import { queries } from './queries'
import { boardUrl, useWorkspace } from './routes'
import { describeSuccessBranchOverlap } from './successBranchOverlap'
import { BranchPatternFields, readBranchPatterns } from './SettingsFields'
import { TemplateTopologyFields, editTopology, readTopology } from './TemplateTopologyFields'
import { Badge, Dialog, Empty, LoadError, Loading, Notice, Time } from './ui'
import './deployment-templates.css'

const initialDraft: DeploymentTemplateDraft = {
  name: '',
  baseBranch: 'main',
  ticketBranchPattern: 'ticket/*',
  lines: [{ id: 'default', name: '預設', stages: [
    { id: 'dev', name: 'DEV', kind: 'deploy', targetId: 'dev', upstreamTargetId: 'sit' },
    { id: 'sit', name: 'SIT', kind: 'deploy', targetId: 'sit', upstreamTargetId: 'uat' },
    { id: 'uat', name: 'UAT', kind: 'deploy', targetId: 'uat' },
    { id: 'release', name: '正式發版', kind: 'release' },
  ] }],
  targets: [
    { id: 'dev', name: 'DEV', environment: 'DEV' },
    { id: 'sit', name: 'SIT', environment: 'SIT' },
    { id: 'uat', name: 'UAT', environment: 'UAT' },
  ],
}

export function DeploymentTemplatesPage() {
  const { workspace } = useWorkspace()
  const client = useQueryClient()
  const options = queries.templates(workspace.id)
  const catalog = useQuery(options)
  const [selectedId, setSelectedId] = useState('')
  const [editor, setEditor] = useState<{ version?: DeploymentTemplateVersion }>()
  const [saved, setSaved] = useState('')
  const selected = catalog.data?.templates.find(({ templateId }) => templateId === selectedId) ?? catalog.data?.templates[0]

  async function refresh() {
    await client.invalidateQueries({ queryKey: options.queryKey })
  }

  return <section className="page-stack templates-page">
    <header className="ds-head">
      <h1 className="ds-title">部署樣板</h1>
      {catalog.isSuccess && !editor ? <button className="button primary" type="button" onClick={() => {
        setSaved('')
        setEditor({})
      }}><Plus size={17} aria-hidden="true" />新增樣板</button> : null}
      <p className="ds-lead">管理 {workspace.name} 的接入預設與部署設定版本。</p>
    </header>
    <div role="status" className="template-feedback">{saved ? <Notice tone="success">{saved}</Notice> : null}</div>
    {catalog.isPending ? <Loading label="讀取部署樣板…" /> : null}
    {catalog.isError ? <LoadError error={catalog.error} retry={() => void catalog.refetch()} /> : null}
    {editor && !isUnavailable(catalog.error) ? <TemplateEditor workspaceId={workspace.id} version={editor.version}
      cancel={() => setEditor(undefined)} refresh={refresh} saved={async (version) => {
        await refresh()
        setSelectedId(version.templateId)
        setEditor(undefined)
        setSaved(`已儲存 ${version.name} v${version.version}。`)
      }} /> : null}
    {catalog.isSuccess && !editor ? (selected ? <>
      <div className="form template-selector">
        <label htmlFor="deployment-template">工作區樣板</label>
        <select name="template" id="deployment-template" value={selected.templateId} onChange={(event) => {
          setSelectedId(event.target.value)
          setSaved('')
        }}>
          {catalog.data.templates.map(({ templateId, name }) => <option key={templateId} value={templateId} title={name}>
            {compactId(name)}{catalog.data.defaultTemplateId === templateId ? '（接入預設）' : ''}
          </option>)}
        </select>
      </div>
      <TemplateDetails key={selected.templateId} latest={selected}
        isDefault={catalog.data.defaultTemplateId === selected.templateId} refresh={refresh} edit={() => {
          setSaved('')
          setEditor({ version: selected })
        }} />
    </> : <Empty title="尚未建立部署樣板">建立第一份樣板即可為新服務設定接入預設。</Empty>) : null}
  </section>
}

function TemplateDetails({ latest, isDefault, edit, refresh }: {
  latest: DeploymentTemplateVersion
  isDefault: boolean
  edit: () => void
  refresh: () => Promise<void>
}) {
  const result = useQuery(queries.templateVersions(latest.workspaceId, latest.templateId))
  const [versionNumber, setVersionNumber] = useState<number>()
  const history = isUnavailable(result.error) ? [] : (result.data ?? []).filter(({ version }) => version < latest.version)
  const selected = versionNumber === undefined ? latest : history.find(({ version }) => version === versionNumber)
  const makeDefault = useMutation({
    mutationFn: (templateId: string | null) => api.setDefaultDeploymentTemplate(latest.workspaceId, templateId),
    onSuccess: refresh,
  })

  return <>
    <section className="surface form template-details">
      <div className="section-heading template-heading">
        <div className="button-row"><h2 title={latest.name}>{shortName(latest.name)}</h2>{isDefault ? <Badge tone="info">接入預設</Badge> : null}</div>
        <div className="button-row">
          <button className="button" type="button" disabled={makeDefault.isPending}
            onClick={() => makeDefault.mutate(isDefault ? null : latest.templateId)}>
            {isDefault ? '清除接入預設' : '設為接入預設'}
          </button>
          <button className="button" type="button" onClick={edit}><Pencil size={15} aria-hidden="true" />編輯最新版</button>
        </div>
      </div>
      <div role="status" className="template-feedback">{makeDefault.isSuccess ? <Notice tone="success">
        {isDefault ? '已設為新服務的接入預設。' : '已清除接入預設。'}
      </Notice> : null}</div>
      {makeDefault.isError ? <Notice tone="danger">{makeDefault.error.message}</Notice> : null}
      <div className="template-version-row">
        <label>版本歷史<select name="version" value={versionNumber ?? ''} onChange={(event) => {
          setVersionNumber(event.target.value === '' ? undefined : Number(event.target.value))
        }}>
          <option value="">v{latest.version}（最新版）</option>
          {history.map(({ version, name }) => <option key={version} value={version}>v{version} · {name}</option>)}
          {versionNumber !== undefined && !selected ? <option value={versionNumber}>v{versionNumber}（暫時無法讀取）</option> : null}
        </select></label>
        {selected ? <p className="muted"><Time value={selected.createdAt} /> · {shortName(selected.createdBy)}</p> : null}
      </div>
      {result.isPending ? <Loading label="讀取舊版本…" /> : null}
      {result.isError ? <LoadError error={result.error} retry={() => void result.refetch()} /> : null}
      {selected ? <TemplatePreview version={selected} /> : null}
    </section>
    {selected ? <ApplyTemplate version={selected} /> : null}
  </>
}

function TemplatePreview({ version }: { version: DeploymentTemplateVersion }) {
  const targets = new Map(version.targets.map((target) => [target.id, target]))
  const usedTargets = new Set(version.lines.flatMap(({ stages }) => stages.map(({ targetId }) => targetId)))
  const unusedTargets = version.targets.filter(({ id }) => !usedTargets.has(id))
  return <>
    <dl className="facts template-facts">
      <div><dt>基底分支</dt><dd><code>{version.baseBranch}</code></dd></div>
      <div><dt>工單分支比對規則</dt><dd className="template-branch-patterns">
        {(version.ticketBranchPatterns ?? [version.ticketBranchPattern]).map((pattern, index) => <code key={index}>{pattern}</code>)}
      </dd></div>
    </dl>
    {version.lines.map((line) => <div className="template-line" key={line.id}>
      <h3 title={line.name}>{shortName(line.name)}</h3>
      <ol className="template-stages">
        {line.stages.map((stage) => {
          const target = targets.get(stage.targetId ?? '')
          const upstream = targets.get(stage.upstreamTargetId ?? '')
          return <li key={stage.id}>
            <strong title={stage.name}>{shortName(stage.name)}</strong>
            {target ? <span>{target.name} · <code>{target.environment}</code>
              {target.successBranch ? <> → <code>{target.successBranch}</code></> : null}</span> : null}
            {upstream ? <span className="muted">繼承 {upstream.name}</span> : null}
          </li>
        })}
      </ol>
    </div>)}
    {unusedTargets.length ? <details><summary>未綁定階段的目標</summary><ul>{unusedTargets.map((target) => <li key={target.id}>
        {target.name} · <code>{target.environment}</code>{target.successBranch ? <> → <code>{target.successBranch}</code></> : null}
      </li>)}</ul></details> : null}
  </>
}

function TemplateEditor({ workspaceId, version, cancel, refresh, saved }: {
  workspaceId: string
  version?: DeploymentTemplateVersion
  cancel: () => void
  refresh: () => Promise<void>
  saved: (version: DeploymentTemplateVersion) => Promise<void>
}) {
  const base = version ?? initialDraft
  const [topology, setTopology] = useState(() => editTopology(base))
  const save = useMutation({
    mutationFn: (draft: DeploymentTemplateDraft) => version
      ? api.updateDeploymentTemplate(workspaceId, version.templateId, version.version, draft)
      : api.createDeploymentTemplate(workspaceId, draft),
    onSuccess: saved,
    onError: async (error) => {
      if (error instanceof ApiError && error.code === 'version_conflict') await refresh()
    },
  })
  const conflict = save.error instanceof ApiError && save.error.code === 'version_conflict'
  const branchOverlap = describeSuccessBranchOverlap(save.error, topology.targets)

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (save.isPending || conflict) return
    const form = new FormData(event.currentTarget)
    const patterns = readBranchPatterns(form)
    save.mutate({
      name: String(form.get('name')).trim(),
      baseBranch: String(form.get('baseBranch')).trim(),
      ticketBranchPattern: patterns[0],
      ticketBranchPatterns: patterns,
      ...readTopology(topology),
    })
  }

  return <form aria-labelledby="template-editor-title" className="surface form line-settings template-editor" onSubmit={submit}>
    <div className="section-heading template-heading">
      <h2 id="template-editor-title">{version ? `編輯 ${version.name} v${version.version}` : '新增部署樣板'}</h2>
      <button className="button" type="button" disabled={save.isPending} onClick={cancel}>取消編輯</button>
    </div>
    <fieldset disabled={save.isPending}>
      <legend>樣板與分支</legend>
      <div className="field-grid">
        <label className="full-field">樣板名稱<input name="name" required maxLength={200} defaultValue={base.name} /></label>
        <label>基底分支<input name="baseBranch" required defaultValue={base.baseBranch} spellCheck={false} /></label>
        <BranchPatternFields patterns={base.ticketBranchPatterns ?? [base.ticketBranchPattern]} />
      </div>
    </fieldset>
    <TemplateTopologyFields value={topology} disabled={save.isPending} branchOverlap={branchOverlap}
      change={(draft) => {
        setTopology(draft)
        if (branchOverlap) save.reset()
      }} />
    {save.error && !branchOverlap ? <Notice tone="danger">{conflict
      ? '另一位管理者已儲存新版本。請保留需要的草稿內容，再取消編輯並開啟最新版。'
      : save.error.message}</Notice> : null}
    <div className="form-actions">
      <button className="button primary" type="submit" disabled={save.isPending || conflict}>
        {save.isPending ? '儲存中…' : version ? '儲存新版本' : '建立樣板'}
      </button>
    </div>
  </form>
}

function ApplyTemplate({ version }: { version: DeploymentTemplateVersion }) {
  const { workspace, boards } = useWorkspace()
  const client = useQueryClient()
  const [boardId, setBoardId] = useState('')
  const board = boards.find(({ id }) => id === boardId)
  const boardName = board?.name || board?.repository.path || board?.repository.projectId
  const [confirmation, setConfirmation] = useState<ApplyDeploymentTemplate>()
  const [status, setStatus] = useState('')
  const query = queries.boardTemplate(workspace.id, board?.id ?? '')
  const state = useQuery(query)
  const apply = useMutation({
    mutationFn: (input: ApplyDeploymentTemplate) => api.applyDeploymentTemplate(boardId, input),
    onSuccess: (updated) => {
      client.setQueryData(query.queryKey, updated)
      void client.invalidateQueries({ queryKey: queries.board(workspace.id, boardId).queryKey })
      setStatus(`已將 ${version.name} v${version.version} 套用至 ${boardName}。`)
      setConfirmation(undefined)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) void state.refetch()
    },
  })
  const stale = apply.error instanceof ApiError && apply.error.code === 'revision_conflict'
  const activeAssignments = apply.error instanceof ApiError && apply.error.code === 'stage_in_use'
  const branchOverlap = describeSuccessBranchOverlap(apply.error, version.targets)

  return <section className="surface form template-details">
    <h2>套用到既有看板</h2>
    {boards.length === 0 ? <p className="muted">此工作區尚無可套用的服務看板。</p> : <>
      <div className="template-version-row">
        <label>服務看板<select name="board" value={board?.id ?? ''} onChange={(event) => {
          setBoardId(event.target.value)
          setStatus('')
        }}>
          <option value="">選擇服務</option>
          {boards.map(({ id, name, repository }) => <option value={id} key={id} title={name || repository.path || repository.projectId}>{compactId(name || repository.path || repository.projectId)}</option>)}
        </select></label>
        <button className="button primary" type="button" disabled={!board || !state.isSuccess || state.isFetching}
          onClick={() => {
            if (!state.data) return
            apply.reset()
            setStatus('')
            setConfirmation({ templateId: version.templateId, version: version.version, expectedRevision: state.data.revision })
          }}>檢視並套用 v{version.version}</button>
      </div>
      {board && state.isPending ? <Loading label="讀取看板修訂…" /> : null}
      {board && state.isError ? <LoadError error={state.error} retry={() => void state.refetch()} /> : null}
      {board && state.isSuccess ? <p className="muted">最近套用
        {state.data.source ? ` ${state.data.source.name} v${state.data.source.version}` : ' 無樣板紀錄'}
        {' · '}<Link to={`${boardUrl(workspace.id, board.id)}/lines/settings`}>查看目前部署線</Link>
      </p> : null}
    </>}
    <div role="status" className="template-feedback">{status ? <Notice tone="success">{status}</Notice> : null}</div>
    {confirmation ? <Dialog title="確認套用部署樣板" busy={apply.isPending} onClose={() => setConfirmation(undefined)}>
      <div className="form">
        <p>將 <strong>{version.name} v{confirmation.version}</strong> 套用到 <strong>{boardName}</strong>。</p>
        <p>這會取代該看板的部署線、實體部署目標、成功部署分支、基底分支與工單分支比對規則。</p>
        <p className="muted">看板修訂 {confirmation.expectedRevision}</p>
        {apply.error ? <Notice tone="danger">{stale ? '看板設定或指派已更新。請返回檢視最新設定後再套用。'
          : activeAssignments ? '仍有活動指派或發版批次使用將變更的階段。請先處理該階段再套用。'
          : branchOverlap?.message ?? apply.error.message}</Notice> : null}
        <div className="form-actions">
          <button className="button" type="button" disabled={apply.isPending} onClick={() => setConfirmation(undefined)}>
            {stale ? '返回檢視' : '取消'}
          </button>
          <button className="button primary" type="button" disabled={apply.isPending || stale || activeAssignments}
            onClick={() => apply.mutate(confirmation)}>{apply.isPending ? '套用中…' : '確認套用'}</button>
        </div>
      </div>
    </Dialog> : null}
  </section>
}
