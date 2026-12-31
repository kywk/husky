import { compactId, shortName } from './displayText'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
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
import { live, t } from './i18n'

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
  const [saved, setSaved] = useState<ReactNode>()
  const selected = catalog.data?.templates.find(({ templateId }) => templateId === selectedId) ?? catalog.data?.templates[0]

  async function refresh() {
    await client.invalidateQueries({ queryKey: options.queryKey })
  }

  return <section className="page-stack templates-page">
    <header className="ds-head">
      <h1 className="ds-title">{t('lines.deploymentTemplates')}</h1>
      {catalog.isSuccess && !editor ? <button className="button primary" type="button" onClick={() => {
        setSaved(undefined)
        setEditor({})
      }}><Plus size={17} aria-hidden="true" />{t('lines.addTemplate')}</button> : null}
      <p className="ds-lead">{t('lines.manageConnectionDefaultsAndDeployment', { name: workspace.name })}</p>
    </header>
    <div role="status" className="template-feedback">{saved ? <Notice tone="success">{saved}</Notice> : null}</div>
    {catalog.isPending ? <Loading label={t('lines.loadingDeploymentTemplates')} /> : null}
    {catalog.isError ? <LoadError error={catalog.error} retry={() => void catalog.refetch()} /> : null}
    {editor && !isUnavailable(catalog.error) ? <TemplateEditor workspaceId={workspace.id} version={editor.version}
      cancel={() => setEditor(undefined)} refresh={refresh} saved={async (version) => {
        await refresh()
        setSelectedId(version.templateId)
        setEditor(undefined)
        setSaved(live(() => t('lines.savedV', { name: version.name, version: version.version })))
      }} /> : null}
    {catalog.isSuccess && !editor ? (selected ? <>
      <div className="form template-selector">
        <label htmlFor="deployment-template">{t('lines.workspaceTemplate')}</label>
        <select name="template" id="deployment-template" value={selected.templateId} onChange={(event) => {
          setSelectedId(event.target.value)
          setSaved(undefined)
        }}>
          {catalog.data.templates.map(({ templateId, name }) => <option key={templateId} value={templateId} title={name}>
            {compactId(name)}{catalog.data.defaultTemplateId === templateId ? t('lines.connectionDefault') : ''}
          </option>)}
        </select>
      </div>
      <TemplateDetails key={selected.templateId} latest={selected}
        isDefault={catalog.data.defaultTemplateId === selected.templateId} refresh={refresh} edit={() => {
          setSaved(undefined)
          setEditor({ version: selected })
        }} />
    </> : <Empty title={t('lines.noDeploymentTemplates')}>{t('lines.createFirstTemplateToSet')}</Empty>) : null}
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
        <div className="button-row"><h2 title={latest.name}>{shortName(latest.name)}</h2>{isDefault ? <Badge tone="info">{t('lines.connectionDefault2')}</Badge> : null}</div>
        <div className="button-row">
          <button className="button" type="button" disabled={makeDefault.isPending}
            onClick={() => makeDefault.mutate(isDefault ? null : latest.templateId)}>
            {isDefault ? t('lines.clearConnectionDefault') : t('lines.setAsConnectionDefault')}
          </button>
          <button className="button" type="button" onClick={edit}><Pencil size={15} aria-hidden="true" />{t('lines.editLatestVersion')}</button>
        </div>
      </div>
      <div role="status" className="template-feedback">{makeDefault.isSuccess ? <Notice tone="success">
        {isDefault ? t('lines.setAsConnectionDefaultFor') : t('lines.connectionDefaultCleared')}
      </Notice> : null}</div>
      {makeDefault.isError ? <Notice tone="danger">{makeDefault.error.message}</Notice> : null}
      <div className="template-version-row">
        <label>{t('lines.versionHistory')}<select name="version" value={versionNumber ?? ''} onChange={(event) => {
          setVersionNumber(event.target.value === '' ? undefined : Number(event.target.value))
        }}>
          <option value="">{t('lines.vLatest', { version: latest.version })}</option>
          {history.map(({ version, name }) => <option key={version} value={version}>v{version} · {name}</option>)}
          {versionNumber !== undefined && !selected ? <option value={versionNumber}>{t('lines.vTemporarilyUnavailable', { versionNumber })}</option> : null}
        </select></label>
        {selected ? <p className="muted"><Time value={selected.createdAt} /> · {shortName(selected.createdBy)}</p> : null}
      </div>
      {result.isPending ? <Loading label={t('lines.loadingPreviousVersion')} /> : null}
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
      <div><dt>{t('common.baseBranch')}</dt><dd><code>{version.baseBranch}</code></dd></div>
      <div><dt>{t('lines.ticketBranchPatterns')}</dt><dd className="template-branch-patterns">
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
            {upstream ? <span className="muted">{t('lines.inherits', { name: upstream.name })}</span> : null}
          </li>
        })}
      </ol>
    </div>)}
    {unusedTargets.length ? <details><summary>{t('lines.targetsWithNoStages')}</summary><ul>{unusedTargets.map((target) => <li key={target.id}>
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
      <h2 id="template-editor-title">{version ? t('lines.editV', { name: version.name, version: version.version }) : t('lines.addDeploymentTemplate')}</h2>
      <button className="button" type="button" disabled={save.isPending} onClick={cancel}>{t('lines.cancelEditing')}</button>
    </div>
    <fieldset disabled={save.isPending}>
      <legend>{t('lines.templateAndBranches')}</legend>
      <div className="field-grid">
        <label className="full-field">{t('lines.templateName')}<input name="name" required maxLength={200} defaultValue={base.name} /></label>
        <label>{t('common.baseBranch')}<input name="baseBranch" required defaultValue={base.baseBranch} spellCheck={false} /></label>
        <BranchPatternFields patterns={base.ticketBranchPatterns ?? [base.ticketBranchPattern]} />
      </div>
    </fieldset>
    <TemplateTopologyFields value={topology} disabled={save.isPending} branchOverlap={branchOverlap}
      change={(draft) => {
        setTopology(draft)
        if (branchOverlap) save.reset()
      }} />
    {save.error && !branchOverlap ? <Notice tone="danger">{conflict
      ? t('lines.anotherAdminSavedNewVersion')
      : save.error.message}</Notice> : null}
    <div className="form-actions">
      <button className="button primary" type="submit" disabled={save.isPending || conflict}>
        {save.isPending ? t('common.saving') : version ? t('lines.saveNewVersion') : t('lines.createTemplate')}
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
  const [status, setStatus] = useState<ReactNode>()
  const query = queries.boardTemplate(workspace.id, board?.id ?? '')
  const state = useQuery(query)
  const apply = useMutation({
    mutationFn: (input: ApplyDeploymentTemplate) => api.applyDeploymentTemplate(boardId, input),
    onSuccess: (updated) => {
      client.setQueryData(query.queryKey, updated)
      void client.invalidateQueries({ queryKey: queries.board(workspace.id, boardId).queryKey })
      setStatus(live(() => t('lines.appliedVTo', { name: version.name, version: version.version, boardName: boardName ?? '' })))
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
    <h2>{t('lines.applyToExistingBoard')}</h2>
    {boards.length === 0 ? <p className="muted">{t('lines.thisWorkspaceHasNoService')}</p> : <>
      <div className="template-version-row">
        <label>{t('common.serviceBoard')}<select name="board" value={board?.id ?? ''} onChange={(event) => {
          setBoardId(event.target.value)
          setStatus(undefined)
        }}>
          <option value="">{t('lines.selectService')}</option>
          {boards.map(({ id, name, repository }) => <option value={id} key={id} title={name || repository.path || repository.projectId}>{compactId(name || repository.path || repository.projectId)}</option>)}
        </select></label>
        <button className="button primary" type="button" disabled={!board || !state.isSuccess || state.isFetching}
          onClick={() => {
            if (!state.data) return
            apply.reset()
            setStatus(undefined)
            setConfirmation({ templateId: version.templateId, version: version.version, expectedRevision: state.data.revision })
          }}>{t('lines.reviewAndApplyV', { version: version.version })}</button>
      </div>
      {board && state.isPending ? <Loading label={t('lines.loadingBoardRevision')} /> : null}
      {board && state.isError ? <LoadError error={state.error} retry={() => void state.refetch()} /> : null}
      {board && state.isSuccess ? <p className="muted">{t('lines.lastApplied', { detail: state.data.source ? ` ${state.data.source.name} v${state.data.source.version}` : t('lines.noTemplateRecord') })}<Link to={`${boardUrl(workspace.id, board.id)}/lines/settings`}>{t('lines.viewCurrentReleaseLines')}</Link>
      </p> : null}
    </>}
    <div role="status" className="template-feedback">{status ? <Notice tone="success">{status}</Notice> : null}</div>
    {confirmation ? <Dialog title={t('lines.confirmTemplate')} busy={apply.isPending} onClose={() => setConfirmation(undefined)}>
      <div className="form">
        <p>{t('lines.apply')}<strong>{version.name} v{confirmation.version}</strong>{t('lines.to')}<strong>{boardName}</strong>{t('lines.period')}</p>
        <p>{t('lines.thisReplacesBoardsReleaseLines')}</p>
        <p className="muted">{t('lines.boardRevision', { expectedRevision: confirmation.expectedRevision })}</p>
        {apply.error ? <Notice tone="danger">{stale ? t('lines.boardSettingsOrAssignmentsHave')
          : activeAssignments ? t('lines.activeAssignmentsOrReleaseBatchesStill')
          : branchOverlap?.message ?? apply.error.message}</Notice> : null}
        <div className="form-actions">
          <button className="button" type="button" disabled={apply.isPending} onClick={() => setConfirmation(undefined)}>
            {stale ? t('lines.backToReview') : t('common.cancel')}
          </button>
          <button className="button primary" type="button" disabled={apply.isPending || stale || activeAssignments}
            onClick={() => apply.mutate(confirmation)}>{apply.isPending ? t('lines.applying') : t('lines.applyTemplate')}</button>
        </div>
      </div>
    </Dialog> : null}
  </section>
}
