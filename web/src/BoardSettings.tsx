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
import { live, localError, t } from './i18n'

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
  ['scanIntervalSeconds', () => t('settings.branchScanIntervalSeconds')],
  ['debounceSeconds', () => t('settings.changeCollectionIntervalSeconds')],
  ['debounceMaxSeconds', () => t('settings.maximumCollectionTimeSeconds')],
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
      <legend><span className="settings-field-heading"><Clock3 size={16} aria-hidden="true" focusable="false" />{t('settings.ticketBranchesAndSchedule')}</span>{aside}</legend>
      <div className="field-grid">
        <label>{t('common.baseBranch')}<input name="baseBranch" required defaultValue={settings.baseBranch} /></label>
        <label>{t('settings.ticketNumberPattern')}<input name="ticketKeyPattern" required
          defaultValue={settings.ticketKeyPattern} /></label>
        <BranchPatternFields patterns={settings.ticketBranchPatterns ?? [settings.ticketBranchPattern]} />
        {intervals.map(([key, label]) => <label key={key}>{label()}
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
      if (board.workspaceId !== workspace.id) throw localError(() => t('settings.boardReturnedByApiDoesnt'))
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
          <h2 id="gitlab-selected" ref={heading} tabIndex={-1}>{t('settings.createBoard')}</h2>
          <button type="button" className="button" disabled={connect.isPending} onClick={onBack}>{t('settings.changeProject')}</button>
        </div>
        <p className="muted settings-field-heading"><BookOpen size={16} aria-hidden="true" focusable="false" />{selection.project.path}</p>
        <label>{t('settings.boardName')}<input name="name" required maxLength={200} defaultValue={selection.project.name || selection.project.path} /></label>
      </div> : <fieldset disabled={connect.isPending}>
        <legend><span className="settings-field-heading"><BookOpen size={16} aria-hidden="true" focusable="false" />{t('settings.projectConnection')}</span></legend>
        <div className="field-grid">
          <label>{t('settings.boardName')}<input name="name" required /></label>
          <label>{t('settings.gitlabInstance')}<input name="baseUrl" type="url" required placeholder="https://gitlab.example.com" /></label>
          <label>GitLab Project ID<input name="projectId" required inputMode="numeric" pattern="[1-9][0-9]*" /></label>
          <label>{t('settings.gitlabProjectPath')}<input name="projectPath" placeholder="team/payments-api" /></label>
          <label>{t('settings.credentialReference')}<input name="credentialRef" required autoComplete="off" pattern="env:[A-Za-z_][A-Za-z0-9_]*"
            aria-describedby="credential-hint" /></label>
          <label>{t('settings.webhookVerificationReference')}<input name="webhookSecretRef" autoComplete="off" pattern="env:[A-Za-z_][A-Za-z0-9_]*"
            aria-describedby="credential-hint" /></label>
        </div>
        <p id="credential-hint" className="muted">{t('settings.use')}<code>{t('settings.envName')}</code>{t('settings.referenceConfiguredOnServer')}</p>
      </fieldset>}
      {workspace.canManageDeploymentTemplates ? <fieldset disabled={connect.isPending}>
        <legend><span className="settings-field-heading"><Layers size={16} aria-hidden="true" focusable="false" />{t('settings.deploymentSettingsSource')}</span></legend>
        <label>{t('settings.connectionDefault')}<select name="deploymentDefaults" value={skipTemplate ? 'custom' : 'workspace'}
          onChange={(event) => setSkipTemplate(event.target.value === 'custom')}>
          <option value="workspace">{defaultTemplate ? t('settings.workspaceTemplate', { name: defaultTemplate.name }) : t('settings.workspaceDefault')}</option>
          <option value="custom">{t('settings.customConnectionSettings')}</option>
        </select></label>
        {defaultTemplate && !skipTemplate ? <p className="muted">{t('settings.latestVersionOfTemplateIs')}</p> : null}
        {templates.isPending ? <Loading label={t('settings.loadingConnectionDefaults')} /> : null}
        {templates.isError ? <LoadError error={templates.error} retry={() => void templates.refetch()} /> : null}
      </fieldset> : null}
      <div className={showSettings ? 'form' : undefined} hidden={!showSettings}>
        <SettingsFields settings={selection ? { ...defaults, baseBranch: selection.project.defaultBranch || defaults.baseBranch } : defaults}
          disabled={connect.isPending || !showSettings} />
        <EnvironmentMappingFields disabled={connect.isPending || !showSettings} />
      </div>
      {connect.error ? <Notice tone="danger">{connect.error.message}</Notice> : null}
      <div className="form-actions"><button className="button primary" disabled={connect.isPending || waitingForTemplate}>
        {connect.isPending ? t('settings.connecting') : t('settings.connectAndCreateBoard')}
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
    <h2 className="visually-hidden" id="settings-title">{t('settings.connectionSettings')}</h2>
    {config.isPending ? <Loading label={t('settings.loadingConnectionSettings')} /> : null}
    {config.isError ? <LoadError error={config.error} retry={() => void config.refetch()} /> : null}
    <div>
    <div className="ds-group">
    {settings && !config.isError ? <form className="surface form settings-form" onSubmit={submit}>
      <SettingsFields settings={settings} disabled={busy} aside={<code>{board.repository.path || board.repository.projectId}</code>} />
      {save.error ? <Notice tone="danger">{save.error.message}</Notice> : null}
      {save.isSuccess ? <div role="status"><Notice tone="success">{t('settings.connectionSettingsSaved')}</Notice></div> : null}
      <div className="form-actions"><button className="button primary" disabled={busy}>
        {save.isPending ? t('common.saving') : t('settings.saveSettings')}
      </button></div>
    </form> : null}
    {settings && !config.isError ? <details className="fold">
      <summary><h3>{t('settings.recalculateTicketNumbersOnExisting')}</h3></summary>
      <p>{t('settings.usesSavedRule')}<code>{settings.ticketKeyPattern}</code>{t('settings.toExtractTicketNumbersFrom')}</p>
      <div><button className="button" disabled={busy} onClick={() => reextract.mutate(true)}>{t('settings.previewChanges')}</button></div>
      {reextract.error ? <Notice tone="danger">{reextract.error.message}</Notice> : null}
      {reextract.data?.dryRun ? <>
        <p role="status">{t('settings.cardCountWillChange', { count: reextract.data.changedCount })}</p>
        {reextract.data.changedCount > 0 ? <>
          <ul>{reextract.data.changes.map(change => <li key={change.cardId}>
            <code>{change.branchRef}</code> · {change.oldTicketKey || t('common.unidentified')} → {change.newTicketKey || t('common.unidentified')}
          </li>)}</ul>
          <div className="button-row">
            <button className="button" disabled={busy} onClick={() => reextract.reset()}>{t('common.cancel')}</button>
            <button className="button primary" disabled={busy} onClick={() => reextract.mutate(false)}>{t('settings.confirmRecalculation')}</button>
          </div>
        </> : null}
      </> : reextract.data ? <p role="status">{t('settings.recalculatedAndChangedCardCount', { count: reextract.data.changedCount })}</p> : null}
    </details> : null}
    </div>
    <div className="ds-group">
    {settings && !config.isError ? <section className="surface settings-form section-stack" aria-labelledby="webhook-heading">
      <h3 id="webhook-heading" className="settings-field-heading"><Link2 size={16} aria-hidden="true" focusable="false" />{t('settings.gitlabConnectionAndInboundWebhook')}</h3>
      <dl className="facts">
        <div><dt>{t('settings.gitlabInstance')}</dt><dd>{settings.connection.baseUrl}</dd></div>
        <div><dt>GitLab Project ID</dt><dd><code>{board.repository.projectId}</code></dd></div>
        <div><dt>{t('settings.webhookPath')}</dt><dd><WebhookPath path={`${import.meta.env.BASE_URL}api/v1/hooks/gitlab/${settings.connection.id}`} /></dd></div>
      </dl>
    </section> : null}
    </div>
    <div className="ds-group"><BoardGovernanceSettings /></div>
    <div className="ds-group">
    <section className="surface settings-form section-stack" aria-labelledby="environment-heading">
      <div className="section-heading">
        <h3 id="environment-heading" className="settings-field-heading"><Layers size={16} aria-hidden="true" focusable="false" />{t('settings.gitlabEnvironmentMapping')}</h3>
        <Link className="button" to={`${boardUrl(board.workspaceId, board.id)}/lines/settings?section=targets`}>
          <Settings2 size={16} aria-hidden="true" focusable="false" />{t('settings.editDeploymentTargets')}
        </Link>
      </div>
      {topology.isPending ? <Loading label={t('common.loadingDeploymentTargets')} /> : null}
      {topology.isError && !isUnavailable(topology.error) ? <LoadError error={topology.error} retry={() => void topology.refetch()} /> : null}
      {targets.length ? <dl className="facts environment-facts">
        {targets.map((target) => <div key={target.id}><dt>{target.name}</dt><dd><code>{target.environment}</code></dd></div>)}
      </dl> : topology.isSuccess ? <p className="muted">{t('settings.noGitlabEnvironmentsAreSet')}</p> : null}
    </section>
    {reconcileEnvironments.length ? <details className="fold">
      <summary><h3>{t('settings.verifyEnvironmentDeployments')}</h3></summary>
      <p className="muted">{t('settings.askHuskyToVerifyEnvironment')}</p>
      <div className="button-row">
        {reconcileEnvironments.map((env) => <button className="button" type="button" disabled={reconcileDisabled}
          key={env} onClick={() => reconcile.mutate(env)}>
          <RotateCw size={16} aria-hidden="true" />
          {reconcile.isPending && reconcile.variables === env ? t('settings.requestingVerification', { env }) : t('settings.verify', { env })}
        </button>)}
      </div>
      {reconcile.error ? <Notice tone="danger">{reconcile.error.message}</Notice> : null}
      {reconcile.isSuccess ? <div role="status"><Notice tone="success">
        {t('settings.verificationRequestedTrackEnvironmentStatus', { variables: reconcile.variables })}
      </Notice></div> : null}
    </details> : null}
    </div>
    </div>
  </section>
}

function WebhookPath({ path }: { path: string }) {
  const [message, setMessage] = useState<ReactNode>()
  async function copy() {
    try {
      await navigator.clipboard.writeText(path)
      setMessage(live(() => t('settings.pathCopied')))
    } catch {
      setMessage(live(() => t('settings.clipboardIsUnavailableCopyPath')))
    }
  }
  return <div className="button-row">
    <code>{path}</code>
    <button className="button" type="button" onClick={copy}>{t('settings.copyWebhookPath')}</button>
    <span role="status">{message}</span>
  </div>
}
