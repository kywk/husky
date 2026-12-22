import { newId } from './api'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { queries } from '../queries'
import { workspaceUrl } from '../routes'
import { ApiError } from '../api'
import {
  scope,
  enc,
  useRead,
  useList,
  write,
  type Step,
  type Version,
  type Flow,
  type PanelProps,
  type Values,
} from './api'
import { triggers, draftKey, flowPath } from './Summary'
import { Details, Failure, Fields, TestResult, useAction } from './Shared'
export function Editor(props: PanelProps) {
  const { workspace, board, base } = props
  const lines = useQuery(queries.lines(workspace, board!))
  const [params, set] = useSearchParams()
  const options = lines.data?.lines ?? []
  const line = options.find((l) => l.id === params.get('line')) ?? (!params.has('line') ? options[0] : undefined)
  const stages = line?.stages.filter((s) => s.kind !== 'tracking') ?? []
  const stage = stages.find((s) => s.id === params.get('stage')) ?? (!params.has('stage') ? stages[0] : undefined)
  const path = flowPath(line?.id ?? '', stage?.id ?? '')
  const q = useRead<Flow>(base, path, !!stage)
  const versions = useList<Version>(scope(workspace), '/templates')
  if (lines.error || versions.error) return <Failure error={lines.error || versions.error} />
  return (
    <>
      <div className="row">
        <h2>後續流程</h2>
        <label>
          發佈線
          <select value={line?.id ?? ''} onChange={(e) => set({ line: e.target.value })}>
            <option value="" disabled>
              選擇發佈線
            </option>
            {options.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </select>
        </label>
        {stages.map((s) => (
          <button aria-pressed={s === stage} key={s.id} onClick={() => set({ line: line!.id, stage: s.id })}>
            {s.name}
          </button>
        ))}
      </div>
      {!stage && !lines.isPending && <p>請選擇可部署階段</p>}
      {q.error ? (
        <Failure error={q.error} />
      ) : (
        stage &&
        q.data &&
        versions.data && <Canvas key={path} {...props} path={path} saved={q.data} versions={versions.data} />
      )}
    </>
  )
}
type CanvasProps = PanelProps & { path: string; saved: Flow; versions: Version[] }
function Canvas({ base, path, saved, versions, caps, workspace }: CanvasProps) {
  const client = useQueryClient()
  const draft = draftKey(base, path)
  // Controlled inputs need synchronous updates. Keep an independent copy for tab navigation.
  const [local, setLocal] = useState(() => client.getQueryData<Flow>(draft))
  const [params, route] = useSearchParams()
  const requested = versions.find((v) => v.status === 'published' && v.versionId === params.get('version'))
  const dirty = !!local && caps.edit
  const f = dirty ? local! : saved
  const groups = f.groups ?? []
  const [selected, select] = useState('')
  const [search, filter] = useState('')
  const [warning, warn] = useState('')
  const action = useAction(base)
  const update = (change: Partial<Flow>) => {
    if (!caps.edit) return
    const next = { ...f, ...change }
    setLocal(next)
    client.setQueryData(draft, next)
  }
  const reset = () => {
    setLocal(undefined)
    client.removeQueries({ queryKey: draft, exact: true })
    warn('')
  }
  const index = groups.findIndex((g) => g.steps.some((s) => s.id === selected))
  const step = groups[index]?.steps.find((s) => s.id === selected)
  const version = (s: Step) => versions.find((v) => v.versionId === s.versionId)
  const available = versions.filter((v) => v.status === 'published')
  function arrange(next: Flow['groups']) {
    const preceding = new Map<string, Step>()
    for (const g of next) {
      for (const s of g.steps)
        if (
          s.bindings?.some(
            (b) =>
              !preceding.has(b.stepId) ||
              !version(preceding.get(b.stepId)!)?.schema.outputs?.some(
                (o) =>
                  o.name === b.output &&
                  version(s)?.schema.inputs?.upstream?.some(
                    (i) => i.name === b.input && i.mediaType === o.mediaType,
                  ),
              ),
          )
        ) {
          warn('請先解除下游 ' + s.id + ' 的輸入引用')
          return false
        }
      for (const s of g.steps) if (s.enabled) preceding.set(s.id, s)
    }
    warn('')
    update({ groups: next.filter((g) => g.steps.length) })
    return true
  }
  function reorder(from: number, to: number) {
    const next = [...groups]
    next.splice(to, 0, ...next.splice(from, 1))
    arrange(next)
  }
  function place(s: Step, target: number) {
    const next = groups.map((g) => ({ ...g, steps: g.steps.filter((x) => x.id !== s.id) }))
    if (target === groups.length) next.push({ id: newId(), steps: [] })
    if (target >= 0) {
      const pos = groups[target]?.steps.findIndex((x) => x.id === s.id) ?? -1
      next[target].steps.splice(pos < 0 ? next[target].steps.length : pos, 0, s)
    }
    if (arrange(next)) select(target < 0 ? '' : s.id)
  }
  function add(id: string, target = groups.length) {
    if (!caps.edit || !available.some((v) => v.versionId === id)) return
    place({ id: newId(), versionId: id, enabled: true, overrides: {}, onError: 'continue' }, target)
  }
  function submit(command: string) {
    void action.act(async () => {
      const { source, artifacts, trigger, enabled, topologyRevision, defaultsRevision, revision } = f
      const payload = {
        source,
        artifacts: artifacts?.job || artifacts?.paths?.length ? artifacts : undefined,
        trigger,
        enabled,
        topologyRevision,
        defaultsRevision,
        expectedRevision: revision,
        groups: groups.map(({ id, steps }) => ({
          id,
          steps: steps.map(({ id, versionId, enabled, overrides, onError, bindings }) => ({
            id,
            versionId,
            enabled,
            overrides,
            onError,
            bindings,
          })),
        })),
      }
      const res = await write<{ testRunId?: string; errors?: unknown[] }>(
        base + path + command,
        payload,
        command ? 'POST' : 'PUT',
      )
      if (res.errors?.length) return <Details open title="請修正流程" data={res.errors} />
      if (res.testRunId) return <TestResult base={scope(workspace)} id={res.testRunId} />
      if (!command) {
        reset()
        return '已儲存，僅套用於後續新事件'
      }
      return '驗證通過'
    })
  }
  const drop = (target: number) => ({
    onDragOver: (e: React.DragEvent) => e.preventDefault(),
    onDrop: (e: React.DragEvent) => {
      e.preventDefault()
      if (action.pending || !caps.edit) return
      const s = groups.flatMap((g) => g.steps).find((x) => x.id === e.dataTransfer.getData('step'))
      if (s) place(s, target)
      else add(e.dataTransfer.getData('version'), target)
    },
  })
  return (
    <>
      {requested && caps.edit && (
        <button
          disabled={action.pending}
          onClick={() => {
            add(requested.versionId)
            params.delete('version')
            route(params, { replace: true })
          }}
        >
          確認加入 {requested.displayName} · {requested.version} 至目前階段草稿
        </button>
      )}
      {action.status}
      {warning && <p role="alert">{warning}</p>}
      {action.error instanceof ApiError && action.error.status === 409 && (
        <div>
          <button onClick={() => client.invalidateQueries({ queryKey: [...draft.slice(1)] })}>重讀目前設定</button>
          <Details title="伺服器版本" data={saved} />
          <Details title="我的草稿" data={f} />
          <button
            onClick={() =>
              update({
                revision: saved.revision,
                topologyRevision: saved.topologyRevision,
                defaultsRevision: saved.defaultsRevision,
              })
            }
          >
            保留草稿，採用最新修訂後重新檢查
          </button>
        </div>
      )}
      <fieldset disabled={!caps.edit || action.pending}>
        <div className="row">
          <label>
            <input type="checkbox" checked={!!f.enabled} onChange={(e) => update({ enabled: e.target.checked })} />{' '}
            啟用流程
          </label>
          <label>
            觸發條件
            <select value={f.trigger} onChange={(e) => update({ trigger: e.target.value })}>
              {Object.entries(triggers).map(([v, t]) => (
                <option value={v} key={v}>
                  {t}
                </option>
              ))}
            </select>
          </label>
          <label>
            原始碼
            <select value={f.source?.mode} onChange={(e) => update({ source: { mode: e.target.value } })}>
              <option value="sha">當次 SHA</option>
              <option value="prepared">核准腳本</option>
              <option value="none">不取得</option>
            </select>
          </label>
          {f.source?.mode === 'prepared' && (
            <label>
              腳本版本
              <input
                value={f.source.scriptVersionId ?? ''}
                onChange={(e) => update({ source: { mode: 'prepared', scriptVersionId: e.target.value } })}
              />
            </label>
          )}
          <label>
            最終產物 Job
            <input
              value={f.artifacts?.job ?? ''}
              onChange={(e) => update({ artifacts: { job: e.target.value, paths: f.artifacts?.paths ?? [] } })}
            />
          </label>
          <label>
            路徑（逗號分隔）
            <input
              value={f.artifacts?.paths?.join(',') ?? ''}
              onChange={(e) =>
                update({
                  artifacts: {
                    job: f.artifacts?.job ?? '',
                    paths: e.target.value ? e.target.value.split(',') : [],
                  },
                })
              }
            />
          </label>
          {dirty && <button onClick={reset}>捨棄未儲存草稿</button>}
          <button onClick={() => submit('/validate')}>檢查</button>
          <button onClick={() => submit('/test')}>隔離試跑（無外送）</button>
          <button className="primary" onClick={() => submit('')}>
            儲存流程
          </button>
        </div>
      </fieldset>
      <div className="canvas">
        <article>
          <h3>元件庫</h3>
          <input placeholder="搜尋元件" value={search} onChange={(e) => filter(e.target.value)} />
          {available
            .filter((v) => (v.displayName + v.category).includes(search))
            .map((v) => (
              <button
                key={v.versionId}
                disabled={!caps.edit || action.pending}
                draggable
                onDragStart={(e) => e.dataTransfer.setData('version', v.versionId)}
                onClick={() => add(v.versionId)}
              >
                ＋ {v.displayName} · {v.version}
              </button>
            ))}
          <Link to={workspaceUrl(workspace) + '/plugins/templates'}>管理元件庫 ↗</Link>
        </article>
        <div className="stack">
          <h3>流程畫布 · 同組平行，跨組循序</h3>
          {groups.map((g, i) => (
            <article key={g.id} {...drop(i)}>
              <div className="row">
                <h3>第 {i + 1} 組</h3>
                {caps.edit && (
                  <>
                    <button disabled={!i || action.pending} onClick={() => reorder(i, i - 1)}>
                      上移
                    </button>
                    <button disabled={i === groups.length - 1 || action.pending} onClick={() => reorder(i, i + 1)}>
                      下移
                    </button>
                  </>
                )}
              </div>
              <div className="row">
                {g.steps.map((s) => (
                  <button
                    key={s.id}
                    aria-pressed={selected === s.id}
                    draggable={caps.edit}
                    onDragStart={(e) => e.dataTransfer.setData('step', s.id)}
                    onClick={() => select(s.id)}
                  >
                    {version(s)?.displayName ?? s.versionId} · {s.id.slice(0, 6)}
                    {!s.enabled ? '（停用）' : ''}
                  </button>
                ))}
              </div>
              <select
                aria-label={'平行加入第' + (i + 1) + '組'}
                disabled={!caps.edit || action.pending}
                value=""
                onChange={(e) => add(e.target.value, i)}
              >
                <option disabled value="">
                  ＋ 平行加入
                </option>
                {available.map((v) => (
                  <option key={v.versionId} value={v.versionId}>
                    {v.displayName} · {v.version}
                  </option>
                ))}
              </select>
            </article>
          ))}
          <div {...drop(groups.length)} className="box">
            <select
              aria-label="新增下一組"
              disabled={!caps.edit || action.pending}
              value=""
              onChange={(e) => add(e.target.value)}
            >
              <option value="" disabled>
                ＋ 新增下一組
              </option>
              {available.map((v) => (
                <option key={v.versionId} value={v.versionId}>
                  {v.displayName} · {v.version}
                </option>
              ))}
            </select>
          </div>
        </div>
        {step ? (
          <fieldset disabled={!caps.edit || action.pending}>
            <h3>元件設定 · {step.id.slice(0, 6)}</h3>
            <label>
              <input
                type="checkbox"
                checked={step.enabled}
                onChange={(e) => place({ ...step, enabled: e.target.checked }, index)}
              />{' '}
              啟用
            </label>
            <label>
              移動元件
              <select value={index} onChange={(e) => place(step, Number(e.target.value))}>
                {groups.map((g, i) => (
                  <option key={g.id} value={i}>
                    第 {i + 1} 組
                  </option>
                ))}
                <option value={groups.length}>新增下一組</option>
              </select>
            </label>
            <div className="row">
              <button onClick={() => place({ ...step, id: newId() }, index)}>複製</button>
              <button onClick={() => place(step, -1)}>移除</button>
            </div>
            <label>
              異常策略
              <select value={step.onError} onChange={(e) => place({ ...step, onError: e.target.value }, index)}>
                <option value="continue">警告並繼續</option>
                <option value="stop">停止後續組</option>
              </select>
            </label>
            <label>
              版本
              <select
                value={step.versionId}
                onChange={(e) => place({ ...step, versionId: e.target.value, overrides: {}, bindings: [] }, index)}
              >
                {versions
                  .filter((v) => v.templateId === version(step)?.templateId)
                  .map((v) => (
                    <option key={v.versionId} value={v.versionId} disabled={v.status !== 'published'}>
                      {v.displayName} · {v.version} · {v.status}
                    </option>
                  ))}
              </select>
            </label>
            {version(step) && (
              <Parameters
                key={step.versionId}
                base={base}
                v={version(step)!}
                s={step}
                change={(s) => place(s, index)}
              />
            )}
            {version(step)?.schema.inputs?.upstream?.map((port) => {
              const choices = groups.slice(0, index).flatMap((g) =>
                g.steps
                  .filter((s) => s.enabled)
                  .flatMap(
                    (s) =>
                      version(s)
                        ?.schema.outputs?.filter((o) => o.mediaType === port.mediaType)
                        .map((o) => ({ input: port.name, stepId: s.id, output: o.name })) ?? [],
                  ),
              )
              const bindings = step.bindings ?? []
              return (
                <label key={port.name}>
                  {port.name} {port.required ? '必填' : '選用'}
                  <select
                    value={choices.findIndex((c) =>
                      bindings.some((b) => b.input === c.input && b.stepId === c.stepId && b.output === c.output),
                    )}
                    onChange={(e) => {
                      const b = choices[Number(e.target.value)]
                      place(
                        {
                          ...step,
                          bindings: [...bindings.filter((b) => b.input !== port.name), ...(b ? [b] : [])],
                        },
                        index,
                      )
                    }}
                  >
                    <option value={-1}>未繫結</option>
                    {choices.map((c, i) => (
                      <option key={i} value={i}>
                        {c.stepId.slice(0, 6)} / {c.output}
                      </option>
                    ))}
                  </select>
                </label>
              )
            })}
          </fieldset>
        ) : (
          <article>選取元件以調整設定。</article>
        )}
      </div>
    </>
  )
}
function Parameters({ base, v, s, change }: { base: string; v: Version; s: Step; change: (s: Step) => void }) {
  const path = '/defaults/' + enc(v.versionId)
  const q = useRead<{ revision: number; overrides: Values }>(base, path)
  const [local, set] = useState<Values>()
  const a = useAction(base)
  if (q.error) return <Failure error={q.error} />
  if (!q.data) return null
  return (
    <>
      <Details title="輸入需求" data={v.schema.inputs} />
      <Fields
        schema={v.schema}
        defaults={q.data.overrides}
        values={s.overrides ?? {}}
        change={(overrides) => change({ ...s, overrides })}
      />
      <details>
        <summary>修改看板預設</summary>
        <Fields schema={v.schema} values={local ?? q.data.overrides ?? {}} change={set} />
        {a.status}
        <button
          disabled={!local || a.pending}
          onClick={() =>
            a.act(async () => {
              await write(base + path, { expectedRevision: q.data?.revision, overrides: local }, 'PUT')
              set(undefined)
              return '已更新看板預設'
            })
          }
        >
          儲存看板預設
        </button>
      </details>
    </>
  )
}
