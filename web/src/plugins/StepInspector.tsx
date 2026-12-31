import { ArrowDown, ArrowUp } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { enc, write, type Flow, type Step, type Values, type Version } from './api'
import { compareVersions, missingInputs } from './flowModel'
import { closeDialog, Failure, Fields, ParameterInput, Pill, shown, Tile, useAction } from './Shared'
import { Dialog } from '../ui'
import { labels, live, t } from '../i18n'

export interface Defaults {
  revision: number
  overrides: Values
}
const needs = (): Record<string, string> => labels('flows.needs')

export function StepInspector({ base, step, index, groups, versions, defaults, defaultsError, disabled, readOnly,
  onPlace, onReorder, onCopy, onDefaults }: {
  base: string
  step: Step
  index: number
  groups: Flow['groups']
  versions: Version[]
  defaults?: Defaults
  defaultsError: Error | null
  disabled: boolean
  readOnly: boolean
  onPlace: (step: Step, target: number) => void
  onReorder: (to: number) => void
  onCopy: () => void
  onDefaults: (delta: number) => void
}) {
  const [editing, edit] = useState(false)
  const version = versions.find((v) => v.versionId === step.versionId)
  const find = (s: Step) => versions.find((v) => v.versionId === s.versionId)
  const update = (change: Partial<Step>) => onPlace({ ...step, ...change }, index)
  const schema = version?.schema
  const missing = missingInputs(step, version)
  return <>
    <fieldset disabled={disabled || readOnly}>
      <div className="row">
        <h3 className="panel-title">{t('flows.componentSettings')}</h3>
        <label className="inline"><input type="checkbox" checked={step.enabled}
          onChange={(e) => update({ enabled: e.target.checked })} />{t('flows.enabled')}</label>
      </div>
      <div className="identity">
        <Tile category={version?.category} />
        <div><strong>{version?.displayName ?? t('flows.versionNotFound')}</strong><small>v{version?.version ?? '—'}</small></div>
      </div>
      {Object.keys(schema?.parameters ?? {}).length ? <>
        <div className="row"><h4>{t('flows.parametersForThisStage')}</h4>
          {!readOnly && defaults ? <button type="button" className="plain" aria-haspopup="dialog" onClick={() => edit(true)}>{t('flows.boardDefaults')}</button> : null}
        </div>
        <Failure error={defaultsError} />
        <Fields schema={schema} defaults={defaults?.overrides} values={step.overrides ?? {}}
          change={(overrides) => update({ overrides })} />
      </> : <p>{t('flows.thisComponentHasNoAdjustable')}</p>}
      <hr />
      <h4>{t('flows.readOnlyInputs')}</h4>
      <div className="row">{t('flows.sourceCode')}<Pill>{needs()[schema?.inputs?.source ?? ''] ?? t('flows.notNeeded')}</Pill></div>
      <div className="row">{t('flows.finalArtifacts')}<Pill>{needs()[schema?.inputs?.artifacts ?? ''] ?? t('flows.notNeeded')}</Pill></div>
      {schema?.inputs?.upstream?.length ? <>
        <h4>{t('flows.useOutputsFromEarlierGroups')}</h4>
        {schema.inputs.upstream.map((port) => {
          const choices = groups.slice(0, index).flatMap((group, i) => group.steps.filter((s) => s.enabled).flatMap((s) =>
            find(s)?.schema.outputs?.filter((o) => o.mediaType === port.mediaType)
              .map((o) => ({ input: port.name, stepId: s.id, output: o.name, group: i + 1, name: find(s)!.displayName })) ?? []))
          const bindings = step.bindings ?? []
          const absent = missing.includes(port.name)
          return <label key={port.name}>{port.name} <Pill tone={absent ? 'warn' : undefined}>{port.required ? t('flows.required') : t('flows.optional')}</Pill>
            <select aria-invalid={absent || undefined} value={choices.findIndex((c) => bindings.some((b) =>
              b.input === c.input && b.stepId === c.stepId && b.output === c.output))}
            onChange={(e) => {
              const choice = choices[Number(e.target.value)]
              update({ bindings: [...bindings.filter((b) => b.input !== port.name),
                ...(choice ? [{ input: choice.input, stepId: choice.stepId, output: choice.output }] : [])] })
            }}>
              <option value={-1}>{choices.length ? t('flows.dontUse') : t('flows.noMatchingOutputInEarlier')}</option>
              {choices.map((c, i) => <option key={i} value={i}>{t('flows.group2', { group: c.group, name: c.name, output: c.output })}</option>)}
            </select>
          </label>
        })}
      </> : null}
      <label>{t('flows.ifRunFails')}
        <select value={step.onError} onChange={(e) => update({ onError: e.target.value })}>
          <option value="continue">{t('flows.warnAndContinue')}</option>
          <option value="stop">{t('flows.stopLaterPlugins')}</option>
        </select>
      </label>
      <label>{t('flows.componentVersion')}
        <select value={step.versionId} onChange={(e) => update({ versionId: e.target.value, overrides: {}, bindings: [] })}>
          {!version ? <option value={step.versionId}>{t('flows.versionNotFound')}</option> : null}
          {versions.filter((v) => v.templateId === version?.templateId).sort((a, b) => compareVersions(b.version, a.version))
            .map((v) => <option key={v.versionId} value={v.versionId} disabled={v.status !== 'published'}>
              {v.version}{v.status === 'published' ? '' : t('flows.disabled2')}
            </option>)}
        </select>
      </label>
      <label>{t('flows.moveComponent')}
        <select value={index} onChange={(e) => onPlace(step, Number(e.target.value))}>
          {groups.map((g, i) => <option key={g.id} value={i}>{t('flows.group', { position: i + 1 })}</option>)}
          <option value={groups.length}>{t('flows.newLastGroup')}</option>
        </select>
      </label>
      {readOnly ? null : <div className="actions step-actions">
        <button type="button" aria-label={t('flows.moveGroupEarlier')} title={t('flows.moveGroupEarlier')} disabled={!index} onClick={() => onReorder(index - 1)}><ArrowUp size={16} aria-hidden="true" /></button>
        <button type="button" aria-label={t('flows.moveGroupLater')} title={t('flows.moveGroupLater')} disabled={index === groups.length - 1} onClick={() => onReorder(index + 1)}><ArrowDown size={16} aria-hidden="true" /></button>
        <button type="button" onClick={onCopy}>{t('common.duplicate')}</button>
        <button type="button" className="danger" onClick={() => onPlace(step, -1)}>{t('common.remove')}</button>
      </div>}
    </fieldset>
    {editing && version && defaults ? <DefaultsDialog base={base} version={version} saved={defaults}
      onSaved={onDefaults} onClose={() => edit(false)} /> : null}
  </>
}

function DefaultsDialog({ base, version, saved, onSaved, onClose }: {
  base: string
  version: Version
  saved: Defaults
  onSaved: (delta: number) => void
  onClose: () => void
}): ReactNode {
  // 開啟時固定修訂，避免背景更新後以舊內容覆蓋他人設定。
  const [opened] = useState(saved)
  const [values, set] = useState<Values>(saved.overrides ?? {})
  const { act, status, pending } = useAction(base)
  return <Dialog title={t('flows.boardDefaults2', { displayName: version.displayName })} busy={pending} onClose={onClose}>
    <form onSubmit={async (e) => {
      e.preventDefault()
      const form = e.currentTarget
      const saved = await act(async () => {
        const result = await write<Defaults>(base + '/defaults/' + enc(version.versionId),
          { expectedRevision: opened.revision, overrides: values }, 'PUT')
        onSaved(result.revision - opened.revision)
        return live(() => t('flows.boardDefaultsUpdated'))
      })
      if (saved) closeDialog({ currentTarget: form })
    }}>
      <p>{t('flows.appliesToStagesOnThis')}</p>
      {status}
      <fieldset disabled={pending}>
        {Object.entries(version.schema.parameters).map(([k, p]) => <div className="field" key={k}>
          <label>{t('flows.template', { label: p.label || k, shown: shown(p.default) })}
            <ParameterInput name={k} parameter={p} optional disabled={!p.overridable} value={values[k] ?? (p.type === 'integer' || p.type === 'string' ? undefined : p.default)}
              onChange={(v) => {
                const next = { ...values }
                if (v === '') delete next[k]
                else next[k] = v
                set(next)
              }} />
          </label>
          <div className="row"><small>{!p.overridable ? t('flows.lockedByTemplate') : Object.hasOwn(values, k) ? t('flows.boardDefault') : t('flows.usesTemplate')}</small>
            {Object.hasOwn(values, k) ? <button type="button" className="plain" onClick={() => {
              const next = { ...values }
              delete next[k]
              set(next)
            }}>{t('flows.useTemplate')}</button> : null}
          </div>
        </div>)}
        <footer>
          <button type="button" onClick={closeDialog}>{t('flows.canceled')}</button>
          <button className="primary">{t('flows.applyBoardDefaults')}</button>
        </footer>
      </fieldset>
    </form>
  </Dialog>
}
