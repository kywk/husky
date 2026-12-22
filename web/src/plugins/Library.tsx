import { useQuery } from '@tanstack/react-query'
import { queries } from '../queries'
import { useWorkspace, boardName } from '../routes'
import { useState } from 'react'
import { Link } from 'react-router'
import { boardUrl } from '../routes'
import { enc, useList, write, type Version, type PanelProps, type Schema, type Values } from './api'
import { Details, Fields, Failure, TestResult, useAction, changeState } from './Shared'

interface Draft {
  id: string
  templateId: string
  name: string
  yaml: string
  revision: number
}
const empty = { id: '', templateId: '', name: '', yaml: '', revision: 0 }
export function Library({ base, workspace, caps }: PanelProps) {
  const versions = useList<Version>(base, '/templates')
  const edit = caps.develop || caps.manage
  const drafts = useList<Draft>(base, '/drafts', edit)
  const images = useList<{ id: string; name: string; status: string }>(base, '/images', edit)
  const [choice, select] = useState<Version>()
  const selected = versions.data?.find((v) => v.versionId === choice?.versionId)
  const [draft, set] = useState<Draft>(empty)
  const [schema, preview] = useState<Schema>()
  const [values, change] = useState<Values>({})
  const [search, filter] = useState('')
  const [compare, diff] = useState('')
  const { act, pending, status } = useAction(base)
  const id = selected?.versionId || ''
  const refs = useList<{ boardId: string; lineId: string; stageId: string }>(
    base,
    '/versions/' + enc(id) + '/references',
    !!id,
  )
  function load(d: Draft, v?: Version) {
    select(v)
    set(d)
    preview(v?.schema)
    change({})
    diff('')
  }
  function submit(action: string) {
    void act(async () => {
      const body = { yaml: draft.yaml, expectedRevision: draft.revision }
      if (!draft.id) {
        const created = await write<{ draftId: string; templateId: string; revision: number }>(
          base + '/templates',
          { name: draft.name, yaml: draft.yaml, templateId: draft.templateId || undefined },
        )
        set({ ...draft, ...created, id: created.draftId })
        return '已建立草稿'
      }
      const path = base + '/drafts/' + enc(draft.id)
      if (!action) {
        const saved = await write<Draft>(path, body, 'PUT')
        set({ ...draft, revision: saved.revision })
        return '已儲存草稿'
      }
      const res = await write<{ schema?: Schema; errors?: unknown[]; testRunId?: string; versionId?: string }>(
        path + '/' + action,
        body,
      )
      if (res.errors?.length) return <Details open title="請修正欄位" data={res.errors} />
      if (res.testRunId) return <TestResult base={base} id={res.testRunId} />
      if (action === 'publish') {
        load(empty)
        return '已發布 ' + res.versionId
      }
      preview(res.schema)
      change({})
      return '驗證通過'
    })
  }
  if (versions.error || drafts.error) return <Failure error={versions.error || drafts.error} />
  const options = versions.data ?? []
  const old = options.find((v) => v.versionId === compare)
  return (
    <div className="split">
      <article>
        <h2>外掛元件庫</h2>
        <input placeholder="搜尋分類、名稱、版本或狀態" value={search} onChange={(e) => filter(e.target.value)} />
        <Failure error={versions.error} />
        {!versions.error && options.length === 0 && <p>{versions.isPending ? '載入中…' : '尚無已發布版本'}</p>}
        {!versions.error &&
          options
            .filter((v) => [v.category, v.displayName, v.name, v.status, v.version].join(' ').includes(search))
            .map((v) => (
              <button
                key={v.versionId}
                aria-pressed={id === v.versionId}
                onClick={() => load({ ...empty, templateId: v.templateId, name: v.name, yaml: v.yaml }, v)}
              >
                {v.displayName} · {v.version} · {v.status}
              </button>
            ))}
        {edit && (
          <>
            <h3>草稿</h3>
            <button onClick={() => load(empty)}>＋ 建立元件</button>
            <Failure error={drafts.error} />
            {!drafts.error &&
              drafts.data?.map((d) => (
                <button key={d.id} onClick={() => load(d)}>
                  {d.name || d.id} · r{d.revision}
                </button>
              ))}
          </>
        )}
      </article>
      <fieldset disabled={pending}>
        {status}
        {selected ? (
          <>
            <h2>
              {selected.displayName} · {selected.version}
            </h2>
            <div className="row">
              {edit && <button onClick={() => load(draft)}>複製為新版本</button>}
              {caps.manage && selected.status === 'published' && (
                <button
                  onClick={() =>
                    act(() => changeState(base + '/versions/' + enc(id) + '/disable', selected.revision ?? 0))
                  }
                >
                  停用版本
                </button>
              )}
            </div>
            {selected.status === 'published' && <Destination workspace={workspace} version={id} />}
            <h3>引用階段</h3>
            <Failure error={refs.error} />
            {!refs.error &&
              refs.data?.map((r, i) => (
                <Link
                  key={i}
                  to={
                    boardUrl(workspace, r.boardId) +
                    '/plugins/flows?' +
                    new URLSearchParams({ line: r.lineId, stage: r.stageId })
                  }
                >
                  {r.boardId} / {r.lineId} / {r.stageId}
                </Link>
              ))}
            {refs.data?.length === 0 && '沒有可見引用'}
            <label>
              版本差異
              <select value={compare} onChange={(e) => diff(e.target.value)}>
                <option value="">選擇比較版本</option>
                {options
                  .filter((v) => v.templateId === selected.templateId && v.versionId !== id)
                  .map((v) => (
                    <option value={v.versionId} key={v.versionId}>
                      {v.version}
                    </option>
                  ))}
              </select>
            </label>
            {old && (
              <pre>
                {old.yaml.split('\n').map((line, i) =>
                  line === draft.yaml.split('\n')[i] ? null : (
                    <div key={i}>
                      <del>− {line}</del>
                    </div>
                  ),
                )}
                {draft.yaml.split('\n').map((line, i) =>
                  line === old.yaml.split('\n')[i] ? null : (
                    <div key={i}>
                      <ins>＋ {line}</ins>
                    </div>
                  ),
                )}
              </pre>
            )}
          </>
        ) : edit ? (
          <label>
            元件名稱
            <input
              value={draft.name}
              disabled={!!draft.templateId}
              onChange={(e) => set({ ...draft, name: e.target.value })}
            />
          </label>
        ) : (
          <p>請選擇版本</p>
        )}
        {!selected && edit && (
          <label>
            選用已核准映像檔
            <select
              value=""
              disabled={!draft.name}
              onChange={(e) => {
                const image = JSON.stringify(e.target.value)
                const yaml = draft.yaml
                if (yaml && !/^ +imageId:.*$/m.test(yaml)) {
                  alert('請在 runtime 中填入 imageId ' + image)
                  return
                }
                set({
                  ...draft,
                  yaml: yaml
                    ? yaml.replace(/^ +imageId:.*$/m, (line) => line.split(':')[0] + ': ' + image)
                    : `apiVersion: husky/v1
kind: Plugin
metadata:
  name: ${JSON.stringify(draft.name)}
  displayName: ${JSON.stringify(draft.name)}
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
`,
                })
                preview(undefined)
              }}
            >
              <option value="" disabled>
                選擇映像檔後，請確認 command
              </option>
              {!images.error &&
                images.data
                  ?.filter((i) => i.status === 'approved')
                  .map((i) => (
                    <option key={i.id} value={i.id}>
                      {i.name} · {i.id}
                    </option>
                  ))}
            </select>
          </label>
        )}
        {(selected || edit) && (
          <label>
            YAML
            <textarea
              rows={17}
              spellCheck={false}
              readOnly={!!selected}
              value={draft.yaml}
              onChange={(e) => {
                set({ ...draft, yaml: e.target.value })
                preview(undefined)
              }}
            />
          </label>
        )}
        {edit && !selected && (
          <div className="row">
            <button className="primary" disabled={!draft.name || !draft.yaml} onClick={() => submit('')}>
              儲存草稿
            </button>
            {draft.id && (
              <>
                <button onClick={() => submit('validate')}>驗證與預覽</button>
                <button onClick={() => submit('test')}>隔離試跑（無外送）</button>
                {caps.manage && <button onClick={() => submit('publish')}>發布版本</button>}
              </>
            )}
          </div>
        )}
        {schema && (
          <>
            <h3>表單預覽</h3>
            <Fields schema={schema} values={values} change={change} preview />
            <Details title="輸入與執行需求" data={schema} />
          </>
        )}
      </fieldset>
    </div>
  )
}
function Destination({ workspace, version }: { workspace: string; version: string }) {
  const { boards } = useWorkspace()
  const [board, set] = useState('')
  const q = useQuery({ ...queries.lines(workspace, board), enabled: !!board })
  return (
    <details>
      <summary>加入指定服務的階段草稿</summary>
      <label>
        目的看板
        <select value={board} onChange={(e) => set(e.target.value)}>
          <option value="">請選擇</option>
          {boards.map((b) => (
            <option value={b.id} key={b.id}>
              {boardName(b)}
            </option>
          ))}
        </select>
      </label>
      <Failure error={q.error} />
      {!q.error &&
        q.data?.lines.map((l) => (
          <div className="row" key={l.id}>
            {l.name}
            {l.stages
              .filter((s) => s.kind !== 'tracking')
              .map((s) => (
                <Link
                  key={s.id}
                  to={
                    boardUrl(workspace, board) +
                    '/plugins/flows?' +
                    new URLSearchParams({ line: l.id, stage: s.id, version })
                  }
                >
                  {s.name}
                </Link>
              ))}
          </div>
        ))}
    </details>
  )
}
