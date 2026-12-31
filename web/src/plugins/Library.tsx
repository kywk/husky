import { useQueries, useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { request } from '../api'
import { shortName } from '../displayText'
import { queries } from '../queries'
import { boardName } from '../boardName'
import { boardUrl, useWorkspace, workspaceUrl } from '../routes'
import { Dialog, Loading } from '../ui'
import { enc, key, useList, write, type PanelProps, type Schema, type Values, type Version } from './api'
import { categoryOf, compareVersions, latestVersions } from './flowModel'
import {
  changeState, closeDialog, Details, Failure, Fields, Heading, Pill, SearchBox, Table, TestResult, Tile, useAction, useAsk,
} from './Shared'
import { live, t } from '../i18n'

interface Draft {
  id: string
  templateId: string
  name: string
  yaml: string
  revision: number
}
interface Reference {
  boardId: string
  lineId: string
  stageId: string
}
interface Image {
  id: string
  name: string
  status: string
}
const empty: Draft = { id: '', templateId: '', name: '', yaml: '', revision: 0 }
const yamlValue = (yaml: string, name: string) =>
  yaml.match(new RegExp(`^ +${name}: *(.+)$`, 'm'))?.[1].trim().replace(/^(["'])(.*)\1$/, '$2')
export const imageName = (name = '') => name.replace(/@sha256:[0-9a-f]+$/, '')

type View = { kind: 'version'; id: string } | { kind: 'draft' } | { kind: 'join'; version: Version }
  | { kind: 'references'; version: Version; rows: Reference[] }

export function Library({ base, workspace, caps }: PanelProps) {
  const versions = useList<Version>(base, '/templates')
  const edit = caps.develop || caps.manage
  const drafts = useList<Draft>(base, '/drafts', edit)
  const [search, filter] = useState('')
  const [view, open] = useState<View>()
  // 關閉對話框後保留尚未儲存的內容，可從草稿區繼續編輯。
  const [work, setWork] = useState<Draft>(empty)
  const [saved, setSaved] = useState<Draft>(empty)
  const all = versions.data ?? []
  const rows = latestVersions(all)
  const referenced = useQueries({
    queries: all.map((v) => ({
      queryKey: [...key(base), '/versions/' + enc(v.versionId) + '/references', 'items'],
      queryFn: async ({ signal }: { signal: AbortSignal }) =>
        (await request<{ items: Reference[] }>(base + '/versions/' + enc(v.versionId) + '/references', { signal })).items,
      retry: false,
    })),
  })
  const referencesOf = (templateId: string) => {
    const found = new Map<string, Reference>()
    let pending = false
    all.forEach((v, i) => {
      if (v.templateId !== templateId) return
      if (!referenced[i].data) pending = true
      referenced[i].data?.forEach((r) => found.set(JSON.stringify([r.boardId, r.lineId, r.stageId]), r))
    })
    return { rows: [...found.values()], pending }
  }
  const unsaved = work.yaml !== saved.yaml || work.name !== saved.name
  function start(draft: Draft) {
    setWork(draft)
    setSaved(draft)
    open({ kind: 'draft' })
  }
  if (versions.error || drafts.error) return <Failure error={versions.error || drafts.error} />
  if (versions.isPending) return <Loading label={t('plugins.loadingComponentLibrary')} />
  // 已發布的內容會留下原草稿，這裡只列還有未發布內容的草稿。
  const pendingDrafts = drafts.data?.filter((d) => !all.some((v) => v.templateId === d.templateId && v.yaml === d.yaml)) ?? []
  const shown = rows.filter((v) => [v.displayName, v.name, v.category, categoryOf(v.category).label, v.version].join(' ')
    .toLowerCase().includes(search.toLowerCase()))
  const selected = view?.kind === 'version' ? all.find((v) => v.versionId === view.id) : undefined
  return <>
    <Heading page title={t('plugins.pluginLibrary')} note={t('plugins.publishedTemplatesAreAvailableTo')}>
      {edit ? <Link className="button" to={workspaceUrl(workspace) + '/plugins/images'}>{t('plugins.manageImages')}</Link> : null}
      {edit ? <button type="button" className="primary" onClick={() => start(empty)}><Plus size={16} aria-hidden="true" />{t('plugins.createComponent')}</button> : null}
    </Heading>
    <SearchBox label={t('plugins.searchNameOrCategory')} value={search} onChange={filter} />
    <Table label={t('plugins.pluginComponents')} columns={[t('plugins.component'), t('plugins.category'), t('plugins.version'), t('plugins.savedReferences'), t('common.actions')]}>
      {shown.map((v) => {
        const refs = referencesOf(v.templateId)
        const others = all.filter((x) => x.templateId === v.templateId).length - 1
        return <tr key={v.templateId}>
          <td><span className="cell-name"><Tile category={v.category} /><strong>{v.displayName}</strong></span></td>
          <td>{categoryOf(v.category).label}</td>
          <td>{v.version}{v.status !== 'published' ? <> <Pill tone="warn">{t('common.disabled')}</Pill></> : null}{others ? <small>{t('plugins.otherVersionCount', { count: others })}</small> : null}</td>
          <td>{refs.rows.length ? <button type="button" className="plain" aria-haspopup="dialog"
            onClick={() => open({ kind: 'references', version: v, rows: refs.rows })}>{t('plugins.flowCount', { count: refs.rows.length })}</button>
            : refs.pending ? '—' : t('plugins.notUsed')}</td>
          <td><span className="actions">
            <button type="button" aria-haspopup="dialog" onClick={() => open({ kind: 'version', id: v.versionId })}>{t('plugins.viewTemplate')}</button>
            {v.status === 'published' && caps.design !== false ? <button type="button" className="plain" aria-haspopup="dialog" onClick={() => open({ kind: 'join', version: v })}>{t('plugins.addToFlow')}</button> : null}
          </span></td>
        </tr>
      })}
      {shown.length ? null : <tr><td colSpan={5}>{all.length ? t('plugins.noMatchingComponents') : t('plugins.noPublishedComponents')}</td></tr>}
    </Table>
    {edit && (pendingDrafts.length || unsaved) ? <>
      <h2 className="section-title">{t('plugins.drafts')}</h2>
      <div className="actions">
        {unsaved ? <button type="button" onClick={() => open({ kind: 'draft' })}>
          {yamlValue(work.yaml, 'displayName') || work.name || t('plugins.untitledComponent')} <Pill tone="warn">{t('plugins.unsaved')}</Pill>
        </button> : null}
        {pendingDrafts.filter((d) => !unsaved || d.id !== work.id).map((d) => <button type="button" key={d.id} onClick={() => start(d)}>
          {yamlValue(d.yaml, 'displayName') || d.name} {yamlValue(d.yaml, 'version')}
        </button>)}
      </div>
    </> : null}
    {selected ? <VersionDialog key={selected.templateId} base={base} workspace={workspace} caps={caps} version={selected} versions={all}
      references={referenced[all.indexOf(selected)].data} edit={edit} onSelect={(id) => open({ kind: 'version', id })}
      onCopy={() => start({ ...empty, templateId: selected.templateId, name: selected.name, yaml: selected.yaml })}
      onClose={() => open((now) => (now?.kind === 'version' ? undefined : now))} /> : null}
    {view?.kind === 'draft' ? <DraftDialog base={base} manage={caps.manage} work={work} saved={saved} onChange={setWork} onSaved={setSaved}
      onClose={() => open(undefined)} /> : null}
    {view?.kind === 'join' ? <Dialog title={t('plugins.addToFlow2', { displayName: view.version.displayName, version: view.version.version })} onClose={() => open(undefined)}>
      <Destination workspace={workspace} version={view.version.versionId} />
    </Dialog> : null}
    {view?.kind === 'references' ? <Dialog title={t('plugins.flowsInUse', { displayName: view.version.displayName })} onClose={() => open(undefined)}>
      <References workspace={workspace} rows={view.rows} />
    </Dialog> : null}
  </>
}

function References({ workspace, rows }: { workspace: string; rows: Reference[] }) {
  const { boards } = useWorkspace()
  const ids = [...new Set(rows.map((r) => r.boardId))].filter((id) => boards.some((b) => b.id === id))
  const lines = useQueries({ queries: ids.map((id) => queries.lines(workspace, id)) })
  return <>{rows.map((r) => {
    const board = boards.find((b) => b.id === r.boardId)
    const line = lines[ids.indexOf(r.boardId)]?.data?.lines.find((l) => l.id === r.lineId)
    const stage = line?.stages.find((s) => s.id === r.stageId)
    return <Link className="item" key={[r.boardId, r.lineId, r.stageId].join()} to={boardUrl(workspace, r.boardId) + '/plugins/flows?'
      + new URLSearchParams({ line: r.lineId, stage: r.stageId })}>
      <span>{board ? boardName(board) : t('plugins.otherService')}<small>{line?.name ?? shortName(r.lineId)} / {stage?.name ?? shortName(r.stageId)}</small></span>
    </Link>
  })}{rows.length ? null : <p>{t('plugins.noVisibleFlowsUseThis')}</p>}</>
}

function VersionDialog({ base, workspace, caps, version, versions, references, edit, onSelect, onCopy, onClose }: {
  base: string
  workspace: string
  caps: PanelProps['caps']
  version: Version
  versions: Version[]
  references?: Reference[]
  edit: boolean
  onSelect: (id: string) => void
  onCopy: () => void
  onClose: () => void
}) {
  const siblings = versions.filter((v) => v.templateId === version.templateId).sort((a, b) => compareVersions(b.version, a.version))
  const [compare, diff] = useState('')
  const old = siblings.find((v) => v.versionId === compare && v.versionId !== version.versionId)
  const { act, status, pending } = useAction(base)
  const { ask, dialog } = useAsk()
  return <Dialog title={t('plugins.pluginTemplate', { displayName: version.displayName })} busy={pending} onClose={onClose}>
    <div className="wide">
      {status}
      <div className="field-pair">
        <label>{t('plugins.version')}<select value={version.versionId} onChange={(e) => onSelect(e.target.value)}>
          {siblings.map((v) => <option key={v.versionId} value={v.versionId}>{v.version}{v.status === 'published' ? '' : t('plugins.disabled')}</option>)}
        </select></label>
        {siblings.length > 1 ? <label>{t('plugins.compareWithAnotherVersion')}<select value={old ? compare : ''} onChange={(e) => diff(e.target.value)}>
          <option value="">{t('plugins.dontCompare')}</option>
          {siblings.filter((v) => v !== version).map((v) => <option key={v.versionId} value={v.versionId}>{v.version}</option>)}
        </select></label> : null}
      </div>
      {old ? <pre aria-label={t('plugins.versionDifferences')}>{lineDiff(old.yaml, version.yaml).map((line, i) => line.type === 'same' ? null
        : <div key={i}>{line.type === 'del' ? <del>− {line.text}</del> : <ins>{t('plugins.addedLine', { textText: line.text })}</ins>}</div>)}</pre>
        : <pre aria-label="YAML" tabIndex={0}>{version.yaml}</pre>}
      <h3>{t('plugins.formPreview')}</h3>
      <Preview schema={version.schema} />
      <h3>{t('plugins.flowsUsingThisVersion')}</h3>
      {references ? <References workspace={workspace} rows={references} /> : <p>{t('common.loading')}</p>}
      <footer>
        {caps.manage && version.status === 'published' ? <button type="button" className="danger" onClick={() =>
          act(() => changeState(ask, t('plugins.disable', { displayName: version.displayName, version: version.version }), base + '/versions/' + enc(version.versionId) + '/disable', version.revision ?? 0))}>{t('plugins.disableVersion')}</button> : null}
        {edit ? <button type="button" onClick={onCopy}>{t('plugins.copyAsNewVersion')}</button> : null}
        <button type="button" onClick={closeDialog}>{t('common.close')}</button>
      </footer>
      {dialog}
    </div>
  </Dialog>
}

/** 以最長共同子序列比對，避免插入一行後全文都被視為變更。 */
function lineDiff(before: string, after: string) {
  const a = before.split('\n'), b = after.split('\n')
  const size = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0))
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      size[i][j] = a[i] === b[j] ? size[i + 1][j + 1] + 1 : Math.max(size[i + 1][j], size[i][j + 1])
  const out: { type: 'same' | 'del' | 'ins'; text: string }[] = []
  let i = 0, j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) out.push({ type: 'same', text: a[i++] }), j++
    else if (j >= b.length || (i < a.length && size[i + 1][j] >= size[i][j + 1])) out.push({ type: 'del', text: a[i++] })
    else out.push({ type: 'ins', text: b[j++] })
  }
  return out
}

function Preview({ schema }: { schema: Schema }) {
  const [values, change] = useState<Values>({})
  return <div className="preview">
    {Object.keys(schema.parameters ?? {}).length ? <Fields schema={schema} values={values} change={change} preview /> : <p>{t('plugins.thisComponentHasNoAdjustable')}</p>}
  </div>
}

const starter = (name: string, image: string) => `apiVersion: husky/v1
kind: Plugin
metadata:
  name: ${JSON.stringify(name)}
  displayName: ${JSON.stringify(name)}
  category: custom
  version: "1.0.0"
runtime:
  imageId: ${image}
  command: []
  args: []
  timeoutSeconds: 600
  cpuMillis: 1000
  memoryMiB: 512
  scratchMiB: 256
inputs:
  source: none
  artifacts: none
  upstream: []
parameters: {}
completion:
  successExitCodes: [0]
outputs: []
connections: []
`

function DraftDialog({ base, manage, work, saved, onChange, onSaved, onClose }: {
  base: string
  manage: boolean
  work: Draft
  saved: Draft
  onChange: (d: Draft) => void
  onSaved: (d: Draft) => void
  onClose: () => void
}) {
  const images = useList<Image>(base, '/images')
  const [schema, preview] = useState<Schema>()
  const [problem, setProblem] = useState<ReactNode>()
  const { act, pending, status, clear } = useAction(base)
  const dirty = !work.id || work.yaml !== saved.yaml || work.name !== saved.name
  const change = (next: Partial<Draft>) => {
    preview(undefined)
    setProblem(undefined)
    onChange({ ...work, ...next })
  }
  async function save() {
    const next = work.id
      ? { ...work, revision: (await write<Draft>(base + '/drafts/' + enc(work.id), { yaml: work.yaml, expectedRevision: work.revision }, 'PUT')).revision }
      : await write<{ draftId: string; templateId: string; revision: number }>(base + '/templates',
        { name: work.name, yaml: work.yaml, templateId: work.templateId || undefined })
        .then((d) => ({ ...work, id: d.draftId, templateId: d.templateId, revision: d.revision }))
    onChange(next)
    onSaved(next)
    return next
  }
  function submit(action: 'save' | 'validate' | 'test' | 'publish', form: HTMLElement | null) {
    setProblem(undefined)
    void act(async () => {
      // 驗證與試跑使用已儲存的草稿，有變更時先儲存。
      const draft = dirty ? await save() : work
      if (action === 'save') return live(() => t('plugins.draftSaved'))
      const res = await write<{ schema?: Schema; errors?: unknown[]; testRunId?: string; versionId?: string }>(
        base + '/drafts/' + enc(draft.id) + '/' + action, { yaml: draft.yaml, expectedRevision: draft.revision })
      if (res.errors?.length) return <Details open title={t('plugins.fixFields')} data={res.errors} />
      if (res.testRunId) return <TestResult base={base} id={res.testRunId} />
      if (action === 'publish') {
        onChange(empty)
        onSaved(empty)
        form?.closest('dialog')?.close()
        return live(() => t('plugins.published'))
      }
      preview(res.schema)
      return live(() => t('plugins.checkPassed'))
    })
  }
  const image = yamlValue(work.yaml, 'imageId') ?? ''
  const approved = images.data?.filter((i) => i.status === 'approved') ?? []
  return <Dialog title={t('plugins.pluginTemplate', { displayName: yamlValue(work.yaml, 'displayName') || work.name || t('plugins.createComponent') })} busy={pending} onClose={onClose}>
    <form className="wide" onSubmit={(e) => {
      e.preventDefault()
      submit(manage ? 'publish' : 'save', e.currentTarget)
    }}>
      <p>{t('plugins.publishingCreatesNewComponentVersion')}</p>
      <Failure error={images.error} />
      <fieldset disabled={pending}>
        <div className="field-pair">
          <label>{t('plugins.componentName')}<input required autoComplete="off" value={work.name} disabled={!!work.templateId}
            placeholder={t('plugins.eGVulnerabilityScan')} onChange={(e) => change({ name: e.target.value })} /></label>
          <label>{t('plugins.availableImages')}<select value={approved.some((i) => i.id === image) ? image : ''} disabled={!work.name} onChange={(e) => {
            const id = JSON.stringify(e.target.value)
            if (work.yaml && !/^ +imageId:.*$/m.test(work.yaml)) return setProblem(live(() => t('plugins.enterImageidUnderRuntime', { id })))
            change({ yaml: work.yaml ? work.yaml.replace(/^( +imageId:).*$/m, (_, head: string) => `${head} ${id}`) : starter(work.name, id) })
          }}>
            <option value="" disabled>{work.name ? t('plugins.selectApprovedImage') : t('plugins.enterComponentNameFirst')}</option>
            {approved.map((i) => <option key={i.id} value={i.id}>{imageName(i.name)}</option>)}
          </select></label>
        </div>
        {problem ? <p className="message warn" role="alert">{problem}</p> : null}
        <label>YAML<textarea required className="code" rows={16} spellCheck={false} value={work.yaml}
          onChange={(e) => change({ yaml: e.target.value })} /></label>
        {status}
        {schema ? <><h3>{t('plugins.formPreview')}</h3><Preview schema={schema} /></> : null}
        <footer>
          <button type="button" className="danger" disabled={!dirty} onClick={() => {
            onChange(saved)
            preview(undefined)
            clear()
          }}>{t('plugins.restore')}</button>
          <button type="button" disabled={!work.name || !work.yaml} onClick={(e) => submit('validate', e.currentTarget)}>{t('plugins.checkAndPreview')}</button>
          <button type="button" disabled={!work.name || !work.yaml} onClick={(e) => submit('test', e.currentTarget)}>{t('plugins.isolatedTestRun')}</button>
          <button type="button" className={manage ? '' : 'primary'} disabled={!dirty || !work.name || !work.yaml} onClick={(e) => submit('save', e.currentTarget)}>{t('plugins.saveDraft')}</button>
          {manage ? <button className="primary" disabled={!work.name || !work.yaml}>{t('plugins.publishVersion')}</button> : null}
        </footer>
      </fieldset>
    </form>
  </Dialog>
}

function Destination({ workspace, version }: { workspace: string; version: string }) {
  const { boards } = useWorkspace()
  const [board, set] = useState(boards.length === 1 ? boards[0].id : '')
  const q = useQuery({ ...queries.lines(workspace, board), enabled: !!board })
  return <>
    <label>{t('plugins.destinationService')}<select value={board} onChange={(e) => set(e.target.value)}>
      <option value="" disabled>{t('common.selectOption')}</option>
      {boards.map((b) => <option value={b.id} key={b.id}>{boardName(b)}</option>)}
    </select></label>
    <Failure error={q.error} />
    {q.data?.lines.map((l) => <div key={l.id}>
      <h3>{l.name}</h3>
      <div className="actions">{l.stages.filter((s) => s.kind !== 'tracking').map((s) => <Link className="button" key={s.id}
        to={boardUrl(workspace, board) + '/plugins/flows?' + new URLSearchParams({ line: l.id, stage: s.id, version })}>{s.name}</Link>)}</div>
    </div>)}
    <p>{t('plugins.afterYouSelectStageFlow')}</p>
  </>
}
