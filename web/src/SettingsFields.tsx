import { GitBranch, Layers, Plus, Trash2 } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { BoardSettings } from './contracts'
import type { DeploymentTopology, DeploymentStage } from './deploymentLineContracts'
import './settings-fields.css'
import { t } from './i18n'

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
    <div className="settings-field-heading" id={title}><GitBranch size={16} aria-hidden="true" focusable="false" />{t('settings.branchPatterns')}</div>
    <p className="muted" id={hint}>{t('settings.branchesMatchingAnyPatternAre')}<code>ticket/*</code>{t('settings.or')}<code>hotfix/*</code>{t('settings.period')}</p>
    {rows.map(({ id, value }, index) => <div className="settings-input-row" key={id}>
      <label>{rows.length === 1 ? t('settings.pattern') : t('settings.pattern2', { position: index + 1 })}
        <input name="ticketBranchPatterns" required defaultValue={value} placeholder={t('settings.eGTicket')}
          aria-describedby={hint} spellCheck={false} autoCapitalize="none" autoCorrect="off"
          ref={(node) => {
            if (node && pendingFocus.current === id) {
              pendingFocus.current = null
              node.focus()
            }
          }} />
      </label>
      {rows.length > 1 ? <button className="icon-button settings-remove" type="button"
        title={t('settings.removePattern')} aria-label={t('settings.removePattern2', { position: index + 1 })} onClick={() => {
          setRows((current) => current.filter((row) => row.id !== id))
          addButton.current?.focus()
        }}><Trash2 size={16} aria-hidden="true" focusable="false" /></button> : null}
    </div>)}
    <button className="button settings-add" type="button" ref={addButton} onClick={add}>
      <Plus size={16} aria-hidden="true" focusable="false" />{t('settings.addPattern')}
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
    <legend><span className="settings-field-heading"><Layers size={16} aria-hidden="true" focusable="false" />{t('settings.gitlabEnvironmentMapping')}</span></legend>
    <div className="settings-repeatable">
      <p className="muted" id={hint}>{t('settings.stageNamesAppearOnBoard')}</p>
      {rows.length === 0 ? <p className="muted">{t('settings.boardWillStartWithTracking')}</p> : null}
      {rows.map(({ id, name, environment }, index) => <div className="settings-input-row environment-mapping-row" key={id}>
        <input type="hidden" name="environmentRowId" value={id} />
        <label>{t('common.stageName')}<input name="stageName" required defaultValue={name} placeholder={t('settings.eGAcceptance')}
          ref={(node) => {
            if (node && pendingFocus.current === id) {
              pendingFocus.current = ''
              node.focus()
            }
          }} /></label>
        <label>{t('common.gitlabEnvironment')}<input name="gitlabEnvironment" required defaultValue={environment} placeholder={t('settings.eGStaging')}
          spellCheck={false} autoCapitalize="none" autoCorrect="off" /></label>
        <button className="icon-button settings-remove" type="button" title={t('settings.removeEnvironment')}
          aria-label={t('settings.removeEnvironment2', { position: index + 1 })} onClick={() => {
            setRows((current) => current.filter((row) => row.id !== id))
            addButton.current?.focus()
          }}><Trash2 size={16} aria-hidden="true" focusable="false" /></button>
      </div>)}
      <button className="button settings-add" type="button" ref={addButton} onClick={add}>
        <Plus size={16} aria-hidden="true" focusable="false" />{t('settings.addEnvironment')}
      </button>
    </div>
  </fieldset>
}
