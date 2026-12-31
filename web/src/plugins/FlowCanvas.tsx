import { ChevronDown, GripVertical, Plus, TriangleAlert } from 'lucide-react'
import { useState, type DragEvent } from 'react'
import type { Flow, Step, Values, Version } from './api'
import { missingInputs, stepSummary } from './flowModel'
import { Tile } from './Shared'
import { triggers } from './Summary'
import { t } from '../i18n'

export function FlowCanvas({ stage, flow, find, defaults, selected, disabled, readOnly, onSelect, onDropStep, onDropVersion,
  onChoose, onTrigger, onSource }: {
  stage: string
  flow: Flow
  find: (s: Step) => Version | undefined
  defaults: Map<string, Values>
  selected?: string
  disabled: boolean
  readOnly: boolean
  onSelect: (id: string) => void
  onDropStep: (id: string, target: number) => void
  onDropVersion: (id: string, target: number) => void
  onChoose: (target: number) => void
  onTrigger: () => void
  onSource: () => void
}) {
  const [over, setOver] = useState<number>()
  const groups = flow.groups ?? []
  const locked = disabled || readOnly
  const drop = (target: number) => locked ? {} : {
    'data-over': over === target || undefined,
    onDragOver: (e: DragEvent) => {
      if (!e.dataTransfer.types.some((type) => type === 'step' || type === 'version')) return
      e.preventDefault()
      if (over !== target) setOver(target)
    },
    onDragLeave: (e: DragEvent) => {
      if (!(e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget))) setOver(undefined)
    },
    onDrop: (e: DragEvent) => {
      e.preventDefault()
      setOver(undefined)
      const step = e.dataTransfer.getData('step')
      if (step) onDropStep(step, target)
      else onDropVersion(e.dataTransfer.getData('version'), target)
    },
  }
  return <section className="canvas" aria-label={t('flows.flowCanvas')}>
    <div className="row">
      <strong>{t('flows.componentCount', { stage, count: groups.reduce((n, g) => n + g.steps.length, 0) })}</strong>
      <button type="button" className="plain" aria-haspopup="dialog" onClick={onSource}>{t('flows.sourceCodeSettings')}</button>
    </div>
    <button type="button" className="trigger" aria-haspopup="dialog" onClick={onTrigger}>
      <Tile bolt /><span><small>{t('flows.trigger')}</small>{triggers()[flow.trigger] ?? flow.trigger}</span>
      <ChevronDown size={16} aria-hidden="true" />
    </button>
    {groups.map((group, i) => <div className="stage-group" key={group.id}>
      <div className="wire" aria-hidden="true" />
      <div className="group" role="group" aria-label={t('flows.group', { position: i + 1 })} {...drop(i)}>
        <div className="row">
          <strong>{t('flows.group', { position: i + 1 })}<span>{group.steps.length > 1 ? t('flows.runsInParallel') : t('flows.runsInOrder')}</span></strong>
          {readOnly ? null : <button type="button" className="plain" aria-haspopup="dialog" disabled={disabled} aria-label={t('flows.addToGroupInParallel', { position: i + 1 })}
            onClick={() => onChoose(i)}><Plus size={14} aria-hidden="true" />{t('flows.addInParallel')}</button>}
        </div>
        <div className="nodes">{group.steps.map((step) => {
          const version = find(step)
          const alert = !version || missingInputs(step, version).length > 0
          return <button type="button" key={step.id} data-step={step.id} aria-pressed={selected === step.id}
            className={'node' + (step.enabled ? '' : ' off')} draggable={!locked}
            onDragStart={(e) => {
              e.dataTransfer.setData('step', step.id)
              e.dataTransfer.effectAllowed = 'move'
            }}
            onDragEnd={() => setOver(undefined)} onClick={() => onSelect(step.id)}>
            <Tile category={version?.category} />
            <span>{version?.displayName ?? t('flows.unknownComponent')}
              <small className={alert ? 'needs' : undefined}>{alert ? <TriangleAlert size={13} aria-hidden="true" /> : null}
                {stepSummary(step, version, defaults.get(step.versionId))}</small>
            </span>
            {readOnly ? null : <GripVertical className="grip" size={17} aria-hidden="true" />}
          </button>
        })}</div>
      </div>
    </div>)}
    {readOnly ? null : <>
      <div className="wire" aria-hidden="true" />
      <button type="button" className="next" aria-haspopup="dialog" disabled={disabled} onClick={() => onChoose(groups.length)} {...drop(groups.length)}>
        <Plus size={17} aria-hidden="true" />{t('flows.addNextGroup')}
      </button>
    </>}
    <p className="end">{t('flows.pluginResultsAreForReference')}</p>
  </section>
}
