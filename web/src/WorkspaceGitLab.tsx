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
  if (!workspace.canManageGitLab) return <Empty title="你的身分無法管理工作區 GitLab 設定" />
  return <section className="page-stack" aria-labelledby="workspace-gitlab-title">
    <h1 className="visually-hidden" id="workspace-gitlab-title">GitLab 設定</h1>
    {query.isPending ? <Loading label="讀取 GitLab 設定…" /> : null}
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
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure : new Error('無法儲存 GitLab 設定。'))
    } finally {
      request.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  return <form method="post" className="surface form settings-form gitlab-settings" aria-labelledby="workspace-gitlab-title" onSubmit={save}>
    <fieldset disabled={saving}>
      <legend>實例與專案範圍</legend>
      <div className="field-grid">
        <label>GitLab 實例網址<input name="baseUrl" type="url" value={baseUrl} onChange={(event) => changeBaseUrl(event.target.value)}
          required placeholder="https://gitlab.example.com" spellCheck={false} /></label>
        <label>GitLab 群組（選填）<input name="groupIdentifier" value={group} onChange={(event) => setGroup(event.target.value)}
          maxLength={1024} placeholder="team/platform" spellCheck={false} aria-describedby="gitlab-group-hint" /></label>
      <label className="gitlab-checkbox"><input type="checkbox" name="includeSubgroups" disabled={!group.trim()}
        defaultChecked={config.includeSubgroups} />包含子群組的專案</label>
      <label className="gitlab-checkbox">
        <input type="checkbox" name="skipTlsVerify" checked={skipTLSVerify} onChange={(event) => setSkipTLSVerify(event.target.checked)}
          disabled={!/^https:\/\//i.test(baseUrl.trim())} aria-describedby="gitlab-tls-hint" />
        忽略 TLS 憑證驗證
      </label>
      </div>
      <p className="muted" id="gitlab-group-hint">填入群組 ID 或完整路徑。留空會搜尋整個實例可存取的專案。</p>
      <p className="muted" id="gitlab-tls-hint">啟用後會跳過伺服器憑證與名稱驗證。請用於受信任的內網 GitLab。</p>
    </fieldset>
    <fieldset disabled={saving}>
      <legend>身分驗證</legend>
      <div className="field-grid">
        <label>驗證方式<select name="authentication" value={authentication}
          onChange={(event) => setAuthentication(event.target.value as WorkspaceGitLab['authentication'])}>
          <option value="none">無（僅公開專案）</option>
          <option value="token">GitLab Access Token</option>
          <option value="environment">伺服器權杖參照</option>
        </select></label>
        {authentication === 'token' ? <label>GitLab Access Token
          <input name="accessToken" type="password" autoComplete="new-password" maxLength={4096}
            required={!keepsToken} placeholder={keepsToken ? '已設定' : undefined} aria-describedby="gitlab-token-hint" />
        </label> : null}
        {authentication === 'environment' ? <label>權杖參照<input name="credentialRef" required
          defaultValue={config.credentialRef} placeholder="env:GITLAB_ACCESS_TOKEN" pattern="env:[A-Za-z_][A-Za-z0-9_]*"
          spellCheck={false} /></label> : null}
        <label>Webhook 驗證參照（選填）<input name="webhookSecretRef" defaultValue={config.webhookSecretRef}
          placeholder="env:GITLAB_WEBHOOK_SECRET" pattern="env:[A-Za-z_][A-Za-z0-9_]*" spellCheck={false} /></label>
      </div>
      {authentication === 'token' ? <p className="muted" id="gitlab-token-hint">
        {keepsToken ? '留空會沿用目前的權杖。' : '可使用個人、群組或專案 Access Token。'}
        {' '}列出專案需要 <code>read_api</code> 或 <code>api</code> 權限。
      </p> : null}
      {config.revision > 0 ? <p className="muted">更新同一實例的憑證會套用到所有使用此工作區連線的看板。</p> : null}
    </fieldset>
    {error ? <Notice tone="danger">
      <p>{error.message}</p>
      {settingsChanged(error) ? <button className="button" type="button"
        onClick={() => void client.invalidateQueries({ queryKey: gitLabQuery(workspace.id).queryKey })}>重新載入設定</button> : null}
    </Notice> : null}
    <div className="form-actions">
      <button className="button primary" type="submit" disabled={saving}>{saving ? '儲存中…' : '儲存並查看專案'}</button>
    </div>
  </form>
}

export function ConnectBoardPage() {
  const { workspace } = useWorkspace()
  const [params] = useSearchParams()
  const base = workspaceUrl(workspace.id)
  const manual = params.get('mode') === 'manual' || workspace.canManageGitLab === undefined
  return <section className="page-stack" aria-labelledby="connect-title">
    <Link className="inline-link back-link" to={base}><ArrowLeft size={16} aria-hidden="true" />服務看板</Link>
    <header className="ds-head">
      <h1 className="ds-title" id="connect-title">接入 GitLab 服務</h1>
      <p className="ds-lead">選擇要在 {workspace.name} 建立看板的 GitLab 專案。</p>
    </header>
    {workspace.canManageGitLab === false ? <Empty title="你的身分無法接入 GitLab 專案" /> : manual ? <>
      {workspace.canManageGitLab ? <Link className="inline-link" to={`${base}/boards/new`}>從 GitLab 專案清單接入</Link> : null}
      <ConnectBoardForm />
    </> : <WorkspaceProjects />}
  </section>
}

function WorkspaceProjects() {
  const { workspace } = useWorkspace()
  const query = useQuery(gitLabQuery(workspace.id))
  const base = workspaceUrl(workspace.id)
  if (query.isPending) return <Loading label="讀取 GitLab 設定…" />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  if (query.data.revision === 0) return <Empty title="請先設定工作區的 GitLab 連線">
    <div className="button-row gitlab-empty-actions">
      <Link className="button primary" to={`${base}/gitlab`}>設定 GitLab</Link>
      <Link className="button" to="?mode=manual">手動接入</Link>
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
          <h2 id="gitlab-projects-title" ref={heading} tabIndex={-1}>GitLab 專案</h2>
          <p className="muted">{config.baseUrl} · {config.groupIdentifier || '整個實例'}
            {config.includeSubgroups ? '（含子群組）' : ''}</p>
        </div>
        <Link className="button" to={`${base}/gitlab`}><Settings size={16} aria-hidden="true" />編輯 GitLab 設定</Link>
      </div>
      <search>
        <form className="search-form gitlab-search" method="get" onSubmit={(event) => {
          event.preventDefault()
          setSearch(String(new FormData(event.currentTarget).get('search') ?? '').trim())
        }}>
          <label>搜尋專案<input type="search" name="search" maxLength={128} placeholder="輸入專案名稱或路徑片段" /></label>
          <button className="button" type="submit"><Search size={16} aria-hidden="true" />搜尋</button>
        </form>
      </search>
      <div role="status">
        {query.isPending ? <Loading label="讀取 GitLab 專案…" /> : null}
        {query.isSuccess && items.length === 0 ? <p className="muted">
          {search ? '找不到符合搜尋條件的專案。' : '目前設定的範圍內沒有可存取的專案。'}
        </p> : null}
        {query.isSuccess && items.length > 0 ? <p className="muted">已載入 {items.length} 個專案</p> : null}
      </div>
      {items.length > 0 ? <ul className="gitlab-projects">
        {items.map((item) => <li key={item.id}>
          <div className="gitlab-project-name">
            <strong title={item.name || item.path}>{shortName(item.name || item.path)}</strong>
            <span className="muted" title={item.path}>{shortName(item.path)}</span>
          </div>
          {item.boardId ? <Link className="button" to={boardUrl(workspace.id, item.boardId)}>開啟看板</Link>
            : item.registered ? <span className="muted">已接入其他工作區</span>
              : item.archived ? <span className="muted">已封存</span>
                : <button className="button" type="button" aria-label={`選取 ${item.path}`} onClick={() => setProject(item)}>選取<ArrowRight size={15} aria-hidden="true" /></button>}
        </li>)}
      </ul> : null}
      {query.error ? <LoadError error={query.error} retry={settingsChanged(query.error) ? reload
        : query.isFetchNextPageError ? () => void query.fetchNextPage() : () => void query.refetch()} /> : null}
      <div className="gitlab-project-actions">
        <Link className="inline-link" to="?mode=manual">手動接入</Link>
        {query.hasNextPage && !query.isFetchNextPageError ? <button className="button" type="button" disabled={query.isFetching}
          onClick={() => void query.fetchNextPage()}>{query.isFetchingNextPage ? '載入中…' : '載入更多'}</button> : null}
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
  if (settings.isPending) return <Loading label="讀取外部議題設定…" />
  if (settings.isError) return <LoadError error={settings.error} retry={() => void settings.refetch()} />
  return <form className="surface form settings-form" onSubmit={event => {
    event.preventDefault()
    if (valid) save.mutate()
  }}>
    <fieldset disabled={save.isPending}><legend>外部議題連結</legend>
    <label>外部議題連結範本<input name="ticketUrlTemplate" maxLength={512} value={value} disabled={save.isPending}
      placeholder="https://jira.example.com/browse/{ticketKey}" aria-invalid={!valid}
      onChange={event => { setDraft(event.target.value); save.reset() }} /></label>
    <p className="muted">請使用含有 <code>{'{ticketKey}'}</code> 的 HTTP 或 HTTPS 網址，留空可清除範本。</p></fieldset>
    {save.error ? <Notice tone="danger">{save.error.message}</Notice> : null}
    {save.isSuccess ? <p role="status">已儲存外部議題連結範本。</p> : null}
    <div className="form-actions"><button className="button primary" disabled={save.isPending || !valid}>儲存連結範本</button></div>
  </form>
}
