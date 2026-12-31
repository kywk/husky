import './operations.css'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BookOpen, Clock3, Layers, Link2, RotateCw, Settings2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, isUnavailable } from './api'
import { BoardGovernanceSettings } from './BoardGovernanceSettings'
import type { BoardSettings, BoardSummary, ConnectBoard, Environment, GitLabProject } from './contracts'
import { queries, refreshTickets } from './queries'
import { boardUrl, useBoardSummary, useWorkspace } from './routes'
import { BranchPatternFields, EnvironmentMappingFields, readBranchPatterns, readEnvironments } from './SettingsFields'
import { LoadError, Loading, Notice } from './ui'

const environments = ['DEV', 'SIT', 'UAT'] as const

type BranchSettings = Omit<BoardSettings, 'environments'>

const defaults: BranchSettings = {
  baseBranch: 'main',
  ticketBranchPattern: 'ticket/*',
  ticketKeyPattern: '([A-Z][A-Z0-9]*-[0-9]+)',
  scanIntervalSeconds: 300,
  debounceSeconds: 10,
  debounceMaxSeconds: 60,
}

const intervals = [
  ['scanIntervalSeconds', '分支巡檢間隔（秒）'],
  ['debounceSeconds', '異動收集間隔（秒）'],
  ['debounceMaxSeconds', '最長收集時間（秒）'],
] as const

function field(data: FormData, name: string) {
  return String(data.get(name) ?? '').trim()
}

function settingsFrom(data: FormData) {
  return {
    baseBranch: field(data, 'baseBranch'),
    ticketBranchPatterns: readBranchPatterns(data),
    ticketKeyPattern: field(data, 'ticketKeyPattern'),
    scanIntervalSeconds: Number(field(data, 'scanIntervalSeconds')),
    debounceSeconds: Number(field(data, 'debounceSeconds')),
    debounceMaxSeconds: Number(field(data, 'debounceMaxSeconds')),
  }
}

function SettingsFields({ settings = defaults, disabled, aside }: { settings?: BranchSettings; disabled?: boolean; aside?: ReactNode }) {
  return <fieldset disabled={disabled}>
      <legend><span className="settings-field-heading"><Clock3 size={16} aria-hidden="true" focusable="false" />工單分支與排程</span>{aside}</legend>
      <div className="field-grid">
        <label>基底分支<input name="baseBranch" required defaultValue={settings.baseBranch} /></label>
        <label>工單編號擷取規則<input name="ticketKeyPattern" required
          defaultValue={settings.ticketKeyPattern} /></label>
        <BranchPatternFields patterns={settings.ticketBranchPatterns ?? [settings.ticketBranchPattern]} />
        {intervals.map(([key, label]) => <label key={key}>{label}
          <input name={key} type="number" min={1} max={2147483647} step={1} required defaultValue={settings[key]} />
        </label>)}
      </div>
    </fieldset>
}

export function ConnectBoardForm({ selection, onBack }: {
  selection?: { project: GitLabProject; revision: number }
  onBack?: () => void
}) {
  const { workspace } = useWorkspace()
  const navigate = useNavigate()
  const client = useQueryClient()
  const [skipTemplate, setSkipTemplate] = useState(false)
  const heading = useRef<HTMLHeadingElement>(null)
  const selectedProjectId = selection?.project.id
  useEffect(() => {
    if (selectedProjectId) heading.current?.focus()
  }, [selectedProjectId])
  const templates = useQuery({ ...queries.templates(workspace.id), enabled: Boolean(workspace.canManageDeploymentTemplates) })
  const defaultTemplate = templates.data?.templates.find(({ templateId }) => templateId === templates.data.defaultTemplateId)
  const showSettings = skipTemplate || !workspace.canManageDeploymentTemplates || (templates.isSuccess && !defaultTemplate)
  const waitingForTemplate = Boolean(selection && workspace.canManageDeploymentTemplates && !skipTemplate && !templates.isSuccess)
  const connect = useMutation({
    mutationFn: (data: FormData) => {
      const source = selection ? {
        workspaceGitLab: { projectId: selection.project.id, revision: selection.revision },
      } : {
        gitlab: {
          baseUrl: field(data, 'baseUrl'),
          projectId: field(data, 'projectId'),
          projectPath: field(data, 'projectPath'),
          credentialRef: field(data, 'credentialRef'),
          webhookSecretRef: field(data, 'webhookSecretRef') || undefined,
        },
      }
      const mapping = showSettings ? readEnvironments(data) : undefined
      const input: ConnectBoard = {
        ...source,
        name: field(data, 'name'),
        settings: mapping ? { ...settingsFrom(data), environments: mapping.environments } : undefined,
        topology: mapping?.topology,
        skipWorkspaceTemplate: skipTemplate || undefined,
      }
      return api.connectBoard(workspace.id, input)
    },
    onSuccess: (board) => {
      if (board.workspaceId !== workspace.id) throw new Error('API 回應的看板與目前工作區不符。')
      const queryKey = queries.boards(workspace.id).queryKey
      client.setQueryData<BoardSummary[]>(queryKey, (current) => [
        ...(current ?? []).filter(({ id }) => id !== board.id), board,
      ])
      navigate(boardUrl(workspace.id, board.id))
      void client.invalidateQueries({ queryKey })
      void client.invalidateQueries({ queryKey: ['workspace-gitlab-projects', workspace.id] })
    },
  })

  return <form method="post" className="surface form settings-form" aria-labelledby={selection ? 'gitlab-selected' : 'connect-title'}
    onSubmit={(event) => {
      event.preventDefault()
      if (!connect.isPending && !waitingForTemplate) connect.mutate(new FormData(event.currentTarget))
    }}>
      {selection ? <div className="section-stack gitlab-selection">
        <div className="section-heading">
          <h2 id="gitlab-selected" ref={heading} tabIndex={-1}>建立看板</h2>
          <button type="button" className="button" disabled={connect.isPending} onClick={onBack}>更換專案</button>
        </div>
        <p className="muted settings-field-heading"><BookOpen size={16} aria-hidden="true" focusable="false" />{selection.project.path}</p>
        <label>看板名稱<input name="name" required maxLength={200} defaultValue={selection.project.name || selection.project.path} /></label>
      </div> : <fieldset disabled={connect.isPending}>
        <legend><span className="settings-field-heading"><BookOpen size={16} aria-hidden="true" focusable="false" />專案連線</span></legend>
        <div className="field-grid">
          <label>看板名稱<input name="name" required /></label>
          <label>GitLab 實例<input name="baseUrl" type="url" required placeholder="https://gitlab.example.com" /></label>
          <label>GitLab Project ID<input name="projectId" required inputMode="numeric" pattern="[1-9][0-9]*" /></label>
          <label>GitLab 專案路徑<input name="projectPath" placeholder="team/payments-api" /></label>
          <label>憑證參照<input name="credentialRef" required autoComplete="off" pattern="env:[A-Za-z_][A-Za-z0-9_]*"
            aria-describedby="credential-hint" /></label>
          <label>Webhook 驗證參照<input name="webhookSecretRef" autoComplete="off" pattern="env:[A-Za-z_][A-Za-z0-9_]*"
            aria-describedby="credential-hint" /></label>
        </div>
        <p id="credential-hint" className="muted">使用伺服器已配置的 <code>env:名稱</code> 參照。</p>
      </fieldset>}
      {workspace.canManageDeploymentTemplates ? <fieldset disabled={connect.isPending}>
        <legend><span className="settings-field-heading"><Layers size={16} aria-hidden="true" focusable="false" />部署設定來源</span></legend>
        <label>接入預設<select name="deploymentDefaults" value={skipTemplate ? 'custom' : 'workspace'}
          onChange={(event) => setSkipTemplate(event.target.value === 'custom')}>
          <option value="workspace">{defaultTemplate ? `工作區樣板 · ${defaultTemplate.name}` : '工作區預設'}</option>
          <option value="custom">自訂接入設定</option>
        </select></label>
        {defaultTemplate && !skipTemplate ? <p className="muted">接入時使用樣板的最新版。建立後可個別調整此服務。</p> : null}
        {templates.isPending ? <Loading label="讀取接入預設…" /> : null}
        {templates.isError ? <LoadError error={templates.error} retry={() => void templates.refetch()} /> : null}
      </fieldset> : null}
      <div className={showSettings ? 'form' : undefined} hidden={!showSettings}>
        <SettingsFields settings={selection ? { ...defaults, baseBranch: selection.project.defaultBranch || defaults.baseBranch } : defaults}
          disabled={connect.isPending || !showSettings} />
        <EnvironmentMappingFields disabled={connect.isPending || !showSettings} />
      </div>
      {connect.error ? <Notice tone="danger">{connect.error.message}</Notice> : null}
      <div className="form-actions"><button className="button primary" disabled={connect.isPending || waitingForTemplate}>
        {connect.isPending ? '接入中…' : '接入並建立看板'}
      </button></div>
    </form>
}

export function BoardSettingsPage() {
  const board = useBoardSummary()
  const client = useQueryClient()
  const boardKey = queries.board(board.workspaceId, board.id).queryKey
  const settingsKey = queries.settings(board.workspaceId, board.id)
  const config = useQuery(settingsKey)
  const topology = useQuery(queries.lines(board.workspaceId, board.id))
  const save = useMutation({
    mutationFn: (settings: ReturnType<typeof settingsFrom>) => api.updateBoardSettings(board.id, settings),
    onSuccess: (updated) => {
      client.setQueryData(settingsKey.queryKey, updated)
      void client.invalidateQueries({ queryKey: boardKey, exact: true })
    },
  })
  const reconcile = useMutation({
    mutationFn: (env: Environment) => api.reconcile(board.id, env),
    onSuccess: () => client.invalidateQueries({ queryKey: boardKey, exact: true }),
  })
  const reextract = useMutation({
    mutationFn: (dryRun: boolean) => api.reextractTicketKeys(board.id, dryRun),
    onSuccess: result => {
      if (!result.dryRun) return refreshTickets(client, board.workspaceId)
    },
  })
  const busy = save.isPending || reconcile.isPending || reextract.isPending
  const reconcileDisabled = busy || config.isPending || isUnavailable(config.error)
  const settings = config.data
  const targets = topology.data?.targets ?? []
  const defaultStages = topology.data?.lines.find(({ id }) => id === 'default')?.stages ?? []
  const reconcileEnvironments = environments.filter((env) => {
    if (!settings) return false
    if (!topology.data) return isUnavailable(topology.error)
    const stage = defaultStages.find(({ id, kind }) => id === env.toLowerCase() && kind === 'deploy')
    return targets.some((target) => target.id === stage?.targetId && target.environment === settings.environments[env])
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!busy && !config.isError && settings) {
      reextract.reset()
      save.mutate(settingsFrom(new FormData(event.currentTarget)))
    }
  }

  return <section className="page-stack" aria-labelledby="settings-title">
    <h2 className="visually-hidden" id="settings-title">接入設定</h2>
    {config.isPending ? <Loading label="讀取接入設定…" /> : null}
    {config.isError ? <LoadError error={config.error} retry={() => void config.refetch()} /> : null}
    <div>
    <div className="ds-group">
    {settings && !config.isError ? <form className="surface form settings-form" onSubmit={submit}>
      <SettingsFields settings={settings} disabled={busy} aside={<code>{board.repository.path || board.repository.projectId}</code>} />
      {save.error ? <Notice tone="danger">{save.error.message}</Notice> : null}
      {save.isSuccess ? <div role="status"><Notice tone="success">已儲存接入設定。</Notice></div> : null}
      <div className="form-actions"><button className="button primary" disabled={busy}>
        {save.isPending ? '儲存中…' : '儲存設定'}
      </button></div>
    </form> : null}
    {settings && !config.isError ? <details className="fold">
      <summary><h3>回溯重算既有卡片單號</h3></summary>
      <p>依已儲存的規則 <code>{settings.ticketKeyPattern}</code> 重新擷取活動卡片單號，不影響封存快照。</p>
      <div><button className="button" disabled={busy} onClick={() => reextract.mutate(true)}>預覽重算結果</button></div>
      {reextract.error ? <Notice tone="danger">{reextract.error.message}</Notice> : null}
      {reextract.data?.dryRun ? <>
        <p role="status">預計變更 {reextract.data.changedCount} 張卡片</p>
        {reextract.data.changedCount > 0 ? <>
          <ul>{reextract.data.changes.map(change => <li key={change.cardId}>
            <code>{change.branchRef}</code> · {change.oldTicketKey || '待辨識'} → {change.newTicketKey || '待辨識'}
          </li>)}</ul>
          <div className="button-row">
            <button className="button" disabled={busy} onClick={() => reextract.reset()}>取消</button>
            <button className="button primary" disabled={busy} onClick={() => reextract.mutate(false)}>確認執行重算</button>
          </div>
        </> : null}
      </> : reextract.data ? <p role="status">已重算並變更 {reextract.data.changedCount} 張卡片。</p> : null}
    </details> : null}
    </div>
    <div className="ds-group">
    {settings && !config.isError ? <section className="surface settings-form section-stack" aria-labelledby="webhook-heading">
      <h3 id="webhook-heading" className="settings-field-heading"><Link2 size={16} aria-hidden="true" focusable="false" />GitLab 連線與入站 Webhook</h3>
      <dl className="facts">
        <div><dt>GitLab 實例</dt><dd>{settings.connection.baseUrl}</dd></div>
        <div><dt>GitLab Project ID</dt><dd><code>{board.repository.projectId}</code></dd></div>
        <div><dt>Webhook 路徑</dt><dd><WebhookPath path={`${import.meta.env.BASE_URL}api/v1/hooks/gitlab/${settings.connection.id}`} /></dd></div>
      </dl>
    </section> : null}
    </div>
    <div className="ds-group"><BoardGovernanceSettings /></div>
    <div className="ds-group">
    <section className="surface settings-form section-stack" aria-labelledby="environment-heading">
      <div className="section-heading">
        <h3 id="environment-heading" className="settings-field-heading"><Layers size={16} aria-hidden="true" focusable="false" />GitLab 環境映射</h3>
        <Link className="button" to={`${boardUrl(board.workspaceId, board.id)}/lines/settings?section=targets`}>
          <Settings2 size={16} aria-hidden="true" focusable="false" />編輯部署目標
        </Link>
      </div>
      {topology.isPending ? <Loading label="讀取部署目標…" /> : null}
      {topology.isError && !isUnavailable(topology.error) ? <LoadError error={topology.error} retry={() => void topology.refetch()} /> : null}
      {targets.length ? <dl className="facts environment-facts">
        {targets.map((target) => <div key={target.id}><dt>{target.name}</dt><dd><code>{target.environment}</code></dd></div>)}
      </dl> : topology.isSuccess ? <p className="muted">尚未設定 GitLab 環境。</p> : null}
    </section>
    {reconcileEnvironments.length ? <details className="fold">
      <summary><h3>核對環境部署</h3></summary>
      <p className="muted">請求 Husky 以 GitLab 部署紀錄和產物證據核對目標環境。</p>
      <div className="button-row">
        {reconcileEnvironments.map((env) => <button className="button" type="button" disabled={reconcileDisabled}
          key={env} onClick={() => reconcile.mutate(env)}>
          <RotateCw size={16} aria-hidden="true" />
          {reconcile.isPending && reconcile.variables === env ? `正在要求核對 ${env}…` : `核對 ${env}`}
        </button>)}
      </div>
      {reconcile.error ? <Notice tone="danger">{reconcile.error.message}</Notice> : null}
      {reconcile.isSuccess ? <div role="status"><Notice tone="success">
        已送出 {reconcile.variables} 核對要求。可在看板追蹤環境狀態。
      </Notice></div> : null}
    </details> : null}
    </div>
    </div>
  </section>
}

function WebhookPath({ path }: { path: string }) {
  const [message, setMessage] = useState('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(path)
      setMessage('已複製路徑')
    } catch {
      setMessage('無法存取剪貼簿，請手動複製路徑。')
    }
  }
  return <div className="button-row">
    <code>{path}</code>
    <button className="button" type="button" onClick={copy}>複製 Webhook 路徑</button>
    <span role="status">{message}</span>
  </div>
}
