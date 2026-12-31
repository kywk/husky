import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Box, Flag, GitBranch, Layers, ListChecks, PanelsTopLeft, Plus, Trash2, Settings2, Webhook } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, api, isUnavailable } from './api'
import type { DeploymentLineSettings, DeploymentTarget, StageKind } from './deploymentLineContracts'
import {
  defaultKinds, idPattern, requestFrom, savedTargetId, savedTargetKey, snapshot, stageKinds, validate,
  type Draft, type DraftRow, type LineDraft, type StageDraft, type TargetDraft,
} from './deploymentLineDraft'
import { batchScope } from './lineBoard'
import { cacheDeploymentLines, queries } from './queries'
import { boardEnvironmentsUrl, useBoardRoute, workspaceUrl } from './routes'
import { describeSuccessBranchOverlap } from './successBranchOverlap'
import { TargetDialog, TargetSettingsDialog } from './TargetSettingsDialog'
import { TargetWebhooks } from './TargetWebhooks'
import { LoadError, Loading, Notice } from './ui'

import './deployment-flow.css'
import { t } from './i18n'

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
  const settings = useQuery(queries.settings(board.workspaceId, board.id))
  const [lineKey, setLineKey] = useState(() => `line-${params.get('line') ?? ''}`)
  const [stageKey, setStageKey] = useState(() => `stage-${params.get('stage') ?? ''}`)
  const [targetKey, setTargetKey] = useState(() => savedTargetKey(params.get('target') ?? ''))
  const [editing, setEditing] = useState<TargetDraft>()
  const [legacyOpen, setLegacyOpen] = useState(false)
  const sequence = useRef(0)
  const pipeline = useRef<HTMLOListElement>(null)
  const errorSummary = useRef<HTMLDivElement>(null)
  const errorId = useId()
  const targetsHeading = useRef<HTMLHeadingElement>(null)
  const openTargets = params.get('section') === 'targets'
  const loaded = Boolean(config.data)
  useEffect(() => { if (openTargets && loaded) showTargets() }, [openTargets, loaded])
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
  if (config.isPending) return <Loading label={t('lines.loadingReleaseLineSettings')} />
  if (!data || (config.isError && isUnavailable(config.error))) {
    if (!config.error) return <Loading label={t('lines.loadingReleaseLineSettings')} />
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
  function showTargets() {
    targetsHeading.current?.scrollIntoView({ block: 'start' })
    targetsHeading.current?.focus({ preventScroll: true })
  }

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

  function applyTarget(target: TargetDraft, change: DeploymentTarget) {
    const updated = { ...target, ...change }
    edit((value) => ({
      ...value,
      targets: value.targets.some(({ key }) => key === target.key)
        ? value.targets.map((item) => item.key === target.key ? updated : item)
        : [...value.targets, updated],
    }))
    setTargetKey(target.key)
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
          setTargetKey(target.key)
        }
        requestAnimationFrame(() => errorSummary.current?.focus())
      },
    })
  }

  return <section className="page-stack" aria-labelledby="line-settings-title">
    {config.isError ? <LoadError error={config.error} retry={() => void config.refetch()} /> : null}
    <form className="surface form line-settings" aria-labelledby="line-settings-title" onSubmit={submit}>
      <div className="sheet-bar">
        <h2 id="line-settings-title"><GitBranch size={18} aria-hidden="true" />{t('lines.releaseLineSettings')}</h2>
        <small className="muted">{t('lines.settingsVersion', { configRevision: data.configRevision })}</small>
        {workspace.canManageDeploymentTemplates ? <Link className="button" to={`${workspaceUrl(workspace.id)}/deployment-templates`}>
          <PanelsTopLeft size={16} aria-hidden="true" />{t('lines.workspaceTemplate')}
        </Link> : null}
      </div>
      <div id={errorId} ref={errorSummary} tabIndex={-1} className="line-settings-feedback">
        {outdated ? <Notice tone="warning">
          {t('lines.releaseLinesOrAssignmentsOn')}
        </Notice> : null}
        {validationError ? <Notice tone="danger">{validationError}</Notice> : null}
        {save.error && !outdated ? <Notice tone="danger">{save.error instanceof ApiError && save.error.code === 'stage_in_use'
          ? t('lines.activeAssignmentsOrReleaseBatches') : branchOverlap?.message ?? save.error.message}</Notice> : null}
        {save.isSuccess ? <div role="status"><Notice tone="success">{t('lines.releaseLineSettingsSaved')}</Notice></div> : null}
      </div>
      <section className="form flow-pane" aria-labelledby="flow-heading">
        <h3 id="flow-heading">{t('lines.deploymentFlow')}</h3>
        <div className="settings-group-heading">
          <label><span id="lines-heading">{t('lines.releaseLine')}</span><select aria-labelledby="lines-heading" value={activeLine?.key ?? ''} onChange={e => { setLineKey(e.target.value); setStageKey('') }}>
            {current.lines.map(l => <option key={l.key} value={l.key}>{l.name || t('lines.newReleaseLine')}</option>)}
          </select></label>
          <button className="button" type="button" disabled={locked} onClick={() => {
            const next = { ...newRow(), id: '', name: '', stages: [newStage()] }
            setLineKey(next.key)
            setStageKey(next.stages[0].key)
            edit((value) => ({ ...value, lines: [...value.lines, next] }))
          }}><Plus size={16} aria-hidden="true" />{t('lines.addReleaseLine')}</button>
        </div>
        {current.lines.map((line, index) => {
          if (line.key !== activeLine?.key) return null
          const usesLine = line.stages.some((stage) => usage.has(`${line.id}/${stage.id}`))
          const hasBatch = line.stages.some((stage) => batchStages.has(`${line.id}/${stage.id}`))
          const changeLine = (patch: Partial<LineDraft>) => updateLine(line.key, (row) => ({ ...row, ...patch }))
          const name = line.name || line.id || t('lines.newReleaseLine')
          return <fieldset disabled={locked} className="line-settings-group" key={line.key}>
            <legend className="flow-sr">{name}</legend>
            <div className="flow-line-options">
            <div className="field-grid">
              <Identifier label={t('lines.releaseLineId')} row={line} onChange={(id) => changeLine({ id })} />
              <label>{t('lines.releaseLineName')}<input required name="line-name" value={line.name}
                onChange={(event) => changeLine({ name: event.target.value })} /></label>
            </div>
            <div className="settings-row-actions">
              {usesLine ? <span className="muted">{t('lines.hasActiveAssignments')}</span> : null}
              {hasBatch ? <span className="muted">{t('lines.hasReleaseBatches')}</span> : null}
              <OrderButtons name={name} index={index} length={current.lines.length} onMove={(offset) =>
                edit((value) => ({ ...value, lines: reorder(value.lines, index, offset) }))} />
              <RemoveButton label={t('lines.removeReleaseLine', { name })} disabled={usesLine || hasBatch || current.lines.length === 1}
                onClick={() => edit((value) => ({ ...value, lines: value.lines.filter(({ key }) => key !== line.key) }))} />
            </div>
            </div>
            <div className="pipeline-canvas">
              <div className="pipeline-caption"><GitBranch size={16} aria-hidden="true" />{t('lines.promotionOrder')}</div>
              <ol className="pipeline-track" ref={pipeline} aria-label={t('lines.stagePromotionOrder')}>
                {line.stages.map((stage, i) => {
                  const target = current.targets.find((item) => item.key === stage.targetKey)
                  const Icon = stage.kind === 'release' ? Flag : stage.kind === 'tracking' ? ListChecks : Box
                  const binding = stage.kind === 'tracking' ? t('lines.ticketTrackingOnly')
                    : target ? t('lines.target', { name: target.name || target.id || t('lines.newTarget') }) : t('lines.noDeploymentTarget')
                  return <li key={stage.key}>
                    {i > 0 ? <ArrowRight className="flow-arrow" size={19} aria-hidden="true" /> : null}
                    <button type="button" className="pipeline-node" aria-pressed={stage.key === activeStage?.key}
                      aria-label={t('lines.editStage', { name: stage.name || t('lines.newStage'), binding })}
                      onClick={() => setStageKey(stage.key)}>
                      <span><Icon size={16} aria-hidden="true" />{stage.name || t('lines.newStage')}</span>
                      <small>{binding}</small>
                    </button>
                  </li>
                })}
                <li>
                  <button className="button flow-add-stage" type="button" onClick={() => {
                    const stage = newStage()
                    setStageKey(stage.key)
                    updateLine(line.key, row => ({ ...row, stages: [...row.stages, stage] }))
                    requestAnimationFrame(() => pipeline.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus())
                  }}><Plus size={16} aria-hidden="true" />{t('lines.addStage')}</button>
                </li>
              </ol>

            </div>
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
              showTargets()
            }}><Layers size={15} aria-hidden="true" />{t('lines.editThisDeploymentTarget')}</button>}
          </fieldset>
        })}
      </section>
      <section className="form flow-pane" aria-labelledby="targets-heading">
        <div className="settings-group-heading">
          <div><h3 id="targets-heading" ref={targetsHeading} tabIndex={-1}>{t('lines.physicalDeploymentTargets')}</h3>
            <p className="muted">{t('lines.stagesThatDeployToSame')}</p>
          </div>
          <button className="button" type="button" disabled={locked || outdated} aria-haspopup="dialog" onClick={(event) => {
            event.currentTarget.focus()
            setEditing({ ...newRow(), id: '', name: '', environment: '' })
          }}><Plus size={16} aria-hidden="true" />{t('lines.addTarget')}</button>
        </div>
        {legacyProduction ? <div className="settings-group-heading">
          <span>{t('lines.productionDeployment')}<code>{legacyProduction.name}</code></span>
          <button className="button" type="button" aria-haspopup="dialog" onClick={(event) => { event.currentTarget.focus(); setLegacyOpen(true) }}>
            <Webhook size={16} aria-hidden="true" />{t('lines.productionExternalWebhooks')}
          </button>
        </div> : null}
        <div className="flow-choices" role="group" aria-label={t('lines.selectDeploymentTarget')}>
          {current.targets.map((item) => <button type="button" key={item.key} aria-pressed={activeTarget?.key === item.key}
            onClick={() => setTargetKey(item.key)}>{item.name || item.id || t('lines.newTarget')}</button>)}
        </div>
        {missingTarget ? <Notice tone="warning">{t('lines.deploymentTargetNotFoundSelect')}</Notice> : null}
        {current.targets.filter((item) => item.key === activeTarget?.key).map((target) => {
          const boundStages = current.lines.flatMap((line) => line.stages.filter(({ targetKey }) => targetKey === target.key)
            .map((stage) => `${line.name} / ${stage.name}`))
          const inUse = boundStages.length > 0 || current.lines.some((line) => line.stages.some(({ upstreamKey }) => upstreamKey === target.key))
          return <fieldset disabled={locked} key={target.key}>
            <legend>{target.name}</legend>
            <p>{t('lines.targetId')}<code>{target.id}</code>{t('lines.gitlabEnvironment')}<code>{target.environment}</code></p>
            <div className="settings-row-actions">
              <button className="button" type="button" disabled={outdated} aria-haspopup="dialog"
                onClick={(event) => { event.currentTarget.focus(); setEditing(target) }}>
                <Settings2 size={16} aria-hidden="true" />{t('lines.targetSettings')}
              </button>
              <span className="muted">{boundStages.length ? boundStages.join(t('common.comma')) : t('lines.noStagesAssigned')}</span>
              {!target.isNew ? <Link className="button" to={boardEnvironmentsUrl(board.workspaceId, board.id, target.id)}>
                {t('lines.viewEnvironment')}
              </Link> : null}
              {inUse ? <span className="muted">{t('lines.usedByStages')}</span> : null}
              <RemoveButton label={t('lines.removeTarget', { name: target.name || target.id || t('lines.newTarget') })} disabled={inUse}
                onClick={() => edit((value) => ({ ...value, targets: value.targets.filter(({ key }) => key !== target.key) }))} />
            </div>
          </fieldset>
        })}
      </section>
      <div className="form-actions">
        {outdated ? <button className="button" type="button" disabled={busy}
          onClick={() => void reload()}>{reloading ? t('lines.loading') : t('lines.loadLatestAndDiscardDraft')}</button>
          : draft ? <button className="button" type="button" disabled={busy} onClick={clearDraft}>{t('lines.discardDraft')}</button> : null}
        <button className="button primary" type="submit" disabled={locked || !draft || outdated}>
          {save.isPending ? t('common.saving') : t('lines.saveReleaseLineSettings')}
        </button>
      </div>
    </form>
    {editing ? <TargetSettingsDialog board={board} data={data} target={editing} onClose={() => setEditing(undefined)}
      lineDraft={{
        topology: requestFrom(current),
        isNew: editing.isNew,
        branchError: branchOverlap?.targetIds.includes(editing.id) ? branchOverlap.message : undefined,
        apply: (value) => applyTarget(editing, value),
      }} /> : null}
    {legacyOpen && legacyProduction ? <TargetDialog title={t('lines.deploymentTarget', { name: legacyProduction.name })} initial="webhooks"
      onClose={() => setLegacyOpen(false)}
      ci={<p>{t('lines.production')}<code>{legacyProduction.name}</code>{t('lines.usesServiceConnectionSettingsAnd')}</p>}
      artifacts={<p>{t('lines.noPhysicalTargetIsLinked')}</p>}
      webhooks={<TargetWebhooks workspaceId={board.workspaceId} boardId={board.id} targetId={legacyProduction.id} />} /> : null}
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
  const name = stage.name || stage.id || t('lines.newStage')
  const reasonId = useId()
  const deleteReasons = [
    count ? t('lines.itHasActiveAssignmentCount', { count }) : '',
    hasBatch ? t('lines.releaseBatchUsesThisStage') : '',
    length === 1 ? t('lines.eachReleaseLineNeedsAt') : '',
  ].filter(Boolean)
  const choices = (selected?: string) => <>
    {selected && !targets.some(({ key }) => key === selected)
      ? <option value={selected}>{t('lines.notConfigured', { selected: savedTargetId(selected) ?? selected })}</option> : null}
    {targets.filter(({ id, key }) => id || key === selected).map((target) =>
      <option key={target.key} value={target.key}>{target.name || target.id || t('lines.newTarget')}</option>)}
  </>
  return <fieldset className="stage-settings">
    <legend className="flow-sr">{t('lines.stageSettings', { name })}</legend>
    <div className="stage-settings-heading">
      <h3>{t('lines.stageSettings', { name })}</h3>
      <button className="button" type="button" disabled={deleteReasons.length > 0}
        aria-describedby={deleteReasons.length ? reasonId : undefined} onClick={onRemove}>
        <Trash2 size={16} aria-hidden="true" />{t('lines.deleteStage')}
      </button>
    </div>
    {deleteReasons.length ? <p className="muted stage-delete-reason" id={reasonId}>{t('lines.deleteReason', { join: deleteReasons.join(t('common.comma')) })}</p> : null}
    <div className="field-grid">
      <Identifier label={t('lines.stageId')} row={stage} onChange={(id) => onChange({ id })} />
      <label>{t('common.stageName')}<input required name="stage-name" value={stage.name} onChange={(event) => onChange({ name: event.target.value })} /></label>
      <label>{t('lines.stagePurpose')}<select name="stage-kind" value={stage.kind} disabled={Boolean(fixedKind) || count > 0 || hasBatch}
        onChange={(event) => onChange({ kind: event.target.value as StageKind, targetKey: undefined, upstreamKey: undefined })}>
        {Object.entries(stageKinds()).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select></label>
      {stage.kind !== 'tracking' ? <label>{t('common.deploymentTarget')}<select name="stage-target" required={stage.kind === 'deploy'}
        value={stage.targetKey ?? ''} onChange={(event) => onChange({ targetKey: event.target.value })}>
        <option value="">{stage.kind === 'deploy' ? t('lines.selectTarget') : t('lines.noDeploymentTarget2')}</option>
        {choices(stage.targetKey)}
      </select></label> : null}
      {stage.kind === 'deploy' ? <label><span id="stage-upstream-label">{t('lines.buildSources')}</span><select aria-labelledby="stage-upstream-label" aria-describedby="stage-upstream-help" name="stage-upstream" value={stage.upstreamKey ?? ''}
        onChange={(event) => onChange({ upstreamKey: event.target.value })}>
        <option value="">{t('common.baseBranch')}</option>
        {choices(stage.upstreamKey)}
      </select><small id="stage-upstream-help" className="muted">{t('lines.buildsIncludeLastSuccessfulVersion')}</small></label> : null}
    </div>
    <div className="settings-row-actions">
      <span className="muted">{t('lines.positionOf', { position: index + 1, count: length })}</span>
      <button className="button flow-order" type="button" disabled={index === 0} onClick={() => onMove(-1)}>
        <ArrowLeft size={15} aria-hidden="true" />{t('lines.moveEarlier')}</button>
      <button className="button flow-order" type="button" disabled={index === length - 1} onClick={() => onMove(1)}>
        {t('lines.moveLater')}<ArrowRight size={15} aria-hidden="true" /></button>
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
    <button className="icon-button" type="button" aria-label={t('common.moveUp', { name })} title={t('common.moveUp2')} disabled={index === 0}
      onClick={() => onMove(-1)}><ArrowUp size={16} aria-hidden="true" /></button>
    <button className="icon-button" type="button" aria-label={t('common.moveDown', { name })} title={t('common.moveDown2')} disabled={index === length - 1}
      onClick={() => onMove(1)}><ArrowDown size={16} aria-hidden="true" /></button>
  </>
}

function RemoveButton({ label, disabled, onClick }: { label: string; disabled: boolean; onClick: () => void }) {
  return <button className="icon-button" type="button" aria-label={label} title={label} disabled={disabled} onClick={onClick}>
    <Trash2 size={16} aria-hidden="true" />
  </button>
}
