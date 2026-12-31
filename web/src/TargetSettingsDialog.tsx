import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, SlidersHorizontal, Webhook } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { api, ApiError } from './api'
import type { BoardSummary } from './contracts'
import type { DeploymentLines, DeploymentTarget, DeploymentTopology, TriggerMode } from './deploymentLineContracts'
import { cacheDeploymentLines, queries, runQueryKey } from './queries'
import { isFormalTarget, triggerLabels } from './targetCI'
import { TabList, TabPanel } from './Tabs'
import { Dialog, LoadError, Loading, Notice } from './ui'
import { TargetArtifacts } from './TargetPanel'
import { TargetWebhooks } from './TargetWebhooks'

import './target-settings.css'
import { t } from './i18n'

const targetTabs = [
  { id: 'ci', get title() { return t('lines.environmentAndCiCd') }, Icon: SlidersHorizontal },
  { id: 'artifacts', get title() { return t('lines.artifactDownloads') }, Icon: Download },
  { id: 'webhooks', get title() { return t('lines.externalWebhooks') }, Icon: Webhook },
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

  return <Dialog title={title} busy={busy} onClose={onClose}>
    <TabList uid={uid} label={t('common.deploymentTarget')} tabs={targetTabs} active={active} onSelect={(id) => {
      setActive(id)
      if (!visited.includes(id)) setVisited([...visited, id])
    }} />
    {targetTabs.map(({ id }) => <TabPanel key={id} uid={uid} id={id} active={active}>
      {visited.includes(id) ? panels[id] : null}
    </TabPanel>)}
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
  if (!draft.name.trim()) return { field: 'name', message: t('lines.enterEnvironmentDisplayName') }
  if (!draft.environment.trim()) return { field: 'environment', message: t('lines.enterGitlabEnvironmentName') }
  if (paths.length && !draft.job.trim()) return { field: 'job', message: t('lines.enterDeploymentJobWhenArtifact') }
  const badPath = paths.find((path) => /[\\:*?\[\]\p{Cc}]/u.test(path) ||
    path.split('/').some((part) => part === '' || part === '.' || part === '..'))
  if (badPath) return { field: 'paths', message: t('lines.mustBeRelativeFilePath', { badPath }) }
}

function defaultSuccessBranches(data: DeploymentTopology, targetId: string) {
  const branches = new Set([`husky/targets/${targetId}`])
  for (const stage of data.lines.find(({ id }) => id === 'default')?.stages ?? []) {
    if (stage.targetId !== targetId || stage.kind !== 'deploy') continue
    if (stage.id === 'uat') branches.add(t('lines.huskyReleaseBatch'))
    if (stage.id === 'dev' || stage.id === 'sit') branches.add(`husky/${stage.id}`)
  }
  return [...branches].reverse().join(t('common.comma'))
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
  const conflictMessage = lineDraft ? t('lines.releaseLineSettingsHaveChanged') : t('lines.theseSettingsWereUpdatedElsewhere')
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
        setIssue({ get message() { return t('lines.thisDeploymentTargetHasBeen') } })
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
          setIssue({ get message() { return t('lines.deploymentTargetReturnedByApi') } })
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
    {settings.isPending ? <Loading label={t('lines.loadingServiceSettings')} /> : null}
    {settings.isError ? <LoadError error={settings.error} retry={() => void settings.refetch()} /> : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void lines.refetch()} /> : null}
    <form className="form target-settings" aria-label={t('lines.environmentAndCiCd')} onSubmit={submit}>
      {lineDraft ? <p className="muted">{t('lines.afterApplyingSaveReleaseLine')}</p> : null}
      <fieldset className="field-grid" aria-label={t('lines.environmentAndCiCd')} disabled={busy || conflict || !settings.isSuccess}>
        {lineDraft?.isNew ? <label className="full-field">{t('common.targetId')}
          <input {...fieldProps('id')} required pattern="[a-z0-9][a-z0-9_\-]{0,63}" maxLength={64}
            autoCapitalize="none" spellCheck={false} value={draft.id} onChange={(event) => edit('id', event.target.value)} />
        </label> : null}
        <label htmlFor={`${id}-name`}>{t('lines.environmentDisplayName')}
          <input {...fieldProps('name')} required value={draft.name} onChange={(event) => edit('name', event.target.value)} />
        </label>
        <label htmlFor={`${id}-environment`}>{t('common.gitlabEnvironment')}
          <input {...fieldProps('environment')} required value={draft.environment} spellCheck={false}
            autoCapitalize="none" onChange={(event) => edit('environment', event.target.value)} />
        </label>
        <div className="target-field">
          <label htmlFor={`${id}-successBranch`}>{t('lines.successfulDeploymentBranch')}</label>
          <input {...fieldProps('successBranch', `${id}-branch-help`)} readOnly={formal} spellCheck={false}
            autoCapitalize="none" value={formal ? baseBranch ?? '' : draft.successBranch}
            onChange={(event) => edit('successBranch', event.target.value)} />
          <p id={`${id}-branch-help`} className="muted">
            {formal ? t('lines.fastForwardsBaseBranchWhen') : <>{t('lines.enterShortGitBranchName')}
              <code> {defaultSuccessBranches(topology, draft.id)}</code>{t('lines.period')}</>}
          </p>
        </div>
        <div className="target-field">
          <label htmlFor={`${id}-mode`}>{t('lines.trigger')}</label>
          <select {...fieldProps('mode', mode === 'manual' ? `${id}-manual` : undefined)} value={mode}
            onChange={(event) => edit('mode', event.target.value as TriggerMode)}>
            {(formal ? ['approval_only'] as const : ['after_merge', 'manual'] as const).map((option) =>
              <option key={option} value={option}>{triggerLabels()[option]}</option>)}
          </select>
          {mode === 'manual' ? <p id={`${id}-manual`} className="muted">{t('lines.dispatchesCandidateFromVerifiedBuild')}</p> : null}
        </div>
        <div className="target-field full-field">
          <label htmlFor={`${id}-job`}>{t('lines.deploymentJob')}</label>
          <input {...fieldProps('job', `${id}-job-help`)} value={draft.job} spellCheck={false}
            autoCapitalize="none" onChange={(event) => edit('job', event.target.value)} />
          <p id={`${id}-job-help`} className="muted">{t('lines.enterFullGitlabJobName')}</p>
        </div>
        <div className="target-field full-field">
          <label htmlFor={`${id}-paths`}>{t('lines.artifactPaths')}</label>
          <textarea {...fieldProps('paths', `${id}-paths-help`)} rows={3} value={draft.paths} spellCheck={false}
            autoCapitalize="none" onChange={(event) => edit('paths', event.target.value)} />
          <p id={`${id}-paths-help`} className="muted">{t('lines.enterOneRepoRelativeFile')}<code>dist/release-manifest.json</code>{t('lines.period')}</p>
        </div>
      </fieldset>
      {message ? <div ref={feedback} tabIndex={-1}>
        <Notice tone="danger"><p id={`${id}-error`}>{message}</p></Notice>
      </div> : null}
      <div className="form-actions">
        <output aria-live="polite">{saved && !conflict ? t('lines.environmentSettingsSaved') : ''}</output>
        {conflict && !lineDraft ? <button type="button" className="button" disabled={busy} onClick={() => void reload()}>
          {reloading ? t('lines.loading') : t('lines.loadLatestAndDiscardDraft')}
        </button> : null}
        <button className="button primary" type="submit" disabled={presubmitLocked}>
          {lineDraft ? t('lines.applyToReleaseLineDraft') : save.isPending ? t('common.saving') : t('lines.saveEnvironmentSettings')}
        </button>
      </div>
    </form>
  </>
  const persisted = data.targets.find((item) => item.id === target.id && !lineDraft?.isNew)
  const unavailable = <p className="muted">{t('lines.saveReleaseLineSettingsFirst')}</p>
  return <TargetDialog title={t('lines.deploymentTarget', { name: target.name || t('lines.newTarget') })} busy={busy} onClose={onClose}
    ci={ci}
    artifacts={persisted ? <TargetArtifacts key={persisted.environment} board={board} target={persisted} data={data} /> : unavailable}
    webhooks={persisted ? <TargetWebhooks workspaceId={board.workspaceId} boardId={board.id} targetId={persisted.id} /> : unavailable} />
}
