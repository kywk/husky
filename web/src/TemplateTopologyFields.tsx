import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useEffect, useId, useRef } from 'react'
import type { DeploymentStage, DeploymentTarget, StageKind } from './deploymentLineContracts'
import type { DeploymentTemplateDraft } from './deploymentTemplateContracts'
import type { SuccessBranchOverlap } from './successBranchOverlap'
import { Notice } from './ui'
import { labels, t } from './i18n'

type Topology = Pick<DeploymentTemplateDraft, 'lines' | 'targets'>
type TargetRow = DeploymentTarget & { key: string }
type StageRow = Omit<DeploymentStage, 'targetId' | 'upstreamTargetId'> & {
  key: string
  targetKey?: string
  upstreamKey?: string
}
type LineRow = { key: string; id: string; name: string; stages: StageRow[] }

interface TopologyDraft {
  targets: TargetRow[]
  lines: LineRow[]
}

const kinds = (): Record<StageKind, string> => labels('lines.kinds')

export function editTopology(topology: Topology): TopologyDraft {
  const targets = topology.targets.map((target) => ({ ...target, key: `target:${target.id}` }))
  const targetKeys = new Map(targets.map(({ id, key }) => [id, key]))
  return {
    targets,
    lines: topology.lines.map(({ id, name, stages }) => ({
      id, name, key: `line:${id}`,
      stages: stages.map(({ id, name, kind, targetId, upstreamTargetId }) => ({
        id, name, kind, key: `stage:${id}`,
        targetKey: targetKeys.get(targetId ?? ''), upstreamKey: targetKeys.get(upstreamTargetId ?? ''),
      })),
    })),
  }
}

export function readTopology(draft: TopologyDraft): Topology {
  const ids = new Map(draft.targets.map(({ key, id }) => [key, id]))
  return {
    targets: draft.targets.map(({ id, name, environment, successBranch, ci }) => ({
      id, name: name.trim(), environment: environment.trim(), successBranch: successBranch?.trim() || undefined, ci,
    })),
    lines: draft.lines.map(({ id, name, stages }) => ({
      id, name: name.trim(), stages: stages.map(({ id, name, kind, targetKey, upstreamKey }) => ({
        id, kind, name: name.trim(), targetId: kind === 'tracking' ? undefined : ids.get(targetKey ?? ''),
        upstreamTargetId: kind === 'deploy' ? ids.get(upstreamKey ?? '') : undefined,
      })),
    })),
  }
}

export function TemplateTopologyFields({ value, change, disabled, branchOverlap }: {
  value: TopologyDraft
  change: (draft: TopologyDraft) => void
  disabled: boolean
  branchOverlap?: SuccessBranchOverlap
}) {
  const errorId = useId()
  const errorSummary = useRef<HTMLDivElement>(null)
  const errorMessage = branchOverlap?.message
  useEffect(() => {
    if (errorMessage) errorSummary.current?.focus()
  }, [errorMessage])

  const sequence = useRef(0)
  const nextKey = () => `new-${++sequence.current}`
  const newStage = (): StageRow => ({ key: nextKey(), id: '', name: '', kind: 'tracking' })

  function updateLine(line: LineRow) {
    change({ ...value, lines: value.lines.map((item) => item.key === line.key ? line : item) })
  }

  function updateTarget(target: TargetRow) {
    change({ ...value, targets: value.targets.map((item) => item.key === target.key ? target : item) })
  }

  return <>
    <section className="form">
      <div className="settings-group-heading">
        <h3>{t('lines.physicalDeploymentTargets')}</h3>
        <button className="button" type="button" disabled={disabled} onClick={() => change({
          ...value, targets: [...value.targets, { key: nextKey(), id: '', name: '', environment: '' }],
        })}><Plus size={16} aria-hidden="true" />{t('lines.addTarget')}</button>
      </div>
      {errorMessage ? <div id={errorId} ref={errorSummary} tabIndex={-1}>
        <Notice tone="danger">{errorMessage}</Notice>
      </div> : null}
      {value.targets.map((target) => {
        const used = value.lines.some((line) => line.stages.some((stage) =>
          stage.targetKey === target.key || stage.upstreamKey === target.key))
        const branchInvalid = branchOverlap?.targetIds.includes(target.id)
        return <fieldset disabled={disabled} key={target.key}>
          <legend>{target.name || t('lines.newTarget')}</legend>
          <div className="field-grid">
            <Identifier label={t('common.targetId')} value={target.id} change={(id) => updateTarget({ ...target, id })} />
            <label>{t('lines.targetName')}<input required name="targetName" value={target.name}
              onChange={(event) => updateTarget({ ...target, name: event.target.value })} /></label>
            <label>{t('common.gitlabEnvironment')}<input required name="environment" value={target.environment} spellCheck={false}
              onChange={(event) => updateTarget({ ...target, environment: event.target.value })} /></label>
            <label>{t('lines.successfulDeploymentBranch')}<input name="successBranch" value={target.successBranch ?? ''} spellCheck={false}
              autoCorrect="off" autoCapitalize="none" placeholder="deploy/staging"
              aria-invalid={branchInvalid || undefined}
              aria-describedby={branchInvalid ? errorId : undefined}
              onChange={(event) => updateTarget({ ...target, successBranch: event.target.value })} /></label>
          </div>
          <div className="settings-row-actions">
            <RemoveRow label={t('lines.removeTarget', { name: target.name || target.id || t('lines.newTarget2') })} disabled={used}
              remove={() => change({ ...value, targets: value.targets.filter(({ key }) => key !== target.key) })} />
            {used ? <span className="muted">{t('lines.usedByStages')}</span> : null}
          </div>
        </fieldset>
      })}
    </section>
    <section className="form">
      <div className="settings-group-heading">
        <h3>{t('lines.releaseLinesAndStages')}</h3>
        <button className="button" type="button" disabled={disabled} onClick={() => change({
          ...value, lines: [...value.lines, { key: nextKey(), id: '', name: '', stages: [newStage()] }],
        })}><Plus size={16} aria-hidden="true" />{t('lines.addReleaseLine')}</button>
      </div>
      {value.lines.map((line, index) => <fieldset disabled={disabled} className="line-settings-group" key={line.key}>
        <legend>{line.name || t('lines.newReleaseLine')}</legend>
        <div className="field-grid">
          <Identifier label={t('lines.releaseLineId')} value={line.id} change={(id) => updateLine({ ...line, id })} />
          <label>{t('lines.releaseLineName')}<input required name="lineName" value={line.name}
            onChange={(event) => updateLine({ ...line, name: event.target.value })} /></label>
        </div>
        <div className="settings-row-actions">
          <RowOrder label={line.name || t('lines.newReleaseLine')} index={index} length={value.lines.length}
            move={(offset) => change({ ...value, lines: moveRow(value.lines, index, offset) })} />
          <RemoveRow label={t('lines.removeReleaseLine', { name: line.name || line.id || t('lines.newReleaseLine') })} disabled={value.lines.length === 1}
            remove={() => change({ ...value, lines: value.lines.filter(({ key }) => key !== line.key) })} />
        </div>
        <ol className="stage-settings-list" role="list">
          {line.stages.map((stage, index) => <li key={stage.key}>
            <StageFields stage={stage} targets={value.targets} index={index} length={line.stages.length}
              change={(updated) => updateLine({ ...line, stages: line.stages.map((item) => item.key === stage.key ? updated : item) })}
              move={(offset) => updateLine({ ...line, stages: moveRow(line.stages, index, offset) })}
              remove={() => updateLine({ ...line, stages: line.stages.filter(({ key }) => key !== stage.key) })} />
          </li>)}
        </ol>
        <button className="button" type="button" onClick={() => updateLine({ ...line, stages: [...line.stages, newStage()] })}>
          <Plus size={16} aria-hidden="true" />{t('lines.addStage')}
        </button>
      </fieldset>)}
    </section>
  </>
}

function StageFields({ stage, targets, index, length, change, move, remove }: {
  stage: StageRow
  targets: TargetRow[]
  index: number
  length: number
  change: (stage: StageRow) => void
  move: (offset: number) => void
  remove: () => void
}) {
  const name = stage.name || stage.id || t('lines.newStage')
  const options = targets.map(({ key, id, name }) => <option key={key} value={key}>{name || id || t('lines.newTarget')}</option>)
  return <fieldset className="stage-settings">
    <legend>{name}</legend>
    <div className="field-grid">
      <Identifier label={t('lines.stageId')} value={stage.id} change={(id) => change({ ...stage, id })} />
      <label>{t('common.stageName')}<input required name="stageName" value={stage.name}
        onChange={(event) => change({ ...stage, name: event.target.value })} /></label>
      <label>{t('lines.stagePurpose')}<select name="kind" value={stage.kind} onChange={(event) => change({
        ...stage, kind: event.target.value as StageKind, targetKey: undefined, upstreamKey: undefined,
      })}>
        {Object.entries(kinds()).map(([kind, label]) => <option key={kind} value={kind}>{label}</option>)}
      </select></label>
      {stage.kind !== 'tracking' ? <label>{t('common.deploymentTarget')}<select name="target" value={stage.targetKey ?? ''}
        required={stage.kind === 'deploy'} onChange={(event) => change({ ...stage, targetKey: event.target.value })}>
        <option value="">{stage.kind === 'deploy' ? t('lines.selectTarget2') : t('lines.noDeploymentTarget2')}</option>{options}
      </select></label> : null}
      {stage.kind === 'deploy' ? <label>{t('lines.buildSources')}<select name="upstream" value={stage.upstreamKey ?? ''}
        onChange={(event) => change({ ...stage, upstreamKey: event.target.value })}>
        <option value="">{t('common.baseBranch')}</option>{options}
      </select></label> : null}
    </div>
    <div className="settings-row-actions">
      <RowOrder label={name} index={index} length={length} move={move} />
      <RemoveRow label={t('lines.removeStage', { name })} disabled={length === 1} remove={remove} />
    </div>
  </fieldset>
}

function Identifier({ label, value, change }: { label: string; value: string; change: (id: string) => void }) {
  return <label>{label}<input required name="identifier" value={value} pattern="[a-z0-9][a-z0-9_\-]{0,63}"
    maxLength={64} autoCapitalize="none" spellCheck={false} onChange={(event) => change(event.target.value)} /></label>
}

function RowOrder({ label, index, length, move }: { label: string; index: number; length: number; move: (n: number) => void }) {
  return <>
    <button className="icon-button" type="button" aria-label={t('common.moveUp', { name: label })} title={t('common.moveUp2')} disabled={index === 0}
      onClick={() => move(-1)}><ArrowUp size={16} aria-hidden="true" /></button>
    <button className="icon-button" type="button" aria-label={t('common.moveDown', { name: label })} title={t('common.moveDown2')} disabled={index === length - 1}
      onClick={() => move(1)}><ArrowDown size={16} aria-hidden="true" /></button>
  </>
}

function RemoveRow({ label, disabled, remove }: { label: string; disabled: boolean; remove: () => void }) {
  return <button className="icon-button" type="button" aria-label={label} title={label} disabled={disabled}
    onClick={remove}><Trash2 size={16} aria-hidden="true" /></button>
}

function moveRow<T>(items: T[], index: number, offset: number) {
  const next = [...items]
  const destination = index + offset
  if (destination >= 0 && destination < next.length) {
    [next[index], next[destination]] = [next[destination], next[index]]
  }
  return next
}
