import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, SlidersHorizontal, Webhook } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent, KeyboardEvent, ReactNode } from 'react'
import { api, ApiError } from './api'
import type { BoardSummary } from './contracts'
import type { DeploymentLines, DeploymentTarget, DeploymentTopology, TriggerMode } from './deploymentLineContracts'
import { cacheDeploymentLines, queries, runQueryKey } from './queries'
import { isFormalTarget, triggerLabels } from './targetCI'
import { Dialog, LoadError, Loading, Notice } from './ui'
import { TargetArtifacts } from './TargetPanel'
import { TargetWebhooks } from './TargetWebhooks'

import './target-settings.css'

const targetTabs = [
  { id: 'ci', title: '環境與 CI/CD', Icon: SlidersHorizontal },
  { id: 'artifacts', title: '產物下載', Icon: Download },
  { id: 'webhooks', title: '外部 Webhook', Icon: Webhook },
] as const

type TargetTab = (typeof targetTabs)[number]['id']

export function TargetDialog({ title, busy, onClose, initial = 'ci', ...panels }: Record<TargetTab, ReactNode> & {
  title: string
  busy?: boolean
  onClose: () => void
  initial?: TargetTab
}) {
  const [active, setActive] = useState<TargetTab>(initial)
  const [visited, setVisited] = useState<TargetTab[]>([initial])
  const uid = useId()
  const tabs = useRef<HTMLDivElement>(null)
  const nativeFocus = typeof HTMLElement !== 'undefined' && Object.hasOwn(HTMLElement.prototype, 'focusGroup')

  function moveFocus(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    if (nativeFocus) return
    const count = targetTabs.length
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? count - 1
      : event.key === 'ArrowLeft' ? (index + count - 1) % count
      : event.key === 'ArrowRight' ? (index + 1) % count : undefined
    if (next === undefined) return
    event.preventDefault()
    tabs.current?.querySelectorAll('button')[next]?.focus()
  }

  return <Dialog title={title} busy={busy} onClose={onClose}>
    <div className="target-tabs" role="tablist" aria-label="部署目標" ref={tabs}
      {...(nativeFocus ? { focusgroup: 'tablist nomemory' } : {})}>
      {targetTabs.map(({ id, title, Icon }, index) => <button key={id} id={`${uid}-${id}-tab`} type="button" role="tab"
        aria-controls={`${uid}-${id}-panel`} aria-selected={id === active}
        tabIndex={nativeFocus ? undefined : id === active ? 0 : -1}
        {...(nativeFocus && id === active ? { focusgroupstart: '' } : {})}
        onClick={() => {
          setActive(id)
          if (!visited.includes(id)) setVisited([...visited, id])
        }} onKeyDown={(event) => moveFocus(event, index)}>
        <Icon size={16} aria-hidden="true" />{title}
      </button>)}
    </div>
    {targetTabs.map(({ id }) => <div key={id} id={`${uid}-${id}-panel`} role="tabpanel"
      aria-labelledby={`${uid}-${id}-tab`} hidden={active !== id} tabIndex={active === id ? 0 : undefined}>
      {visited.includes(id) ? panels[id] : null}
    </div>)}
  </Dialog>
}

function targetDraft(target: DeploymentTarget) {
  return {
    id: target.id,
    name: target.name,
    environment: target.environment,
    successBranch: target.successBranch ?? '',
    mode: target.ci?.triggerMode ?? 'after_merge',
    job: target.ci?.deploymentJob ?? '',
    paths: target.ci?.artifactPaths.join('\n') ?? '',
  }
}

type Draft = ReturnType<typeof targetDraft>
type Issue = { field?: keyof Draft; message: string }

function validateTarget(draft: Draft, paths: string[]): Issue | undefined {
  if (!draft.name.trim()) return { field: 'name', message: '請填寫環境顯示名稱。' }
  if (!draft.environment.trim()) return { field: 'environment', message: '請填寫 GitLab 環境名稱。' }
  if (paths.length && !draft.job.trim()) return { field: 'job', message: '設定產物路徑時，請填寫部署 Job。' }
  const badPath = paths.find((path) => /[\\:*?\[\]\p{Cc}]/u.test(path) ||
    path.split('/').some((part) => part === '' || part === '.' || part === '..'))
  if (badPath) return { field: 'paths', message: `「${badPath}」須為 repo 內的相對檔案路徑。` }
}

function defaultSuccessBranches(data: DeploymentTopology, targetId: string) {
  const branches = new Set([`husky/targets/${targetId}`])
  for (const stage of data.lines.find(({ id }) => id === 'default')?.stages ?? []) {
    if (stage.targetId !== targetId || stage.kind !== 'deploy') continue
    if (stage.id === 'uat') branches.add('husky/release/<批次>')
    if (stage.id === 'dev' || stage.id === 'sit') branches.add(`husky/${stage.id}`)
  }
  return [...branches].reverse().join('、')
}

export function TargetSettingsDialog({ board, data, target, onClose, lineDraft }: {
  board: BoardSummary
  data: DeploymentLines
  target: DeploymentTarget
  onClose: () => void
  lineDraft?: {
    topology: DeploymentTopology
    isNew?: boolean
    branchError?: string
    apply: (value: DeploymentTarget) => void
  }
}) {
  const id = useId()
  const feedback = useRef<HTMLDivElement>(null)
  const client = useQueryClient()
  const lines = useQuery(queries.lines(board.workspaceId, board.id))
  const settings = useQuery(queries.settings(board.workspaceId, board.id))
  const [source, setSource] = useState(data)
  const [draft, setDraft] = useState(() => targetDraft(target))
  const [issue, setIssue] = useState<Issue | undefined>(() => lineDraft?.branchError
    ? { field: 'successBranch', message: lineDraft.branchError } : undefined)
  const [saved, setSaved] = useState(false)
  const [reloading, setReloading] = useState(false)
  const save = useMutation({
    mutationFn: (updated: DeploymentTarget) => api.updateDeploymentLines(board.id, {
      expectedRevision: source.revision,
      lines: source.lines,
      targets: source.targets.map((value) => value.id === updated.id ? updated : value),
    }),
  })
  const conflict = data.revision !== source.revision ||
    (save.error instanceof ApiError && save.error.code === 'revision_conflict')
  const topology = lineDraft?.topology ?? source
  const formal = isFormalTarget(topology, draft.id, draft.environment.trim(), settings.data?.productionEnvironment)
  const mode: TriggerMode = formal ? 'approval_only' : draft.mode === 'manual' ? 'manual' : 'after_merge'
  const busy = save.isPending || reloading
  const conflictMessage = lineDraft ? '部署線設定已更新。請關閉對話框並重新檢查部署線草稿。' : '設定已由其他操作更新。載入最新值後可重新編輯。'
  const message = conflict ? conflictMessage : issue?.message ?? save.error?.message
  const baseBranch = settings.data?.baseBranch
  const runtimeKey = queries.target(board.workspaceId, board.id, target.id).queryKey
  const presubmitLocked = busy || conflict || !settings.isSuccess || lines.isError

  useEffect(() => {
    if (message && !issue?.field) feedback.current?.focus()
  }, [message, issue?.field])

  function edit<K extends keyof Draft>(field: K, value: Draft[K]) {
    setDraft((previous) => ({ ...previous, [field]: value }))
    setSaved(false)
    setIssue(undefined)
    if (!conflict) save.reset()
  }

  async function reload() {
    setReloading(true)
    try {
      const result = await lines.refetch()
      if (!result.isSuccess) return
      const latest = result.data.targets.find(({ id }) => id === target.id)
      if (!latest) {
        setIssue({ message: '此部署目標已移除。' })
        return
      }
      setSource(result.data)
      setDraft(targetDraft(latest))
      setIssue(undefined)
      setSaved(false)
      save.reset()
    } finally {
      setReloading(false)
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (presubmitLocked) return
    const paths = [...new Set(draft.paths.split(/\r?\n/).map((path) => path.trim()).filter(Boolean))]
    const invalid = validateTarget(draft, paths)
    if (invalid) {
      setIssue(invalid)
      if (invalid.field) document.getElementById(`${id}-${invalid.field}`)?.focus()
      return
    }
    setIssue(undefined)
    const updatedTarget: DeploymentTarget = {
      id: draft.id,
      name: draft.name.trim(),
      environment: draft.environment.trim(),
      successBranch: formal ? undefined : draft.successBranch.trim() || undefined,
      ci: lineDraft && !target.ci && mode === 'after_merge' && !draft.job.trim() && !paths.length
        ? undefined : { triggerMode: mode, deploymentJob: draft.job.trim() || null, artifactPaths: paths },
    }
    if (lineDraft) {
      lineDraft.apply(updatedTarget)
      event.currentTarget.closest('dialog')?.close()
      return
    }
    save.mutate(updatedTarget, {
      onSuccess: async (updated) => {
        const latest = updated.targets.find(({ id }) => id === target.id)
        if (updated.boardId !== board.id || !latest) {
          setIssue({ message: 'API 回應的部署目標與目前設定不符。' })
          return
        }
        await cacheDeploymentLines(client, board.workspaceId, board.id, updated)
        setSource(updated)
        setDraft(targetDraft(latest))
        setSaved(true)
        void client.invalidateQueries({ queryKey: runtimeKey, exact: true })
        void client.invalidateQueries({ queryKey: runQueryKey(board.workspaceId, board.id) })
      },
    })
  }

  function fieldProps(field: keyof Draft, help?: string) {
    return {
      id: `${id}-${field}`,
      'aria-invalid': issue?.field === field || undefined,
      'aria-describedby': [help, issue?.field === field ? `${id}-error` : undefined].filter(Boolean).join(' ') || undefined,
    }
  }

  const ci = <>
    {settings.isPending ? <Loading label="讀取服務設定…" /> : null}
    {settings.isError ? <LoadError error={settings.error} retry={() => void settings.refetch()} /> : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void lines.refetch()} /> : null}
    <form className="form target-settings" aria-label="環境與 CI/CD" onSubmit={submit}>
      {lineDraft ? <p className="muted">套用後，請儲存部署線設定才會生效。Webhook 異動會立即儲存。</p> : null}
      <fieldset className="field-grid" aria-label="環境與 CI/CD" disabled={busy || conflict || !settings.isSuccess}>
        {lineDraft?.isNew ? <label className="full-field">目標識別碼
          <input {...fieldProps('id')} required pattern="[a-z0-9][a-z0-9_\-]{0,63}" maxLength={64}
            autoCapitalize="none" spellCheck={false} value={draft.id} onChange={(event) => edit('id', event.target.value)} />
        </label> : null}
        <label htmlFor={`${id}-name`}>環境顯示名稱
          <input {...fieldProps('name')} required value={draft.name} onChange={(event) => edit('name', event.target.value)} />
        </label>
        <label htmlFor={`${id}-environment`}>GitLab 環境
          <input {...fieldProps('environment')} required value={draft.environment} spellCheck={false}
            autoCapitalize="none" onChange={(event) => edit('environment', event.target.value)} />
        </label>
        <div className="target-field">
          <label htmlFor={`${id}-successBranch`}>成功部署分支</label>
          <input {...fieldProps('successBranch', `${id}-branch-help`)} readOnly={formal} spellCheck={false}
            autoCapitalize="none" value={formal ? baseBranch ?? '' : draft.successBranch}
            onChange={(event) => edit('successBranch', event.target.value)} />
          <p id={`${id}-branch-help`} className="muted">
            {formal ? '核准發版時快轉基底分支。' : <>填寫 Git 短分支名。留空時依組版來源或派送方式使用
              <code> {defaultSuccessBranches(topology, draft.id)}</code>。</>}
          </p>
        </div>
        <div className="target-field">
          <label htmlFor={`${id}-mode`}>觸發時機</label>
          <select {...fieldProps('mode', mode === 'manual' ? `${id}-manual` : undefined)} value={mode}
            onChange={(event) => edit('mode', event.target.value as TriggerMode)}>
            {(formal ? ['approval_only'] as const : ['after_merge', 'manual'] as const).map((option) =>
              <option key={option} value={option}>{triggerLabels[option]}</option>)}
          </select>
          {mode === 'manual' ? <p id={`${id}-manual`} className="muted">從已驗證的組版紀錄派送候選。</p> : null}
        </div>
        <div className="target-field full-field">
          <label htmlFor={`${id}-job`}>部署 Job</label>
          <input {...fieldProps('job', `${id}-job-help`)} value={draft.job} spellCheck={false}
            autoCapitalize="none" onChange={(event) => edit('job', event.target.value)} />
          <p id={`${id}-job-help`} className="muted">填寫 GitLab Job 完整名稱。留空沿用環境部署紀錄核對。</p>
        </div>
        <div className="target-field full-field">
          <label htmlFor={`${id}-paths`}>產物收集路徑</label>
          <textarea {...fieldProps('paths', `${id}-paths-help`)} rows={3} value={draft.paths} spellCheck={false}
            autoCapitalize="none" onChange={(event) => edit('paths', event.target.value)} />
          <p id={`${id}-paths-help`} className="muted">每行填一個 repo 相對檔案路徑，例如 <code>dist/release-manifest.json</code>。</p>
        </div>
      </fieldset>
      {message ? <div ref={feedback} tabIndex={-1}>
        <Notice tone="danger"><p id={`${id}-error`}>{message}</p></Notice>
      </div> : null}
      <div className="form-actions">
        <output aria-live="polite">{saved && !conflict ? '已儲存環境設定' : ''}</output>
        {conflict && !lineDraft ? <button type="button" className="button" disabled={busy} onClick={() => void reload()}>
          {reloading ? '載入中…' : '載入最新設定並捨棄草稿'}
        </button> : null}
        <button className="button primary" type="submit" disabled={presubmitLocked}>
          {lineDraft ? '套用至部署線草稿' : save.isPending ? '儲存中…' : '儲存環境設定'}
        </button>
      </div>
    </form>
  </>
  const persisted = data.targets.find((item) => item.id === target.id && !lineDraft?.isNew)
  const unavailable = <p className="muted">請先儲存部署線設定，建立實體目標後即可使用。</p>
  return <TargetDialog title={`部署目標 · ${target.name || '新部署目標'}`} busy={busy} onClose={onClose}
    ci={ci}
    artifacts={persisted ? <TargetArtifacts key={persisted.environment} board={board} target={persisted} data={data} /> : unavailable}
    webhooks={persisted ? <TargetWebhooks workspaceId={board.workspaceId} boardId={board.id} targetId={persisted.id} /> : unavailable} />
}
