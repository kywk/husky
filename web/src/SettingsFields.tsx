import { GitBranch, Layers, Plus, Trash2 } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { BoardSettings } from './contracts'
import type { DeploymentTopology, DeploymentStage } from './deploymentLineContracts'
import './settings-fields.css'

function inputValues(data: FormData, name: string) {
  return data.getAll(name).map((value) => String(value).trim())
}

export function readBranchPatterns(data: FormData) {
  return inputValues(data, 'ticketBranchPatterns')
}

export function BranchPatternFields({ patterns }: { patterns: string[] }) {
  const title = useId()
  const hint = useId()
  const addButton = useRef<HTMLButtonElement>(null)
  const [rows, setRows] = useState(() => patterns.map((value, id) => ({ id, value })))
  const sequence = useRef(rows.length)
  const pendingFocus = useRef<number | null>(null)

  function add() {
    const id = sequence.current++
    pendingFocus.current = id
    setRows((current) => [...current, { id, value: '' }])
  }

  return <div className="settings-repeatable full-field" role="group" aria-labelledby={title}>
    <div className="settings-field-heading" id={title}><GitBranch size={16} aria-hidden="true" focusable="false" />分支比對規則</div>
    <p className="muted" id={hint}>符合任一規則的分支都會追蹤，例如 <code>ticket/*</code> 或 <code>hotfix/*</code>。</p>
    {rows.map(({ id, value }, index) => <div className="settings-input-row" key={id}>
      <label>{rows.length === 1 ? '比對樣式' : `規則 ${index + 1}`}
        <input name="ticketBranchPatterns" required defaultValue={value} placeholder="例如 ticket/*"
          aria-describedby={hint} spellCheck={false} autoCapitalize="none" autoCorrect="off"
          ref={(node) => {
            if (node && pendingFocus.current === id) {
              pendingFocus.current = null
              node.focus()
            }
          }} />
      </label>
      {rows.length > 1 ? <button className="icon-button settings-remove" type="button"
        title="移除規則" aria-label={`移除規則 ${index + 1}`} onClick={() => {
          setRows((current) => current.filter((row) => row.id !== id))
          addButton.current?.focus()
        }}><Trash2 size={16} aria-hidden="true" focusable="false" /></button> : null}
    </div>)}
    <button className="button settings-add" type="button" ref={addButton} onClick={add}>
      <Plus size={16} aria-hidden="true" focusable="false" />新增規則
    </button>
  </div>
}

const defaultEnvironments = [['dev', 'DEV'], ['sit', 'SIT'], ['uat', 'UAT']] as const
const initialRows = defaultEnvironments.map(([id, name]) => ({ id, name, environment: name }))

export function readEnvironments(data: FormData): { environments: BoardSettings['environments']; topology: DeploymentTopology } {
  const names = inputValues(data, 'stageName')
  const environmentNames = inputValues(data, 'gitlabEnvironment')
  const rows = inputValues(data, 'environmentRowId').map((id, index) => ({
    id, name: names[index], environment: environmentNames[index],
  }))
  const byId = new Map(rows.map((row) => [row.id, row]))
  const environments: BoardSettings['environments'] = { DEV: 'DEV', SIT: 'SIT', UAT: 'UAT' }
  for (const [id, name] of defaultEnvironments) {
    const row = byId.get(id)
    if (row) environments[name] = row.environment
  }

  const targetIds = new Map<string, string>()
  // A shared GitLab environment has one target. Prefer the existing UAT/SIT/DEV identity.
  for (const [id] of [...defaultEnvironments].reverse()) {
    const row = byId.get(id)
    if (row && !targetIds.has(row.environment)) targetIds.set(row.environment, id)
  }
  for (const { id, environment } of rows) {
    if (!targetIds.has(environment)) targetIds.set(environment, id)
  }
  const targets = rows.filter((row) => targetIds.get(row.environment) === row.id)
  const sit = byId.get('sit')
  const uat = byId.get('uat')
  const sitTarget = sit && targetIds.get(sit.environment)
  const uatTarget = uat && targetIds.get(uat.environment)
  const stages: DeploymentStage[] = rows.map(({ id, name, environment }) => {
    const targetId = targetIds.get(environment)
    const stage: DeploymentStage = { id, name, kind: 'deploy', targetId }
    if (id === 'dev' && targetId !== sitTarget && targetId !== uatTarget) stage.upstreamTargetId = sitTarget
    if (id === 'sit' && targetId !== uatTarget) stage.upstreamTargetId = uatTarget
    return stage
  })
  if (uat) stages.push({ id: 'release', name: '正式發版', kind: 'release' })
  if (stages.length === 0) stages.push({ id: 'tracking', name: '追蹤', kind: 'tracking' })
  return { environments, topology: { lines: [{ id: 'default', name: '預設', stages }], targets } }
}

export function EnvironmentMappingFields({ disabled }: { disabled: boolean }) {
  const hint = useId()
  const [rows, setRows] = useState<{ id: string; name: string; environment: string }[]>(initialRows)
  const sequence = useRef(1)
  const pendingFocus = useRef('')
  const addButton = useRef<HTMLButtonElement>(null)

  function add() {
    const id = `environment-${sequence.current++}`
    pendingFocus.current = id
    setRows((current) => [...current, { id, name: '', environment: '' }])
  }

  return <fieldset disabled={disabled} className="settings-mapping" aria-describedby={hint}>
    <legend><span className="settings-field-heading"><Layers size={16} aria-hidden="true" focusable="false" />GitLab 環境映射</span></legend>
    <div className="settings-repeatable">
      <p className="muted" id={hint}>階段名稱顯示在看板，GitLab 環境須與 CI/CD 的環境名稱一致。</p>
      {rows.length === 0 ? <p className="muted">目前會以追蹤階段開始。</p> : null}
      {rows.map(({ id, name, environment }, index) => <div className="settings-input-row environment-mapping-row" key={id}>
        <input type="hidden" name="environmentRowId" value={id} />
        <label>階段名稱<input name="stageName" required defaultValue={name} placeholder="例如 驗收"
          ref={(node) => {
            if (node && pendingFocus.current === id) {
              pendingFocus.current = ''
              node.focus()
            }
          }} /></label>
        <label>GitLab 環境<input name="gitlabEnvironment" required defaultValue={environment} placeholder="例如 staging"
          spellCheck={false} autoCapitalize="none" autoCorrect="off" /></label>
        <button className="icon-button settings-remove" type="button" title="移除環境"
          aria-label={`移除環境 ${index + 1}`} onClick={() => {
            setRows((current) => current.filter((row) => row.id !== id))
            addButton.current?.focus()
          }}><Trash2 size={16} aria-hidden="true" focusable="false" /></button>
      </div>)}
      <button className="button settings-add" type="button" ref={addButton} onClick={add}>
        <Plus size={16} aria-hidden="true" focusable="false" />新增環境
      </button>
    </div>
  </fieldset>
}
