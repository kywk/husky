import { ArrowDown, ArrowUp } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { enc, write, type Flow, type Step, type Values, type Version } from './api'
import { compareVersions, missingInputs } from './flowModel'
import { closeDialog, Failure, Fields, ParameterInput, Pill, shown, Tile, useAction } from './Shared'
import { Dialog } from '../ui'

export interface Defaults {
  revision: number
  overrides: Values
}
const needs: Record<string, string> = { required: '必要', optional: '選用', none: '不需要' }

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
        <h3 className="panel-title">元件設定</h3>
        <label className="inline"><input type="checkbox" checked={step.enabled}
          onChange={(e) => update({ enabled: e.target.checked })} />啟用</label>
      </div>
      <div className="identity">
        <Tile category={version?.category} />
        <div><strong>{version?.displayName ?? '找不到此版本'}</strong><small>v{version?.version ?? '—'}</small></div>
      </div>
      {Object.keys(schema?.parameters ?? {}).length ? <>
        <div className="row"><h4>此階段參數</h4>
          {!readOnly && defaults ? <button type="button" className="plain" aria-haspopup="dialog" onClick={() => edit(true)}>看板預設</button> : null}
        </div>
        <Failure error={defaultsError} />
        <Fields schema={schema} defaults={defaults?.overrides} values={step.overrides ?? {}}
          change={(overrides) => update({ overrides })} />
      </> : <p>此元件沒有可調整的參數。</p>}
      <hr />
      <h4>唯讀輸入</h4>
      <div className="row">原始碼 <Pill>{needs[schema?.inputs?.source ?? ''] ?? '不需要'}</Pill></div>
      <div className="row">最終產物 <Pill>{needs[schema?.inputs?.artifacts ?? ''] ?? '不需要'}</Pill></div>
      {schema?.inputs?.upstream?.length ? <>
        <h4>使用前組輸出</h4>
        {schema.inputs.upstream.map((port) => {
          const choices = groups.slice(0, index).flatMap((group, i) => group.steps.filter((s) => s.enabled).flatMap((s) =>
            find(s)?.schema.outputs?.filter((o) => o.mediaType === port.mediaType)
              .map((o) => ({ input: port.name, stepId: s.id, output: o.name, group: i + 1, name: find(s)!.displayName })) ?? []))
          const bindings = step.bindings ?? []
          const absent = missing.includes(port.name)
          return <label key={port.name}>{port.name} <Pill tone={absent ? 'warn' : undefined}>{port.required ? '必要' : '選用'}</Pill>
            <select aria-invalid={absent || undefined} value={choices.findIndex((c) => bindings.some((b) =>
              b.input === c.input && b.stepId === c.stepId && b.output === c.output))}
            onChange={(e) => {
              const choice = choices[Number(e.target.value)]
              update({ bindings: [...bindings.filter((b) => b.input !== port.name),
                ...(choice ? [{ input: choice.input, stepId: choice.stepId, output: choice.output }] : [])] })
            }}>
              <option value={-1}>{choices.length ? '不使用' : '前組沒有相符的輸出'}</option>
              {choices.map((c, i) => <option key={i} value={i}>第 {c.group} 組 {c.name} · {c.output}</option>)}
            </select>
          </label>
        })}
      </> : null}
      <label>執行失敗時
        <select value={step.onError} onChange={(e) => update({ onError: e.target.value })}>
          <option value="continue">警告並繼續</option>
          <option value="stop">停止後續外掛</option>
        </select>
      </label>
      <label>元件版本
        <select value={step.versionId} onChange={(e) => update({ versionId: e.target.value, overrides: {}, bindings: [] })}>
          {!version ? <option value={step.versionId}>找不到此版本</option> : null}
          {versions.filter((v) => v.templateId === version?.templateId).sort((a, b) => compareVersions(b.version, a.version))
            .map((v) => <option key={v.versionId} value={v.versionId} disabled={v.status !== 'published'}>
              {v.version}{v.status === 'published' ? '' : '（已停用）'}
            </option>)}
        </select>
      </label>
      <label>移動元件
        <select value={index} onChange={(e) => onPlace(step, Number(e.target.value))}>
          {groups.map((g, i) => <option key={g.id} value={i}>第 {i + 1} 組</option>)}
          <option value={groups.length}>另建最後一組</option>
        </select>
      </label>
      {readOnly ? null : <div className="actions step-actions">
        <button type="button" aria-label="整組往前" title="整組往前" disabled={!index} onClick={() => onReorder(index - 1)}><ArrowUp size={16} aria-hidden="true" /></button>
        <button type="button" aria-label="整組往後" title="整組往後" disabled={index === groups.length - 1} onClick={() => onReorder(index + 1)}><ArrowDown size={16} aria-hidden="true" /></button>
        <button type="button" onClick={onCopy}>複製</button>
        <button type="button" className="danger" onClick={() => onPlace(step, -1)}>移除</button>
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
  return <Dialog title={`看板預設 · ${version.displayName}`} busy={pending} onClose={onClose}>
    <form onSubmit={async (e) => {
      e.preventDefault()
      const form = e.currentTarget
      const saved = await act(async () => {
        const result = await write<Defaults>(base + '/defaults/' + enc(version.versionId),
          { expectedRevision: opened.revision, overrides: values }, 'PUT')
        onSaved(result.revision - opened.revision)
        return '已更新看板預設'
      })
      if (saved) closeDialog({ currentTarget: form })
    }}>
      <p>套用到此看板未覆寫的階段。清空後沿用工作區範本。</p>
      {status}
      <fieldset disabled={pending}>
        {Object.entries(version.schema.parameters).map(([k, p]) => <div className="field" key={k}>
          <label>{p.label || k} · 範本 {shown(p.default)}
            <ParameterInput name={k} parameter={p} optional disabled={!p.overridable} value={values[k] ?? (p.type === 'integer' || p.type === 'string' ? undefined : p.default)}
              onChange={(v) => {
                const next = { ...values }
                if (v === '') delete next[k]
                else next[k] = v
                set(next)
              }} />
          </label>
          <div className="row"><small>{!p.overridable ? '範本鎖定' : Object.hasOwn(values, k) ? '看板預設' : '沿用範本'}</small>
            {Object.hasOwn(values, k) ? <button type="button" className="plain" onClick={() => {
              const next = { ...values }
              delete next[k]
              set(next)
            }}>沿用範本</button> : null}
          </div>
        </div>)}
        <footer>
          <button type="button" onClick={closeDialog}>取消</button>
          <button className="primary">套用看板預設</button>
        </footer>
      </fieldset>
    </form>
  </Dialog>
}
