import { useState } from 'react'
import { Link } from 'react-router'
import { useWorkspace, boardName, workspaceUrl } from '../routes'
import { Dialog, Loading, Time } from '../ui'
import { enc, useList, useRead, write, type PanelProps } from './api'
import { runnerStates, type Runner } from './Assets'
import { bytes, changeState, closeDialog, Details, Failure, Heading, Pill, SearchBox, Table, useAction, useAsk } from './Shared'

type Policy = { revision: number; quotaBytes: number; timeZone?: string } & Record<string, number | string>
interface Usage {
  workspaceId: string
  usedBytes: number
  reservedBytes: number
  quotaBytes: number
  imageBytes?: number
  sourceBytes?: number
  outputBytes?: number
  logBytes?: number
}
interface Resource {
  kind: string
  id: string
  sizeBytes: number
  reason: string
}
interface Preview {
  previewId: string
  reclaimableBytes: number
  included: Resource[]
  excluded: Resource[]
}
interface Audit {
  id: number
  actor: string
  resource: string
  createdAt: string
}
const gib = 1024 ** 3
const days: Record<string, string> = {
  imageDays: '未引用映像檔（天）',
  imageVersions: '至少保留版本數',
  outputDays: '外掛輸出（天）',
  logDays: '執行紀錄 Log（天）',
}
const resources: Record<string, string> = { image: '映像檔', output: '外掛輸出', log: '執行 Log', source: '原始碼快取' }
const reasons: Record<string, string> = {
  locked: '已鎖定', in_use: '使用中', referenced: '仍有引用', retained: '保留期內', recent_version: '保留版本', unverified: '待核對', expired: '可清理',
}
const verbs: [RegExp, string][] = [
  [/\/flows\/[^/]+\/[^/]+\/validate$/, '檢查流程'], [/\/flows\/[^/]+\/[^/]+\/test$/, '隔離試跑流程'], [/\/flows\/[^/]+\/[^/]+\/runs$/, '手動執行外掛'],
  [/^PUT .*\/flows\//, '儲存流程'], [/^PUT .*\/defaults\//, '更新看板預設'],
  [/\/drafts\/[^/]+\/validate$/, '檢查元件草稿'], [/\/drafts\/[^/]+\/publish$/, '發布元件'], [/\/drafts\/[^/]+\/test$/, '試跑元件草稿'],
  [/^PUT .*\/drafts\//, '儲存元件草稿'], [/^POST .*\/templates$/, '建立元件草稿'], [/\/versions\/[^/]+\/disable$/, '停用元件版本'],
  [/\/images\/[^/]+\/approve$/, '核准映像檔'], [/\/images\/[^/]+\/lock$/, '變更映像檔鎖定'], [/^POST .*\/images$/, '加入映像檔'],
  [/\/credentials\/[^/]+\/revoke$/, '撤銷憑證'], [/\/credentials/, '更新憑證引用'], [/\/runner-bindings$/, '綁定 Runner'], [/\/grants$/, '更新外掛權限'],
  [/\/retention$/, '調整保留政策'], [/\/cleanup\/preview$/, '預覽清理'], [/\/cleanup\/execute$/, '執行清理'],
  [/\/runs\/[^/]+\/retry$/, '重試外掛'], [/\/runs\/[^/]+\/cancel$/, '取消執行'], [/\/runs\/[^/]+\/reconcile$/, '核對外送結果'], [/\/outputs\/[^/]+\/lock$/, '變更報告保留'],
]
const describe = (resource: string) => verbs.find(([pattern]) => pattern.test(resource))?.[1] ?? resource

export function Operations({ base, workspace, caps }: PanelProps) {
  const usage = useRead<Usage>(base, '/usage', caps.manage, 15000)
  const retention = useRead<Policy>(base, '/retention', caps.manage)
  const [panel, open] = useState<'policy' | 'platform'>()
  const [preview, set] = useState<Preview>()
  const [job, start] = useState('')
  const a = useAction(base)
  if (!caps.manage) return <p className="empty-note">你沒有儲存管理權限。</p>
  const policy = retention.data
  const u = usage.data
  const total = u ? u.usedBytes + (u.reservedBytes ?? 0) : 0
  const limited = !!u && u.quotaBytes > 0
  const percent = limited ? (100 * total) / u.quotaBytes : 0
  const parts: [string, number][] = u ? [
    ['Docker 映像檔', u.imageBytes ?? 0], ['原始碼快取', u.sourceBytes ?? 0], ['外掛輸出', u.outputBytes ?? 0],
    ['執行 Log', u.logBytes ?? 0], ['執行預留', u.reservedBytes ?? 0],
  ] : []
  const scale = limited ? u.quotaBytes : Math.max(total, 1)
  return <>
    <Heading page title="儲存與清理" note="清理只處理 Husky 保存的副本，原專案與 Registry 不受影響。">
      <Link className="button" to={workspaceUrl(workspace) + '/plugins/images'}>管理映像檔</Link>
      {caps.platform ? <button type="button" aria-haspopup="dialog" onClick={() => open('platform')}>平台總覽</button> : null}
      <button type="button" aria-haspopup="dialog" disabled={!policy} onClick={() => open('policy')}>調整政策</button>
      <button type="button" className="primary" disabled={!policy || a.pending} onClick={() => a.act(async () => {
        set(await write<Preview>(base + '/cleanup/preview', { expectedRevision: policy!.revision }))
        return null
      })}>預覽清理</button>
    </Heading>
    {a.status}
    {job ? <CleanupJob base={base} id={job} /> : null}
    {usage.error ? <Failure error={usage.error} /> : u ? <section className="card" aria-label="儲存容量">
      <h2 className="section-title">{bytes(u.usedBytes)} / {limited ? bytes(u.quotaBytes) : '未設上限'}　<Pill tone={percent >= 95 ? 'bad' : percent >= 80 ? 'warn' : 'ok'}>
        {percent >= 95 ? '暫停新增外掛資源' : percent >= 80 ? '容量警告' : '容量正常'}</Pill></h2>
      <div className="bar" role="img" aria-label={limited ? `含預留使用率 ${percent.toFixed(1)}%` : '各類用量占比'}>
        {parts.map(([name, size], i) => size ? <i key={name} data-part={i} style={{ width: `${(100 * size) / scale}%` }} /> : null)}
      </div>
      <div className="actions legend">{parts.map(([name, size], i) => <span key={name}><b data-part={i} aria-hidden="true">●</b> {name} {bytes(size)}</span>)}</div>
    </section> : <Loading label="讀取容量…" />}
    <h2 className="section-title">保留政策</h2>
    <p>達 80% 提醒，達 95% 限制新增。容器、暫存與原流程產物副本在執行結束時清除，已鎖定的項目不列入清理。</p>
    {retention.error ? <Failure error={retention.error} /> : policy ? <Table label="保留政策" columns={['資源', '設定']}>
      {Object.entries(days).filter(([k]) => k in policy).map(([k, label]) => <tr key={k}><td>{label}</td><td>{policy[k]}</td></tr>)}
      <tr><td>工作區配額</td><td>{policy.quotaBytes ? bytes(policy.quotaBytes) : '未設上限'}</td></tr>
      <tr><td>計算時區</td><td>{policy.timeZone ?? '—'}</td></tr>
    </Table> : null}
    <AuditLog base={base} />
    {panel === 'policy' && policy ? <PolicyDialog base={base} policy={policy} platform={caps.platform} onClose={() => open(undefined)} /> : null}
    {panel === 'platform' ? <Dialog title="平台總覽 · 管理員視角" onClose={() => open(undefined)}><Platform /></Dialog> : null}
    {preview && policy ? <CleanupDialog base={base} preview={preview} revision={policy.revision} onStarted={start} onClose={() => set(undefined)} /> : null}
  </>
}

function PolicyDialog({ base, policy: current, platform, onClose }: { base: string; policy: Policy; platform: boolean; onClose: () => void }) {
  const [policy] = useState(current)
  const { act, status, pending } = useAction(base)
  const quota = policy.quotaBytes / gib
  return <Dialog title="清理政策" busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const fields: Record<string, unknown> = { timeZone: String(data.get('timeZone')).trim() }
      for (const k of Object.keys(days)) if (k in policy) fields[k] = Number(data.get(k))
      const entered = Number(data.get('quota'))
      if (platform && entered !== quota) fields.quotaBytes = Math.round(entered * gib)
      void act(async () => {
        await write(base + '/retention', { ...fields, expectedRevision: policy.revision }, 'PUT')
        onClose()
        return '已儲存'
      })
    }}>
      {status}
      <fieldset disabled={pending}>
        {Object.entries(days).filter(([k]) => k in policy).map(([k, label]) => <label key={k}>{label}
          <input name={k} type="number" min={1} max={3650} required defaultValue={policy[k]} /></label>)}
        <label>工作區配額（GB）{platform ? '' : ' · 由平台管理者設定'}<input name="quota" type="number" min={0} step="any" required disabled={!platform} defaultValue={quota} /></label>
        <label>計算時區<input name="timeZone" required defaultValue={policy.timeZone} /></label>
        <footer><button type="button" onClick={closeDialog}>取消</button><button className="primary">儲存</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function ResourceTable({ label, rows }: { label: string; rows: Resource[] }) {
  return <Table label={label} columns={['項目', '大小', '狀態']}>{rows.map((r) => <tr key={r.kind + r.id}>
    <td>{resources[r.kind] ?? r.kind} <code title={r.id}>{r.id.slice(0, 12)}</code></td><td>{bytes(r.sizeBytes)}</td><td><Pill>{reasons[r.reason] ?? r.reason}</Pill></td>
  </tr>)}</Table>
}

function CleanupDialog({ base, preview, revision, onStarted, onClose }: {
  base: string
  preview: Preview
  revision: number
  onStarted: (id: string) => void
  onClose: () => void
}) {
  const { act, status, pending } = useAction(base)
  return <Dialog title="清理預覽" busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      void act(async () => {
        const res = await write<{ id?: string; operationId?: string; cleanupId?: string }>(base + '/cleanup/execute',
          { previewId: preview.previewId, expectedRevision: revision })
        onStarted(res.cleanupId || res.id || res.operationId || '')
        onClose()
        return '已送出清理'
      })
    }}>
      <p>只清理 Husky 副本，排除使用中、鎖定或仍有引用的資源。預覽有效 10 分鐘。</p>
      {status}
      {preview.included.length ? <ResourceTable label="可清理項目" rows={preview.included} /> : <p className="empty-note">沒有到期項目。</p>}
      {preview.excluded.length ? <details className="step"><summary><strong>保留 {preview.excluded.length} 項</strong></summary>
        <ResourceTable label="保留項目" rows={preview.excluded} /></details> : null}
      <footer>
        <button type="button" disabled={pending} onClick={closeDialog}>關閉</button>
        {preview.included.length ? <button className="primary" disabled={pending}>清理並釋放 {bytes(preview.reclaimableBytes)}</button> : null}
      </footer>
    </form>
  </Dialog>
}

function CleanupJob({ base, id }: { base: string; id: string }) {
  const q = useRead<{ status?: string; reclaimedBytes?: number }>(base, '/cleanup/' + enc(id), true, 5000)
  if (q.error) return <Failure error={q.error} />
  const state = q.data?.status
  return <div className="message ok" role="status"><div>
    {state === 'completed' || state === 'succeeded' ? '清理完成。' : state === 'failed' ? '清理失敗，請查看清理結果。' : '清理作業進行中。'}
    <Details title="清理結果" data={q.data} />
  </div></div>
}

function AuditLog({ base }: { base: string }) {
  const audit = useList<Audit>(base, '/audit')
  const { boards } = useWorkspace()
  const [search, filter] = useState('')
  const scopeOf = (resource: string) => {
    const board = boards.find((b) => resource.includes('/boards/' + b.id + '/'))
    return board ? boardName(board) : '工作區'
  }
  const rows = audit.data?.map((r) => ({ ...r, action: describe(r.resource), place: scopeOf(r.resource) }))
    .filter((r) => [r.action, r.place, r.actor, r.resource].join(' ').toLowerCase().includes(search.toLowerCase()))
  return <>
    <h2 className="section-title">稽核紀錄</h2>
    <SearchBox label="搜尋操作、服務或操作者" value={search} onChange={filter} />
    {audit.error ? <Failure error={audit.error} /> : <Table label="稽核紀錄" columns={['時間', '操作', '範圍', '操作者']}>
      {rows?.map((r) => <tr key={r.id}><td><Time value={r.createdAt} /></td><td title={r.resource}>{r.action}</td><td>{r.place}</td><td>{r.actor}</td></tr>)}
      {rows?.length ? null : <tr><td colSpan={4}>{audit.isPending ? '讀取中…' : '沒有符合的紀錄。'}</td></tr>}
    </Table>}
  </>
}

function Platform() {
  const base = '/platform/plugins'
  const { workspace } = useWorkspace()
  const usage = useList<Usage>(base, '/usage', true, 15000)
  const runners = useList<Runner>(base, '/runners', true, 15000)
  const a = useAction(base)
  const { ask, dialog } = useAsk()
  return <div className="wide">
    <Failure error={usage.error} />
    <Table label="工作區用量" columns={['工作區', '已使用', '配額']}>
      {usage.data?.map((u) => <tr key={u.workspaceId}>
        <td title={u.workspaceId}>{u.workspaceId === workspace.id ? workspace.name : u.workspaceId.slice(0, 8)}</td>
        <td>{bytes(u.usedBytes)}</td><td>{u.quotaBytes ? bytes(u.quotaBytes) : '未設上限'}</td>
      </tr>)}
    </Table>
    <h2 className="section-title">Runner</h2>
    {a.status}
    <Failure error={runners.error} />
    <Table label="Runner" columns={['名稱', '池', '容量', '狀態', '']}>
      {runners.data?.map((r) => <tr key={r.id}>
        <td>{r.name}</td><td>{r.poolId}</td><td>{r.capacity}</td><td><Pill tone={r.status === 'online' ? 'ok' : 'warn'}>{runnerStates[r.status] ?? r.status}</Pill></td>
        <td>{r.status === 'draining' ? null : <button type="button" disabled={a.pending}
          onClick={() => a.act(() => changeState(ask, '排空 Runner ' + r.name, base + '/runners/' + enc(r.id) + '/drain', r.revision))}>排空</button>}</td>
      </tr>)}
      {runners.data?.length ? null : <tr><td colSpan={5}>{runners.isPending ? '讀取中…' : '尚未註冊 Runner。'}</td></tr>}
    </Table>
    <details className="step">
      <summary><strong>註冊 Runner</strong></summary>
      <form onSubmit={(e) => {
        e.preventDefault()
        const form = e.currentTarget
        const data = Object.fromEntries(new FormData(form))
        void a.act(async () => {
          await write<{ id: string }>(base + '/runners', { ...data, capacity: Number(data.capacity) })
          form.reset()
          return '已註冊 ' + data.name
        })
      }}>
        <fieldset disabled={a.pending}>
          <div className="field-pair">
            <label>名稱<input name="name" required /></label>
            <label>平台<select name="platform"><option>linux/amd64</option><option>linux/arm64</option></select></label>
            <label>池 ID<input name="poolId" required /></label>
            <label>容量<input name="capacity" type="number" min={1} max={32} required /></label>
          </div>
          <label>憑證指紋<input name="fingerprint" required placeholder="sha256:…" /></label>
          <footer><button className="primary">註冊 Runner</button></footer>
        </fieldset>
      </form>
    </details>
    {dialog}
  </div>
}
