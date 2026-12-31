import { queryOptions, useMutation, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { shortName } from './displayText'
import { ArrowLeft, ArrowRight, Search, Settings } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { ApiError, api } from './api'
import { queries, refreshTickets } from './queries'
import { ConnectBoardForm } from './BoardSettings'
import type { GitLabProject, WorkspaceGitLab } from './contracts'
import { boardUrl, useWorkspace, workspaceUrl } from './routes'
import { Empty, LoadError, Loading, Notice } from './ui'
import './workspace-gitlab.css'
import { localError, t } from './i18n'

const gitLabQuery = (workspaceId: string) => queryOptions({
  queryKey: ['workspace-gitlab', workspaceId],
  queryFn: ({ signal }) => api.workspaceGitLab(workspaceId, signal),
})

function settingsChanged(error: unknown) {
  return error instanceof ApiError && error.code === 'workspace_gitlab_changed'
}

export function WorkspaceGitLabPage() {
  const { workspace } = useWorkspace()
  const query = useQuery({ ...gitLabQuery(workspace.id), enabled: workspace.canManageGitLab === true })
  if (!workspace.canManageGitLab) return <Empty title={t('settings.youDontHavePermissionTo')} />
  return <section className="page-stack" aria-labelledby="workspace-gitlab-title">
    <h1 className="visually-hidden" id="workspace-gitlab-title">{t('settings.gitlabSettings')}</h1>
    {query.isPending ? <Loading label={t('settings.loadingGitlabSettings')} /> : null}
    {query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} /> : null}
    {query.data && !query.isError ? <GitLabSettingsForm key={query.data.revision} config={query.data} /> : null}
    <TicketTemplate key={workspace.id} workspaceId={workspace.id} />
  </section>
}

function GitLabSettingsForm({ config }: { config: WorkspaceGitLab }) {
  const { workspace } = useWorkspace()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [baseUrl, setBaseUrl] = useState(config.baseUrl)
  const [group, setGroup] = useState(config.groupIdentifier)
  const [skipTLSVerify, setSkipTLSVerify] = useState(config.skipTlsVerify === true)
  const [authentication, setAuthentication] = useState(config.authentication)
  const [error, setError] = useState<Error>()
  const [saving, setSaving] = useState(false)
  const request = useRef<AbortController>(null)
  useEffect(() => () => request.current?.abort(), [])
  const keepsToken = config.authentication === 'token' && config.baseUrl === baseUrl.trim()

  function changeBaseUrl(value: string) {
    if (value.trim() !== baseUrl.trim()) setSkipTLSVerify(false)
    setBaseUrl(value)
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (request.current) return
    const form = new FormData(event.currentTarget)
    const controller = new AbortController()
    request.current = controller
    setSaving(true)
    setError(undefined)
    try {
      const updated = await api.saveWorkspaceGitLab(workspace.id, {
        baseUrl: baseUrl.trim(), groupIdentifier: group.trim(),
        includeSubgroups: form.has('includeSubgroups'), authentication,
        skipTlsVerify: form.has('skipTlsVerify'),
        credentialRef: String(form.get('credentialRef') ?? '').trim(),
        webhookSecretRef: String(form.get('webhookSecretRef') ?? '').trim(),
        accessToken: String(form.get('accessToken') ?? '').trim() || undefined,
        expectedRevision: config.revision,
      }, controller.signal)
      if (controller.signal.aborted) return
      client.setQueryData(gitLabQuery(workspace.id).queryKey, updated)
      navigate(`${workspaceUrl(workspace.id)}/boards/new`)
    } catch (failure) {
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure : localError(() => t('settings.gitlabSettingsCouldntBeSaved')))
    } finally {
      request.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  return <form method="post" className="surface form settings-form gitlab-settings" aria-labelledby="workspace-gitlab-title" onSubmit={save}>
    <fieldset disabled={saving}>
      <legend>{t('settings.instanceAndProjectScope')}</legend>
      <div className="field-grid">
        <label>{t('settings.gitlabInstanceUrl')}<input name="baseUrl" type="url" value={baseUrl} onChange={(event) => changeBaseUrl(event.target.value)}
          required placeholder="https://gitlab.example.com" spellCheck={false} /></label>
        <label>{t('settings.gitlabGroupOptional')}<input name="groupIdentifier" value={group} onChange={(event) => setGroup(event.target.value)}
          maxLength={1024} placeholder="team/platform" spellCheck={false} aria-describedby="gitlab-group-hint" /></label>
      <label className="gitlab-checkbox"><input type="checkbox" name="includeSubgroups" disabled={!group.trim()}
        defaultChecked={config.includeSubgroups} />{t('settings.includeProjectsInSubgroups')}</label>
      <label className="gitlab-checkbox">
        <input type="checkbox" name="skipTlsVerify" checked={skipTLSVerify} onChange={(event) => setSkipTLSVerify(event.target.checked)}
          disabled={!/^https:\/\//i.test(baseUrl.trim())} aria-describedby="gitlab-tls-hint" />
        {t('settings.skipTlsCertificateVerification')}
      </label>
      </div>
      <p className="muted" id="gitlab-group-hint">{t('settings.enterGroupIdOrFull')}</p>
      <p className="muted" id="gitlab-tls-hint">{t('settings.skipsVerificationOfServerCertificate')}</p>
    </fieldset>
    <fieldset disabled={saving}>
      <legend>{t('settings.authentication')}</legend>
      <div className="field-grid">
        <label>{t('settings.method')}<select name="authentication" value={authentication}
          onChange={(event) => setAuthentication(event.target.value as WorkspaceGitLab['authentication'])}>
          <option value="none">{t('settings.nonePublicProjectsOnly')}</option>
          <option value="token">GitLab Access Token</option>
          <option value="environment">{t('settings.serverTokenReference')}</option>
        </select></label>
        {authentication === 'token' ? <label>GitLab Access Token
          <input name="accessToken" type="password" autoComplete="new-password" maxLength={4096}
            required={!keepsToken} placeholder={keepsToken ? t('settings.set') : undefined} aria-describedby="gitlab-token-hint" />
        </label> : null}
        {authentication === 'environment' ? <label>{t('settings.tokenReference')}<input name="credentialRef" required
          defaultValue={config.credentialRef} placeholder="env:GITLAB_ACCESS_TOKEN" pattern="env:[A-Za-z_][A-Za-z0-9_]*"
          spellCheck={false} /></label> : null}
        <label>{t('settings.webhookVerificationReferenceOptional')}<input name="webhookSecretRef" defaultValue={config.webhookSecretRef}
          placeholder="env:GITLAB_WEBHOOK_SECRET" pattern="env:[A-Za-z_][A-Za-z0-9_]*" spellCheck={false} /></label>
      </div>
      {authentication === 'token' ? <p className="muted" id="gitlab-token-hint">
        {t('settings.listingProjectsRequires', { detail: keepsToken ? t('settings.leaveBlankToKeepCurrent') : t('settings.youCanUsePersonalGroup') })}<code>read_api</code>{t('settings.or')}<code>api</code>{t('settings.scope')}
      </p> : null}
      {config.revision > 0 ? <p className="muted">{t('settings.changingCredentialsForSameInstance')}</p> : null}
    </fieldset>
    {error ? <Notice tone="danger">
      <p>{error.message}</p>
      {settingsChanged(error) ? <button className="button" type="button"
        onClick={() => void client.invalidateQueries({ queryKey: gitLabQuery(workspace.id).queryKey })}>{t('settings.reloadSettings')}</button> : null}
    </Notice> : null}
    <div className="form-actions">
      <button className="button primary" type="submit" disabled={saving}>{saving ? t('common.saving') : t('settings.saveAndViewProjects')}</button>
    </div>
  </form>
}

export function ConnectBoardPage() {
  const { workspace } = useWorkspace()
  const [params] = useSearchParams()
  const base = workspaceUrl(workspace.id)
  const manual = params.get('mode') === 'manual' || workspace.canManageGitLab === undefined
  return <section className="page-stack" aria-labelledby="connect-title">
    <Link className="inline-link back-link" to={base}><ArrowLeft size={16} aria-hidden="true" />{t('settings.serviceBoards')}</Link>
    <header className="ds-head">
      <h1 className="ds-title" id="connect-title">{t('settings.connectGitlabService')}</h1>
      <p className="ds-lead">{t('settings.selectGitlabProjectToCreate', { name: workspace.name })}</p>
    </header>
    {workspace.canManageGitLab === false ? <Empty title={t('settings.youDontHavePermissionToConnect')} /> : manual ? <>
      {workspace.canManageGitLab ? <Link className="inline-link" to={`${base}/boards/new`}>{t('settings.connectFromGitlabProjectList')}</Link> : null}
      <ConnectBoardForm />
    </> : <WorkspaceProjects />}
  </section>
}

function WorkspaceProjects() {
  const { workspace } = useWorkspace()
  const query = useQuery(gitLabQuery(workspace.id))
  const base = workspaceUrl(workspace.id)
  if (query.isPending) return <Loading label={t('settings.loadingGitlabSettings')} />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  if (query.data.revision === 0) return <Empty title={t('settings.setUpWorkspacesGitlabConnection')}>
    <div className="button-row gitlab-empty-actions">
      <Link className="button primary" to={`${base}/gitlab`}>{t('settings.setUpGitlab')}</Link>
      <Link className="button" to="?mode=manual">{t('settings.connectManually')}</Link>
    </div>
  </Empty>
  return <GitLabProjectPicker key={query.data.revision} config={query.data} reload={() => void query.refetch()} />
}

function GitLabProjectPicker({ config, reload }: { config: WorkspaceGitLab; reload: () => void }) {
  const { workspace } = useWorkspace()
  const [search, setSearch] = useState('')
  const [project, setProject] = useState<GitLabProject>()
  const heading = useRef<HTMLHeadingElement>(null)
  const base = workspaceUrl(workspace.id)
  const query = useInfiniteQuery({
    queryKey: ['workspace-gitlab-projects', workspace.id, config.revision, search],
    queryFn: ({ pageParam, signal }) => api.workspaceGitLabProjects(workspace.id, config.revision, search, pageParam, signal),
    initialPageParam: '',
    getNextPageParam: (page) => page.nextCursor,
    retry: false,
  })
  const items = query.data?.pages.flatMap((page) => page.items) ?? []
  const selection = project ? { project, revision: config.revision } : undefined
  return <>
    <section className="surface settings-form section-stack gitlab-project-picker" aria-labelledby="gitlab-projects-title" hidden={Boolean(project)}>
      <div className="section-heading">
        <div className="gitlab-source">
          <h2 id="gitlab-projects-title" ref={heading} tabIndex={-1}>{t('settings.gitlabProjects')}</h2>
          <p className="muted">{config.baseUrl} · {config.groupIdentifier || t('settings.entireInstance')}
            {config.includeSubgroups ? t('settings.includingSubgroups') : ''}</p>
        </div>
        <Link className="button" to={`${base}/gitlab`}><Settings size={16} aria-hidden="true" />{t('settings.editGitlabSettings')}</Link>
      </div>
      <search>
        <form className="search-form gitlab-search" method="get" onSubmit={(event) => {
          event.preventDefault()
          setSearch(String(new FormData(event.currentTarget).get('search') ?? '').trim())
        }}>
          <label>{t('settings.searchProjects')}<input type="search" name="search" maxLength={128} placeholder={t('settings.enterPartOfProjectName')} /></label>
          <button className="button" type="submit"><Search size={16} aria-hidden="true" />{t('settings.search')}</button>
        </form>
      </search>
      <div role="status">
        {query.isPending ? <Loading label={t('settings.loadingGitlabProjects')} /> : null}
        {query.isSuccess && items.length === 0 ? <p className="muted">
          {search ? t('settings.noProjectsMatchYourSearch') : t('settings.noAccessibleProjectsInCurrent')}
        </p> : null}
        {query.isSuccess && items.length > 0 ? <p className="muted">{t('settings.projectCountLoaded', { count: items.length })}</p> : null}
      </div>
      {items.length > 0 ? <ul className="gitlab-projects">
        {items.map((item) => <li key={item.id}>
          <div className="gitlab-project-name">
            <strong title={item.name || item.path}>{shortName(item.name || item.path)}</strong>
            <span className="muted" title={item.path}>{shortName(item.path)}</span>
          </div>
          {item.boardId ? <Link className="button" to={boardUrl(workspace.id, item.boardId)}>{t('settings.openBoard')}</Link>
            : item.registered ? <span className="muted">{t('settings.connectedToAnotherWorkspace')}</span>
              : item.archived ? <span className="muted">{t('common.archived')}</span>
                : <button className="button" type="button" aria-label={t('settings.select', { path: item.path })} onClick={() => setProject(item)}>{t('settings.select2')}<ArrowRight size={15} aria-hidden="true" /></button>}
        </li>)}
      </ul> : null}
      {query.error ? <LoadError error={query.error} retry={settingsChanged(query.error) ? reload
        : query.isFetchNextPageError ? () => void query.fetchNextPage() : () => void query.refetch()} /> : null}
      <div className="gitlab-project-actions">
        <Link className="inline-link" to="?mode=manual">{t('settings.connectManually')}</Link>
        {query.hasNextPage && !query.isFetchNextPageError ? <button className="button" type="button" disabled={query.isFetching}
          onClick={() => void query.fetchNextPage()}>{query.isFetchingNextPage ? t('common.loading2') : t('common.loadMore')}</button> : null}
      </div>
    </section>
    {selection ? <ConnectBoardForm selection={selection} onBack={() => {
      setProject(undefined)
      requestAnimationFrame(() => heading.current?.focus())
      reload()
    }} /> : null}
  </>
}

function TicketTemplate({ workspaceId }: { workspaceId: string }) {
  const client = useQueryClient()
  const options = queries.workspaceSettings(workspaceId)
  const settings = useQuery(options)
  const [draft, setDraft] = useState<string>()
  const value = draft ?? settings.data?.ticketUrlTemplate ?? ''
  const url = URL.canParse(value) ? new URL(value) : null
  const valid = !value || (/^https?:\/\//.test(value) && value.includes('{ticketKey}') && url && !url.username && !url.password)
  const save = useMutation({
    mutationFn: () => api.saveWorkspaceSettings(workspaceId, value),
    onSuccess: data => {
      client.setQueryData(options.queryKey, data)
      setDraft(undefined)
      return refreshTickets(client, workspaceId)
    },
  })
  if (settings.isPending) return <Loading label={t('settings.loadingExternalIssueSettings')} />
  if (settings.isError) return <LoadError error={settings.error} retry={() => void settings.refetch()} />
  return <form className="surface form settings-form" onSubmit={event => {
    event.preventDefault()
    if (valid) save.mutate()
  }}>
    <fieldset disabled={save.isPending}><legend>{t('settings.externalIssueLinks')}</legend>
    <label>{t('settings.externalIssueLinkTemplate')}<input name="ticketUrlTemplate" maxLength={512} value={value} disabled={save.isPending}
      placeholder="https://jira.example.com/browse/{ticketKey}" aria-invalid={!valid}
      onChange={event => { setDraft(event.target.value); save.reset() }} /></label>
    <p className="muted">{t('settings.useHttpOrHttpsUrl')}<code>{'{ticketKey}'}</code>{t('settings.leaveBlankToClearTemplate')}</p></fieldset>
    {save.error ? <Notice tone="danger">{save.error.message}</Notice> : null}
    {save.isSuccess ? <p role="status">{t('settings.externalIssueLinkTemplateSaved')}</p> : null}
    <div className="form-actions"><button className="button primary" disabled={save.isPending || !valid}>{t('settings.saveLinkTemplate')}</button></div>
  </form>
}
