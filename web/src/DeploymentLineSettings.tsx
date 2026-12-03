import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Box, Flag, GitBranch, Layers, ListChecks, PanelsTopLeft, Plus, Trash2, Webhook } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, api, isUnavailable } from './api'
import type {
  DeploymentLineSettings, DeploymentLines, DeploymentStage, DeploymentTarget, ReleaseBatch, StageKind,
} from './deploymentLineContracts'
import { batchScope } from './lineBoard'
import { cacheDeploymentLines, queries } from './queries'
import { boardEnvironmentsUrl, useBoardRoute, workspaceUrl } from './routes'
import { describeSuccessBranchOverlap } from './successBranchOverlap'
import { TargetWebhooks } from './TargetWebhooks'
import { Dialog, LoadError, Loading, Notice } from './ui'

import './deployment-flow.css'

interface DraftRow { key: string; isNew?: true }
type StageDraft = Omit<DeploymentStage, 'targetId' | 'upstreamTargetId'> & DraftRow & {
  targetKey?: string
  upstreamKey?: string
}
type TargetDraft = DeploymentTarget & DraftRow
type LineDraft = { id: string; name: string; stages: StageDraft[] } & DraftRow
interface Draft { expectedRevision: number; lines: LineDraft[]; targets: TargetDraft[] }

const stageKinds: Record<StageKind, string> = { tracking: '追蹤', deploy: '部署', release: '正式發版' }
const defaultKinds = new Map<string, StageKind>([['dev', 'deploy'], ['sit', 'deploy'], ['uat', 'deploy'], ['release', 'release']])
const idPattern = '[a-z0-9][a-z0-9_\\-]{0,63}'
const savedTargetPrefix = 'target-'

function savedTargetKey(id: string) {
  return `${savedTargetPrefix}${id}`
}

function savedTargetId(key: string) {
  return key.startsWith(savedTargetPrefix) ? key.slice(savedTargetPrefix.length) : undefined
}

function snapshot(data: DeploymentLines): Draft {
  return {
    expectedRevision: data.revision,
    lines: data.lines.map((line) => ({
      ...line, key: `line-${line.id}`, stages: line.stages.map(({ targetId, upstreamTargetId, ...stage }) => ({
        ...stage, key: `stage-${stage.id}`,
        targetKey: targetId ? savedTargetKey(targetId) : undefined,
        upstreamKey: upstreamTargetId ? savedTargetKey(upstreamTargetId) : undefined,
      })),
    })),
    targets: data.targets.map((target) => ({ ...target, key: savedTargetKey(target.id) })),
  }
}

function requestFrom(draft: Draft): DeploymentLineSettings {
  const ids = new Map(draft.targets.map(({ key, id }) => [key, id]))
  // Keep unresolved references from saved settings visible to validation.
  function targetId(key?: string) {
    if (!key) return undefined
    return ids.get(key) ?? savedTargetId(key)
  }
  return {
    expectedRevision: draft.expectedRevision,
    lines: draft.lines.map((line) => ({
      id: line.id, name: line.name.trim(), stages: line.stages.map(({ id, name, kind, targetKey, upstreamKey }) => ({
        id, name: name.trim(), kind,
        targetId: kind === 'tracking' ? undefined : targetId(targetKey),
        upstreamTargetId: kind === 'deploy' ? targetId(upstreamKey) : undefined,
      })),
    })),
    targets: draft.targets.map(({ key: _key, isNew: _isNew, name, environment, successBranch, ...target }) => ({
      ...target, name: name.trim(), environment: environment.trim(), successBranch: successBranch || undefined,
    })),
  }
}

function duplicate(values: string[]) {
  return values.find((value, index) => values.indexOf(value) !== index)
}

function validate({ lines, targets }: DeploymentLineSettings, batches: ReleaseBatch[]) {
  const validId = /^[a-z0-9][a-z0-9_-]{0,63}$/
  for (const item of [...targets, ...lines, ...lines.flatMap(line => line.stages)]) {
    if (!validId.test(item.id)) return `請為「${item.name || '新增項目'}」填寫有效識別碼（小寫英數、底線或連字號）。`
  }
  const lineId = duplicate(lines.map(({ id }) => id))
  if (lineId) return `部署線識別碼重複：${lineId}。`
  const targetId = duplicate(targets.map(({ id }) => id))
  if (targetId) return `目標識別碼重複：${targetId}。`
  const environment = duplicate(targets.map((target) => target.environment))
  if (environment) return `GitLab 環境名稱重複：${environment}。請讓共用環境的階段綁定同一個目標。`
  if (targets.some((target) => !target.name || !target.environment)) return '請填寫每個部署目標的名稱與 GitLab 環境。'

  const edges = new Map(targets.map(({ id }) => [id, new Set<string>()]))
  for (const line of lines) {
    if (!line.name) return '請填寫每條部署線的名稱。'
    const stageId = duplicate(line.stages.map(({ id }) => id))
    if (stageId) return `${line.name} 的階段識別碼重複：${stageId}。`
    for (const stage of line.stages) {
      if (!stage.name) return `請填寫 ${line.name} 的各階段名稱。`
      const fixedKind = line.id === 'default' ? defaultKinds.get(stage.id) : undefined
      if (fixedKind && stage.kind !== fixedKind) return `${stage.id} 在預設線的用途須為「${stageKinds[fixedKind]}」。`
      if ((stage.kind === 'deploy' && !stage.targetId) || (stage.targetId && !edges.has(stage.targetId))) {
        return `請為 ${line.name} / ${stage.name} 選擇有效的部署目標。`
      }
      if (stage.targetId && stage.upstreamTargetId) {
        if (!edges.has(stage.upstreamTargetId)) return `請為 ${line.name} / ${stage.name} 選擇有效的組版來源。`
        edges.get(stage.targetId)?.add(stage.upstreamTargetId)
      }
    }
  }
  for (const batch of batches) {
    const scope = batchScope(batch)
    if (scope.lineId === 'default') continue
    const stages = lines.find(({ id }) => id === scope.lineId)?.stages ?? []
    const source = stages.findIndex(({ id, kind }) => id === scope.stageId && kind === 'deploy')
    const release = stages.findIndex(({ id, kind }) => id === scope.releaseStageId && kind === 'release')
    if (source < 0 || release <= source) return `release/${batch.releaseKey} 的驗收階段須排在正式發版階段之前。`
  }
  const visiting = new Set<string>()
  const visited = new Set<string>()
  function hasCycle(id: string): boolean {
    if (visiting.has(id)) return true
    if (visited.has(id)) return false
    visiting.add(id)
    if ([...(edges.get(id) ?? [])].some(hasCycle)) return true
    visiting.delete(id)
    visited.add(id)
    return false
  }
  if (targets.some(({ id }) => hasCycle(id))) return '組版來源形成循環。請調整目標之間的組版來源。'
}

function reorder<T>(items: T[], index: number, offset: number) {
  const next = index + offset
  if (next < 0 || next >= items.length) return items
  const ordered = [...items]
  ordered[index] = items[next]
  ordered[next] = items[index]
  return ordered
}

export function DeploymentLineSettingsPage() {
  const [params] = useSearchParams()
  return <DeploymentLineSettingsForm key={params.toString()} params={params} />
}

function DeploymentLineSettingsForm({ params }: { params: URLSearchParams }) {
  const { board, workspace } = useBoardRoute()
  const client = useQueryClient()
  const config = useQuery(queries.lines(board.workspaceId, board.id))
  const [draft, setDraft] = useState<Draft>()
  const [section, setSection] = useState<'flow' | 'targets'>(params.get('section') === 'targets' ? 'targets' : 'flow')
  const settings = useQuery({ ...queries.settings(board.workspaceId, board.id), enabled: section === 'targets' })
  const [lineKey, setLineKey] = useState(() => `line-${params.get('line') ?? ''}`)
  const [stageKey, setStageKey] = useState(() => `stage-${params.get('stage') ?? ''}`)
  const [targetKey, setTargetKey] = useState(() => savedTargetKey(params.get('target') ?? ''))
  const [webhookTargetId, setWebhookTargetId] = useState('')
  const sequence = useRef(0)
  const pipeline = useRef<HTMLOListElement>(null)
  const errorSummary = useRef<HTMLDivElement>(null)
  const errorId = useId()
  const [validationError, setValidationError] = useState('')
  const [revisionConflict, setRevisionConflict] = useState(false)
  const [reloading, setReloading] = useState(false)
  const save = useMutation({
    mutationFn: async (input: DeploymentLineSettings) => {
      const updated = await api.updateDeploymentLines(board.id, input)
      await cacheDeploymentLines(client, board.workspaceId, board.id, updated)
      void client.invalidateQueries({ queryKey: queries.board(board.workspaceId, board.id).queryKey, exact: true })
      void client.invalidateQueries({ queryKey: [...queries.lines(board.workspaceId, board.id).queryKey, 'targets'] })
    },
    onSuccess: () => {
      setDraft(undefined)
      setRevisionConflict(false)
    },
    onError: async (error) => {
      if (error instanceof ApiError && error.code === 'revision_conflict') {
        setRevisionConflict(true)
        await config.refetch()
      }
    },
  })
  const data = config.data
  if (config.isPending) return <Loading label="讀取部署線設定…" />
  if (!data || (config.isError && isUnavailable(config.error))) {
    if (!config.error) return <Loading label="讀取部署線設定…" />
    return <LoadError error={config.error} retry={() => void config.refetch()} />
  }
  const current = draft ?? snapshot(data)
  const activeLine = current.lines.find(line => line.key === lineKey) ?? current.lines[0]
  const activeStage = activeLine?.stages.find(stage => stage.key === stageKey) ?? activeLine?.stages[0]
  const missingTarget = params.has('target') && targetKey === savedTargetKey(params.get('target') ?? '') &&
    !current.targets.some(({ key }) => key === targetKey)
  const activeTarget = current.targets.find(target => target.key === targetKey) ?? (missingTarget ? undefined : current.targets[0])
  const production = settings.data?.productionEnvironment
  const legacyProduction = production && !data.targets.some(target => target.environment === production)
    ? { id: '@legacy-prod', name: production } : undefined
  const webhookTarget = webhookTargetId === legacyProduction?.id ? legacyProduction
    : data.targets.find(target => target.id === webhookTargetId)
  const batches = data.releaseBatches
  const outdated = revisionConflict || current.expectedRevision !== data.revision
  const branchOverlap = outdated ? undefined : describeSuccessBranchOverlap(save.error, current.targets)
  const busy = save.isPending || reloading
  const locked = busy || config.isError
  const usage = new Map<string, number>()
  for (const { lineId, stageId } of data.assignments) {
    const key = `${lineId}/${stageId}`
    usage.set(key, (usage.get(key) ?? 0) + 1)
  }
  const batchStages = new Set(batches.flatMap((batch) => {
    const { lineId, stageId, releaseStageId } = batchScope(batch)
    return [`${lineId}/${stageId}`, `${lineId}/${releaseStageId}`]
  }))
  function newRow(): DraftRow { return { key: `new-${++sequence.current}`, isNew: true } }

  function newStage(): StageDraft { return { ...newRow(), id: '', name: '', kind: 'tracking' } }

  function edit(change: (value: Draft) => Draft) {
    if (locked) return
    setDraft((previous) => change(previous ?? current))
    setValidationError('')
    if (!revisionConflict) save.reset()
  }

  function updateLine(key: string, change: (line: LineDraft) => LineDraft) {
    edit((value) => ({ ...value, lines: value.lines.map((line) => line.key === key ? change(line) : line) }))
  }

  function updateTarget(key: string, change: Partial<DeploymentTarget>) {
    edit((value) => ({
      ...value,
      targets: value.targets.map((item) => item.key === key ? { ...item, ...change } : item),
    }))
  }

  function clearDraft() {
    setDraft(undefined)
    setValidationError('')
    setRevisionConflict(false)
    save.reset()
  }

  async function reload() {
    setReloading(true)
    try {
      const result = await config.refetch()
      if (result.isSuccess) clearDraft()
    } finally {
      setReloading(false)
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!draft || locked || outdated) return
    const input = requestFrom(draft)
    const error = validate(input, batches)
    if (error) {
      setValidationError(error)
      requestAnimationFrame(() => errorSummary.current?.focus())
      return
    }
    save.mutate(input, {
      onSuccess: () => {
        setLineKey(`line-${activeLine?.id}`)
        setStageKey(`stage-${activeStage?.id}`)
        setTargetKey(activeTarget ? savedTargetKey(activeTarget.id) : '')
      },
      onError: (error) => {
        const overlap = describeSuccessBranchOverlap(error, current.targets)
        if (!overlap) return
        const target = activeTarget && overlap.targetIds.includes(activeTarget.id)
          ? activeTarget : current.targets.find(({ id }) => overlap.targetIds.includes(id))
        if (target) {
          setSection('targets')
          setTargetKey(target.key)
        }
        requestAnimationFrame(() => errorSummary.current?.focus())
      },
    })
  }

  return <section className="page-stack" aria-labelledby="line-settings-title">
    <div className="section-heading">
      <div><h2 id="line-settings-title">發佈線設定</h2><p>設定版本 {data.configRevision}</p></div>
    </div>
    {config.isError ? <LoadError error={config.error} retry={() => void config.refetch()} /> : null}
    <form className="surface form line-settings" aria-labelledby="line-settings-title" onSubmit={submit}>
      <div id={errorId} ref={errorSummary} tabIndex={-1} className="line-settings-feedback">
        {outdated ? <Notice tone="warning">
          看板上的部署線或指派已有更新。草稿仍在，請載入最新設定後重新編輯。
        </Notice> : null}
        {validationError ? <Notice tone="danger">{validationError}</Notice> : null}
        {save.error && !outdated ? <Notice tone="danger">{save.error instanceof ApiError && save.error.code === 'stage_in_use'
          ? '仍有活動指派或發版批次使用這個階段。請先處理後再調整設定。' : branchOverlap?.message ?? save.error.message}</Notice> : null}
        {save.isSuccess ? <div role="status"><Notice tone="success">已儲存部署線設定。</Notice></div> : null}
      </div>
      <div className="flow-switch" role="group" aria-label="設定項目">
        <button type="button" aria-pressed={section === 'flow'} onClick={() => setSection('flow')}><GitBranch size={16} aria-hidden="true" />部署流程</button>
        <button type="button" aria-pressed={section === 'targets'} onClick={() => setSection('targets')}><Layers size={16} aria-hidden="true" />實體目標</button>
        {workspace.canManageDeploymentTemplates ? <Link to={`${workspaceUrl(workspace.id)}/deployment-templates`}>
          <PanelsTopLeft size={16} aria-hidden="true" />工作區樣板
        </Link> : null}
      </div>
      {section === 'flow' ? (
      <section className="form flow-pane" aria-labelledby="lines-heading">
        <div className="settings-group-heading">
          <label><span id="lines-heading">部署線</span><select aria-labelledby="lines-heading" value={activeLine?.key ?? ''} onChange={e => { setLineKey(e.target.value); setStageKey('') }}>
            {current.lines.map(l => <option key={l.key} value={l.key}>{l.name || '新部署線'}</option>)}
          </select></label>
          <button className="button" type="button" disabled={locked} onClick={() => {
            const next = { ...newRow(), id: '', name: '', stages: [newStage()] }
            setLineKey(next.key)
            setStageKey(next.stages[0].key)
            edit((value) => ({ ...value, lines: [...value.lines, next] }))
          }}><Plus size={16} aria-hidden="true" />新增部署線</button>
        </div>
        {current.lines.map((line, index) => {
          if (line.key !== activeLine?.key) return null
          const usesLine = line.stages.some((stage) => usage.has(`${line.id}/${stage.id}`))
          const hasBatch = line.stages.some((stage) => batchStages.has(`${line.id}/${stage.id}`))
          const changeLine = (patch: Partial<LineDraft>) => updateLine(line.key, (row) => ({ ...row, ...patch }))
          const name = line.name || line.id || '新部署線'
          return <fieldset disabled={locked} className="line-settings-group" key={line.key}>
            <legend className="flow-sr">{name}</legend>
            <div className="pipeline-canvas">
              <div className="pipeline-caption"><GitBranch size={16} aria-hidden="true" />晉級順序</div>
              <ol className="pipeline-track" ref={pipeline} aria-label="階段晉級順序">
                {line.stages.map((stage, i) => {
                  const target = current.targets.find(t => t.key === stage.targetKey)
                  const Icon = stage.kind === 'release' ? Flag : stage.kind === 'tracking' ? ListChecks : Box
                  const binding = stage.kind === 'tracking' ? '僅追蹤工單'
                    : target ? `目標 · ${target.name || target.id || '新部署目標'}` : '未綁定部署目標'
                  return <li key={stage.key}>
                    {i > 0 ? <ArrowRight className="flow-arrow" size={19} aria-hidden="true" /> : null}
                    <button type="button" className="pipeline-node" aria-pressed={stage.key === activeStage?.key}
                      aria-label={`編輯階段 ${stage.name || '新階段'}`} aria-describedby={`binding-${stage.key}`}
                      onClick={() => setStageKey(stage.key)}>
                      <span><Icon size={16} aria-hidden="true" />{stage.name || '新階段'}</span>
                      <small id={`binding-${stage.key}`}>{binding}</small>
                    </button>
                  </li>
                })}
                <li>
                  <button className="button flow-add-stage" type="button" onClick={() => {
                    const stage = newStage()
                    setStageKey(stage.key)
                    updateLine(line.key, row => ({ ...row, stages: [...row.stages, stage] }))
                    requestAnimationFrame(() => pipeline.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus())
                  }}><Plus size={16} aria-hidden="true" />新增階段</button>
                </li>
              </ol>

            </div>
            <details className="flow-line-options" key={line.key} open={line.isNew || undefined}>
              <summary>部署線名稱與排序</summary>
            <div className="field-grid">
              <Identifier label="部署線識別碼" row={line} onChange={(id) => changeLine({ id })} />
              <label>部署線名稱<input required name="line-name" value={line.name}
                onChange={(event) => changeLine({ name: event.target.value })} /></label>
            </div>
            <div className="settings-row-actions">
              {usesLine ? <span className="muted">有活動指派</span> : null}
              {hasBatch ? <span className="muted">有發版批次</span> : null}
              <OrderButtons name={name} index={index} length={current.lines.length} onMove={(offset) =>
                edit((value) => ({ ...value, lines: reorder(value.lines, index, offset) }))} />
              <RemoveButton label={`移除部署線 ${name}`} disabled={usesLine || hasBatch || current.lines.length === 1}
                onClick={() => edit((value) => ({ ...value, lines: value.lines.filter(({ key }) => key !== line.key) }))} />
            </div>
            </details>
            <div className="stage-settings-list">
              {line.stages.map((stage, stageIndex) => stage.key === activeStage?.key && <div key={stage.key}>
                <StageFields stage={stage} count={usage.get(`${line.id}/${stage.id}`) ?? 0}
                  hasBatch={batchStages.has(`${line.id}/${stage.id}`)}
                  fixedKind={!stage.isNew && line.id === 'default' ? defaultKinds.get(stage.id) : undefined}
                  targets={current.targets} index={stageIndex} length={line.stages.length}
                  onChange={(change) => updateLine(line.key, (row) => ({
                    ...row, stages: row.stages.map((item) => item.key === stage.key ? { ...item, ...change } : item),
                  }))}
                  onMove={(offset) => updateLine(line.key, (row) => ({ ...row, stages: reorder(row.stages, stageIndex, offset) }))}
                  onRemove={() => {
                    const nextStage = line.stages[stageIndex - 1] ?? line.stages[stageIndex + 1]
                    updateLine(line.key, (row) => ({ ...row, stages: row.stages.filter(({ key }) => key !== stage.key) }))
                    setStageKey(nextStage?.key ?? '')
                    requestAnimationFrame(() => pipeline.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus())
                  }} />
              </div>)}
            </div>
            {activeStage?.targetKey && <button type="button" className="button" onClick={() => {
              setTargetKey(activeStage.targetKey ?? '')
              setSection('targets')
            }}><Layers size={15} aria-hidden="true" />編輯此部署目標</button>}
          </fieldset>
        })}
      </section>
      ) : (
      <section className="form flow-pane" aria-labelledby="targets-heading">
        <div className="settings-group-heading">
          <div><h3 id="targets-heading">實體部署目標</h3>
            <p className="muted">部署到同一 GitLab 環境的階段可共用目標。</p>
          </div>
          <button className="button" type="button" disabled={locked} onClick={() => {
            const next = { ...newRow(), id: '', name: '', environment: '' }
            setTargetKey(next.key)
            edit((value) => ({ ...value, targets: [...value.targets, next] }))
          }}><Plus size={16} aria-hidden="true" />新增目標</button>
        </div>
        {legacyProduction ? <div className="settings-group-heading">
          <span>正式部署 <code>{legacyProduction.name}</code></span>
          <button className="button" type="button" aria-haspopup="dialog" onClick={() => setWebhookTargetId(legacyProduction.id)}>
            <Webhook size={16} aria-hidden="true" />正式部署的外部 Webhook
          </button>
        </div> : null}
        <div className="flow-choices" role="group" aria-label="選擇部署目標">
          {current.targets.map(t => <button type="button" key={t.key} aria-pressed={activeTarget?.key === t.key}
            onClick={() => setTargetKey(t.key)}>{t.name || t.id || '新部署目標'}</button>)}
        </div>
        {missingTarget ? <Notice tone="warning">找不到指定的部署目標。請從目前的目標清單選取。</Notice> : null}
        {current.targets.filter(t => t.key === activeTarget?.key).map((target) => {
          const boundStages = current.lines.flatMap((line) => line.stages.filter(({ targetKey }) => targetKey === target.key)
            .map((stage) => `${line.name} / ${stage.name}`))
          const inUse = boundStages.length > 0 || current.lines.some((line) => line.stages.some(({ upstreamKey }) => upstreamKey === target.key))
          const branchInvalid = branchOverlap?.targetIds.includes(target.id)
          const helpId = `success-branch-help-${target.key}`
          return <fieldset disabled={locked} key={target.key}>
            <legend>{target.name || '新部署目標'}</legend>
            <div className="field-grid">
              <Identifier label="目標識別碼" row={target} onChange={(id) => updateTarget(target.key, { id })} />
              <label>目標名稱<input required name="target-name" value={target.name}
                onChange={(event) => updateTarget(target.key, { name: event.target.value })} /></label>
              <label>GitLab 環境<input required name="target-environment" value={target.environment}
                autoCorrect="off" autoCapitalize="none" spellCheck={false}
                onChange={(event) => updateTarget(target.key, { environment: event.target.value })} /></label>
              <div className="full-field">
                <label>成功部署分支（選填）
                  <input name="target-success-branch" value={target.successBranch ?? ''} placeholder="deploy/staging"
                    autoCorrect="off" autoCapitalize="none" spellCheck={false}
                    aria-invalid={branchInvalid || undefined}
                    aria-describedby={branchInvalid ? `${helpId} ${errorId}` : helpId}
                    onChange={(event) => updateTarget(target.key, { successBranch: event.target.value })} />
                </label>
                <small className="muted" id={helpId}>填寫 Git 短分支名。留空會沿用預設分支。</small>
              </div>
            </div>
            <div className="settings-row-actions">
              <span className="muted">{boundStages.length ? boundStages.join('、') : '尚無階段綁定'}</span>
              {!target.isNew ? <Link className="button" to={boardEnvironmentsUrl(board.workspaceId, board.id, target.id)}>
                查看環境部署
              </Link> : null}
              {!target.isNew ? <button className="button" type="button" aria-haspopup="dialog"
                onClick={() => setWebhookTargetId(target.id)}><Webhook size={16} aria-hidden="true" />外部 Webhook</button> : null}
              {inUse ? <span className="muted">已有階段使用</span> : null}
              <RemoveButton label={`移除目標 ${target.name || target.id || '新部署目標'}`} disabled={inUse}
                onClick={() => edit((value) => ({ ...value, targets: value.targets.filter(({ key }) => key !== target.key) }))} />
            </div>
          </fieldset>
        })}
      </section>
      )}
      <div className="form-actions">
        {outdated ? <button className="button" type="button" disabled={busy}
          onClick={() => void reload()}>{reloading ? '載入中…' : '載入最新設定並捨棄草稿'}</button>
          : draft ? <button className="button" type="button" disabled={busy} onClick={clearDraft}>捨棄草稿</button> : null}
        <button className="button primary" type="submit" disabled={locked || !draft || outdated}>
          {save.isPending ? '儲存中…' : '儲存部署線設定'}
        </button>
      </div>
    </form>
    {webhookTarget ? <Dialog title={`${webhookTarget.name} 外部 Webhook`} onClose={() => setWebhookTargetId('')}>
      <TargetWebhooks key={webhookTarget.id} workspaceId={board.workspaceId} boardId={board.id} targetId={webhookTarget.id} />
    </Dialog> : null}
  </section>
}

function Identifier({ label, row, onChange }: {
  label: string
  row: DraftRow & { id: string }
  onChange: (id: string) => void
}) {
  return <label>{label}<input required readOnly={!row.isNew} name="identifier" value={row.id}
    pattern={idPattern} maxLength={64} autoCorrect="off" autoCapitalize="none" spellCheck={false}
    onChange={(event) => onChange(event.target.value)} /></label>
}

function StageFields({ stage, fixedKind, count, hasBatch, targets, index, length, onChange, onMove, onRemove }: {
  stage: StageDraft
  fixedKind?: StageKind
  count: number
  hasBatch: boolean
  targets: TargetDraft[]
  index: number
  length: number
  onChange: (change: Partial<StageDraft>) => void
  onMove: (offset: number) => void
  onRemove: () => void
}) {
  const name = stage.name || stage.id || '新階段'
  const reasonId = useId()
  const deleteReasons = [
    count ? `有 ${count} 筆活動指派` : '',
    hasBatch ? '有發版批次使用此階段' : '',
    length === 1 ? '每條部署線須至少保留一個階段' : '',
  ].filter(Boolean)
  const choices = (selected?: string) => <>
    {selected && !targets.some(({ key }) => key === selected)
      ? <option value={selected}>{savedTargetId(selected) ?? selected}（未設定）</option> : null}
    {targets.filter(({ id, key }) => id || key === selected).map((target) =>
      <option key={target.key} value={target.key}>{target.name || target.id || '新部署目標'}</option>)}
  </>
  return <fieldset className="stage-settings">
    <legend className="flow-sr">{name} 階段設定</legend>
    <div className="stage-settings-heading">
      <h3>{name} 階段設定</h3>
      <button className="button" type="button" disabled={deleteReasons.length > 0}
        aria-describedby={deleteReasons.length ? reasonId : undefined} onClick={onRemove}>
        <Trash2 size={16} aria-hidden="true" />刪除階段
      </button>
    </div>
    {deleteReasons.length ? <p className="muted stage-delete-reason" id={reasonId}>{deleteReasons.join('、')}。</p> : null}
    <div className="field-grid">
      <Identifier label="階段識別碼" row={stage} onChange={(id) => onChange({ id })} />
      <label>階段名稱<input required name="stage-name" value={stage.name} onChange={(event) => onChange({ name: event.target.value })} /></label>
      <label>階段用途<select name="stage-kind" value={stage.kind} disabled={Boolean(fixedKind) || count > 0 || hasBatch}
        onChange={(event) => onChange({ kind: event.target.value as StageKind, targetKey: undefined, upstreamKey: undefined })}>
        {Object.entries(stageKinds).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select></label>
      {stage.kind !== 'tracking' ? <label>部署目標<select name="stage-target" required={stage.kind === 'deploy'}
        value={stage.targetKey ?? ''} onChange={(event) => onChange({ targetKey: event.target.value })}>
        <option value="">{stage.kind === 'deploy' ? '請選擇目標' : '無部署目標'}</option>
        {choices(stage.targetKey)}
      </select></label> : null}
      {stage.kind === 'deploy' ? <label><span id="stage-upstream-label">組版來源</span><select aria-labelledby="stage-upstream-label" aria-describedby="stage-upstream-help" name="stage-upstream" value={stage.upstreamKey ?? ''}
        onChange={(event) => onChange({ upstreamKey: event.target.value })}>
        <option value="">基底分支</option>
        {choices(stage.upstreamKey)}
      </select><small id="stage-upstream-help" className="muted">組版時納入所選目標最近成功的版本。</small></label> : null}
    </div>
    <div className="settings-row-actions">
      <span className="muted">順序 {index + 1} / {length}</span>
      <button className="button flow-order" type="button" disabled={index === 0} onClick={() => onMove(-1)}>
        <ArrowLeft size={15} aria-hidden="true" />提前</button>
      <button className="button flow-order" type="button" disabled={index === length - 1} onClick={() => onMove(1)}>
        延後<ArrowRight size={15} aria-hidden="true" /></button>
    </div>
  </fieldset>
}

function OrderButtons({ name, index, length, onMove }: {
  name: string
  index: number
  length: number
  onMove: (offset: number) => void
}) {
  return <>
    <button className="icon-button" type="button" aria-label={`上移 ${name}`} title="上移" disabled={index === 0}
      onClick={() => onMove(-1)}><ArrowUp size={16} aria-hidden="true" /></button>
    <button className="icon-button" type="button" aria-label={`下移 ${name}`} title="下移" disabled={index === length - 1}
      onClick={() => onMove(1)}><ArrowDown size={16} aria-hidden="true" /></button>
  </>
}

function RemoveButton({ label, disabled, onClick }: { label: string; disabled: boolean; onClick: () => void }) {
  return <button className="icon-button" type="button" aria-label={label} title={label} disabled={disabled} onClick={onClick}>
    <Trash2 size={16} aria-hidden="true" />
  </button>
}
