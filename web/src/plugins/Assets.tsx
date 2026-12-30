import { Plus } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { workspaceUrl } from '../routes'
import { Dialog, Loading } from '../ui'
import { enc, useList, write, type PanelProps, type Version } from './api'
import { imageName } from './Library'
import { bytes, changeState, closeDialog, Details, Failure, Heading, Pill, Table, useAction, useAsk } from './Shared'

interface Asset {
  id: string
  alias: string
  status: string
  revision: number
  name: string
  reference?: string
  digest?: string
  sizeBytes?: number
  locked: boolean
  actions: string[]
  versionIds: string[]
  destinations: string[]
}
export interface Runner {
  id: string
  name: string
  poolId: string
  status: string
  revision: number
  capacity: number
  concurrency: number
}
export const runnerStates: Record<string, string> = { online: '連線中', offline: '離線', draining: '排空中', bound: '已綁定' }
const split = (v: FormDataEntryValue | null) => String(v ?? '').split(/[\n,]/).map((s) => s.trim()).filter(Boolean)

export function Assets(props: PanelProps) {
  const { section, caps } = props
  const images = section === 'images'
  if (!caps.manage && !(images && caps.develop)) return <p className="empty-note">你沒有這個頁面的管理權限。</p>
  return images ? <Images {...props} /> : <Credentials {...props} />
}

function Images({ base, workspace, caps }: PanelProps) {
  const list = useList<Asset>(base, '/images')
  const versions = useList<Version>(base, '/templates')
  const pools = useList<Runner>(base, '/runners', caps.manage)
  const [open, show] = useState<'image' | 'runner'>()
  const { act, status, pending } = useAction(base)
  const { ask, dialog } = useAsk()
  if (list.error) return <Failure error={list.error} />
  if (list.isPending) return <Loading label="讀取映像檔…" />
  const root = workspaceUrl(workspace) + '/plugins/'
  const used = (id: string) => versions.data?.some((v) => v.schema?.runtime?.imageId === id)
  return <>
    <Heading page title="Docker 映像檔" note={`${pools.data?.length ? pools.data.map((p) => p.name || p.poolId).join('、') + ' · ' : ''}僅管理工作區副本`}>
      <Link className="button" to={root + 'templates'}>外掛元件庫</Link>
      {caps.manage ? <Link className="button" to={root + 'usage'}>儲存與清理</Link> : null}
      <button type="button" className="primary" aria-haspopup="dialog" onClick={() => show('image')}><Plus size={16} aria-hidden="true" />加入映像檔</button>
    </Heading>
    {status}
    <Table label="Docker 映像檔" columns={['映像檔', '來源', '大小', '狀態', '']}>
      {list.data.map((a) => {
        const url = base + '/images/' + enc(a.id)
        return <tr key={a.id}>
          <td>{imageName(a.name || a.reference)}{a.digest ? <small><code title={a.digest}>{a.digest.slice(0, 19)}</code></small> : null}</td>
          <td>{a.reference ? 'Registry' : '上傳'}</td>
          <td>{a.sizeBytes ? bytes(a.sizeBytes) : '—'}</td>
          <td><span className="actions">
            <Pill tone={a.status === 'approved' ? 'ok' : 'warn'}>{a.status === 'approved' ? '已核准' : a.status === 'pending' ? '待核准' : a.status}</Pill>
            {used(a.id) ? <Pill>範本引用</Pill> : null}{a.locked ? <Pill>已鎖定</Pill> : null}
          </span></td>
          <td>{caps.manage ? <span className="actions">
            {a.status === 'approved' ? null : <button type="button" className="primary" disabled={pending}
              onClick={() => act(() => changeState(ask, '核准映像檔', url + '/approve', a.revision))}>核准</button>}
            <button type="button" disabled={pending}
              onClick={() => act(() => changeState(ask, a.locked ? '解除鎖定' : '鎖定映像檔', url + '/lock', a.revision, { locked: !a.locked }))}>{a.locked ? '解鎖' : '鎖定'}</button>
          </span> : null}</td>
        </tr>
      })}
      {list.data.length ? null : <tr><td colSpan={5}>尚無映像檔。加入並核准後即可用於元件範本。</td></tr>}
    </Table>
    {caps.manage ? <>
      <div className="row"><h2 className="section-title">Runner 綁定</h2><button type="button" aria-haspopup="dialog" onClick={() => show('runner')}>綁定 Runner</button></div>
      <Failure error={pools.error} />
      <Table label="Runner 綁定" columns={['Runner 池', '容量', '併發上限', '狀態']}>
        {pools.data?.map((p) => <tr key={p.id}>
          <td>{p.poolId}</td><td>{p.capacity}</td><td>{p.concurrency}</td><td><Pill tone={p.status === 'bound' || p.status === 'online' ? 'ok' : 'warn'}>{runnerStates[p.status] ?? p.status}</Pill></td>
        </tr>)}
        {pools.data?.length ? null : <tr><td colSpan={4}>尚未綁定 Runner，外掛不會執行。</td></tr>}
      </Table>
    </> : null}
    {open === 'image' ? <ImageDialog base={base} onClose={() => show(undefined)} /> : null}
    {open === 'runner' ? <RunnerDialog base={base} pools={pools.data ?? []} onClose={() => show(undefined)} /> : null}
    {dialog}
  </>
}

function ImageDialog({ base, onClose }: { base: string; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  const [upload, setUpload] = useState(false)
  return <Dialog title="加入映像檔" busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      void act(async () => {
        await write(base + '/images', upload ? data : { reference: data.get('reference') })
        onClose()
        return '已加入'
      })
    }}>
      <p>加入後需由管理者核准，才能用於元件範本。</p>
      {status}
      <fieldset disabled={pending}>
        <label>加入方式<select value={upload ? 'upload' : 'registry'} onChange={(e) => setUpload(e.target.value === 'upload')}>
          <option value="registry">Registry 路徑</option><option value="upload">上傳本機檔案</option>
        </select></label>
        {upload ? <>
          <label>映像檔名稱（含版本）<input key="name" name="name" required autoComplete="off" placeholder="audit:0.7" /></label>
          <label>docker save 檔案<input key="file" name="file" type="file" required accept=".tar,.gz,.tgz" /></label>
        </> : <>
          <label>Registry 路徑與摘要<input key="reference" name="reference" required autoComplete="off" placeholder="registry.example.com/ops/audit@sha256:…" /></label>
        </>}
        <footer><button type="button" onClick={closeDialog}>取消</button><button className="primary">加入</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function RunnerDialog({ base, pools, onClose }: { base: string; pools: Runner[]; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  return <Dialog title="綁定 Runner" busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const poolId = data.get('poolId')
      void act(async () => {
        await write(base + '/runner-bindings', {
          poolId, capacity: Number(data.get('capacity')), concurrency: Number(data.get('concurrency')),
          expectedRevision: pools.find((p) => p.poolId === poolId)?.revision ?? 0,
        }, 'PUT')
        onClose()
        return '已綁定'
      })
    }}>
      <p>只能使用平台管理者核准的 Runner 池。</p>
      {status}
      <fieldset disabled={pending}>
        <label>核准池<input name="poolId" list="plugin-pools" required autoComplete="off" defaultValue={pools[0]?.poolId} /></label>
        <datalist id="plugin-pools">{pools.map((p) => <option key={p.id} value={p.poolId} />)}</datalist>
        <div className="field-pair">
          <label>容量<input name="capacity" type="number" min={1} required defaultValue={pools[0]?.capacity} /></label>
          <label>併發上限<input name="concurrency" type="number" min={1} required defaultValue={pools[0]?.concurrency} /></label>
        </div>
        <footer><button type="button" onClick={closeDialog}>取消</button><button className="primary">儲存綁定</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function Credentials({ base }: PanelProps) {
  const list = useList<Asset>(base, '/credentials')
  const versions = useList<Version>(base, '/templates')
  const [editing, edit] = useState<Asset | 'new'>()
  const { act, status, pending } = useAction(base)
  const { ask, dialog } = useAsk()
  if (list.error) return <Failure error={list.error} />
  if (list.isPending) return <Loading label="讀取憑證…" />
  const nameOf = (id: string) => {
    const v = versions.data?.find((x) => x.versionId === id)
    return v ? `${v.displayName}@${v.version}` : '已移除的元件'
  }
  return <>
    <Heading page title="憑證管理" note="只顯示憑證名稱與核准目的地。禁止授予專案寫入或部署權限。">
      <button type="button" className="primary" aria-haspopup="dialog" onClick={() => edit('new')}><Plus size={16} aria-hidden="true" />新增引用</button>
    </Heading>
    {status}
    <Table label="外部憑證" columns={['外部憑證名稱', '允許連線', '授權元件', '']}>
      {list.data.map((c) => <tr key={c.id}>
        <td>{c.alias}{c.status === 'revoked' ? <> <Pill tone="bad">已撤銷</Pill></> : null}</td>
        <td>{c.destinations?.join('、') || '—'}</td>
        <td className="wrap">{c.versionIds?.map(nameOf).join('、') || '無'}</td>
        <td><span className="actions">
          <button type="button" aria-haspopup="dialog" disabled={pending} onClick={() => edit(c)}>編輯</button>
          {c.status === 'revoked' ? null : <button type="button" className="danger" disabled={pending}
            onClick={() => act(() => changeState(ask, '撤銷憑證 ' + c.alias, base + '/credentials/' + enc(c.id) + '/revoke', c.revision))}>撤銷</button>}
        </span></td>
      </tr>)}
      {list.data.length ? null : <tr><td colSpan={4}>尚無外部憑證。元件需要連線外部服務時才要新增。</td></tr>}
    </Table>
    {editing ? <CredentialDialog base={base} current={editing === 'new' ? undefined : editing} versions={versions.data ?? []} onClose={() => edit(undefined)} /> : null}
    {dialog}
  </>
}

function CredentialDialog({ base, current, versions, onClose }: { base: string; current?: Asset; versions: Version[]; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  const [problem, setProblem] = useState('')
  return <Dialog title={current ? '編輯外部憑證引用' : '外部憑證引用'} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const versionIds = data.getAll('versionIds')
      if (!versionIds.length) return setProblem('請至少授權一個元件版本。')
      setProblem('')
      void act(async () => {
        await write(base + '/credentials' + (current ? '/' + enc(current.id) : ''), {
          alias: data.get('alias'), secretRef: data.get('secretRef'), versionIds,
          destinations: [String(data.get('destination')).trim()], actions: split(data.get('actions')), expectedRevision: current?.revision ?? 0,
        }, current ? 'PUT' : 'POST')
        onClose()
        return '已儲存'
      })
    }}>
      <p>只填伺服器上的憑證參照，請勿輸入密碼或 Token。</p>
      {status}
      {problem ? <p className="message warn" role="alert">{problem}</p> : null}
      <fieldset disabled={pending}>
        <label>憑證名稱（英數代號）<input name="alias" required placeholder="qa-mail" autoComplete="off" defaultValue={current?.alias} /></label>
        <label>憑證參照{current ? '（留空沿用目前參照）' : ''}<input name="secretRef" required={!current} autoComplete="off" placeholder="env:QA_MAIL_TOKEN" /></label>
        <label>核准目的地<input name="destination" type="url" pattern="https://.+" required autoComplete="off" placeholder="https://smtp.example.com" title="請填入 https:// 開頭的網址" defaultValue={current?.destinations?.[0]} /></label>
        <label>允許動作（以逗號分隔）<input name="actions" required autoComplete="off" defaultValue={current?.actions?.join(', ')} /></label>
        <h3>授權元件</h3>
        <div className="checks">{versions.map((v) => <label className="inline" key={v.versionId}>
          <input type="checkbox" name="versionIds" value={v.versionId} defaultChecked={current?.versionIds?.includes(v.versionId)} />{v.displayName} · {v.version}
        </label>)}</div>
        {current ? <Details title="目前設定" data={current} /> : null}
        <footer><button type="button" onClick={closeDialog}>取消</button><button className="primary">儲存</button></footer>
      </fieldset>
    </form>
  </Dialog>
}
