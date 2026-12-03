import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { SlidersHorizontal } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { api, ApiError } from './api'
import type { BoardSummary } from './contracts'
import type { DeploymentLines, DeploymentTarget, DeploymentTopology, TriggerMode } from './deploymentLineContracts'
import { cacheDeploymentLines, queries, runQueryKey } from './queries'
import { isFormalTarget, triggerLabels } from './targetCI'
import { Dialog, LoadError, Loading, Notice } from './ui'

import './target-settings.css'

function targetDraft(target: DeploymentTarget) {
  return {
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

export function TargetSettingsDialog({ board, data, target, onClose }: {
  board: BoardSummary
  data: DeploymentLines
  target: DeploymentTarget
  onClose: () => void
}) {
  const id = useId()
  const feedback = useRef<HTMLDivElement>(null)
  const client = useQueryClient()
  const lines = useQuery(queries.lines(board.workspaceId, board.id))
  const settings = useQuery(queries.settings(board.workspaceId, board.id))
  const [source, setSource] = useState(data)
  const [draft, setDraft] = useState(() => targetDraft(target))
  const [issue, setIssue] = useState<Issue>()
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
  const formal = isFormalTarget(source, target.id, draft.environment.trim(), settings.data?.productionEnvironment)
  const mode: TriggerMode = formal ? 'approval_only' : draft.mode === 'manual' ? 'manual' : 'after_merge'
  const busy = save.isPending || reloading
  const message = conflict ? '設定已由其他操作更新。載入最新值後可重新編輯。' : issue?.message ?? save.error?.message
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
    save.mutate({
      id: target.id,
      name: draft.name.trim(),
      environment: draft.environment.trim(),
      successBranch: formal ? undefined : draft.successBranch.trim() || undefined,
      ci: { triggerMode: mode, deploymentJob: draft.job.trim() || null, artifactPaths: paths },
    }, {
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

  return <Dialog title={`環境設定 · ${target.name}`} busy={busy} onClose={onClose}>
    {settings.isPending ? <Loading label="讀取服務設定…" /> : null}
    {settings.isError ? <LoadError error={settings.error} retry={() => void settings.refetch()} /> : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void lines.refetch()} /> : null}
    <form className="form target-settings" aria-labelledby={`${id}-ci`} onSubmit={submit}>
      <h2 id={`${id}-ci`}><SlidersHorizontal size={18} aria-hidden="true" />環境與 CI/CD</h2>
      <fieldset className="field-grid" aria-labelledby={`${id}-ci`} disabled={busy || conflict || !settings.isSuccess}>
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
              <code> {defaultSuccessBranches(source, target.id)}</code>。</>}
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
        {conflict ? <button type="button" className="button" disabled={busy} onClick={() => void reload()}>
          {reloading ? '載入中…' : '載入最新設定並捨棄草稿'}
        </button> : null}
        <button className="button primary" type="submit" disabled={presubmitLocked}>
          {save.isPending ? '儲存中…' : '儲存環境設定'}
        </button>
      </div>
    </form>
  </Dialog>
}
