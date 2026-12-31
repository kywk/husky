import { Plus } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { workspaceUrl } from '../routes'
import { Dialog, Loading } from '../ui'
import { enc, useList, write, type PanelProps, type Version } from './api'
import { imageName } from './Library'
import { bytes, changeState, closeDialog, Details, Failure, Heading, Pill, Table, useAction, useAsk } from './Shared'
import { live } from '../i18n'
import { common } from '../i18n/common'
import { plugins as t } from '../i18n/plugins'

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
export const runnerStates = (): Record<string, string> => t.runnerStates
const split = (v: FormDataEntryValue | null) => String(v ?? '').split(/[\n,]/).map((s) => s.trim()).filter(Boolean)

export function Assets(props: PanelProps) {
  const { section, caps } = props
  const images = section === 'images'
  if (!caps.manage && !(images && caps.develop)) return <p className="empty-note">{t.youDontHavePermissionToManage}</p>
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
  if (list.isPending) return <Loading label={t.loadingImages} />
  const root = workspaceUrl(workspace) + '/plugins/'
  const used = (id: string) => versions.data?.some((v) => v.schema?.runtime?.imageId === id)
  return <>
    <Heading page title={t.dockerImages} note={t.managesThisWorkspacesCopiesOnly(pools.data?.length ? pools.data.map((p) => p.name || p.poolId).join(common.comma) + ' · ' : '')}>
      <Link className="button" to={root + 'templates'}>{t.pluginLibrary}</Link>
      {caps.manage ? <Link className="button" to={root + 'usage'}>{t.storageAndCleanup}</Link> : null}
      <button type="button" className="primary" aria-haspopup="dialog" onClick={() => show('image')}><Plus size={16} aria-hidden="true" />{t.addImage}</button>
    </Heading>
    {status}
    <Table label={t.dockerImages} columns={[t.image, t.source, t.size, common.status, '']}>
      {list.data.map((a) => {
        const url = base + '/images/' + enc(a.id)
        return <tr key={a.id}>
          <td>{imageName(a.name || a.reference)}{a.digest ? <small><code title={a.digest}>{a.digest.slice(0, 19)}</code></small> : null}</td>
          <td>{a.reference ? 'Registry' : t.upload}</td>
          <td>{a.sizeBytes ? bytes(a.sizeBytes) : '—'}</td>
          <td><span className="actions">
            <Pill tone={a.status === 'approved' ? 'ok' : 'warn'}>{a.status === 'approved' ? t.approved : a.status === 'pending' ? t.notApproved : a.status}</Pill>
            {used(a.id) ? <Pill>{t.usedByTemplates}</Pill> : null}{a.locked ? <Pill>{t.locked}</Pill> : null}
          </span></td>
          <td>{caps.manage ? <span className="actions">
            {a.status === 'approved' ? null : <button type="button" className="primary" disabled={pending}
              onClick={() => act(() => changeState(ask, t.approveImage, url + '/approve', a.revision))}>{t.approve}</button>}
            <button type="button" disabled={pending}
              onClick={() => act(() => changeState(ask, a.locked ? t.unlockImage : t.lockImage, url + '/lock', a.revision, { locked: !a.locked }))}>{a.locked ? t.unlock : t.lock}</button>
          </span> : null}</td>
        </tr>
      })}
      {list.data.length ? null : <tr><td colSpan={5}>{t.noImagesAddAndApprove}</td></tr>}
    </Table>
    {caps.manage ? <>
      <div className="row"><h2 className="section-title">{t.runnerBindings}</h2><button type="button" aria-haspopup="dialog" onClick={() => show('runner')}>{t.bindRunner}</button></div>
      <Failure error={pools.error} />
      <Table label={t.runnerBindings} columns={[t.runnerPool, t.capacity, t.concurrencyLimit, common.status]}>
        {pools.data?.map((p) => <tr key={p.id}>
          <td>{p.poolId}</td><td>{p.capacity}</td><td>{p.concurrency}</td><td><Pill tone={p.status === 'bound' || p.status === 'online' ? 'ok' : 'warn'}>{runnerStates()[p.status] ?? p.status}</Pill></td>
        </tr>)}
        {pools.data?.length ? null : <tr><td colSpan={4}>{t.noRunnerIsBoundSo}</td></tr>}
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
  return <Dialog title={t.addImage} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      void act(async () => {
        await write(base + '/images', upload ? data : { reference: data.get('reference') })
        onClose()
        return live(() => t.added)
      })
    }}>
      <p>{t.adminMustApproveImageBefore}</p>
      {status}
      <fieldset disabled={pending}>
        <label>{t.method}<select value={upload ? 'upload' : 'registry'} onChange={(e) => setUpload(e.target.value === 'upload')}>
          <option value="registry">{t.registryPath}</option><option value="upload">{t.uploadLocalFile}</option>
        </select></label>
        {upload ? <>
          <label>{t.imageNameWithVersion}<input key="name" name="name" required autoComplete="off" placeholder="audit:0.7" /></label>
          <label>{t.dockerSaveFile}<input key="file" name="file" type="file" required accept=".tar,.gz,.tgz" /></label>
        </> : <>
          <label>{t.registryPathAndDigest}<input key="reference" name="reference" required autoComplete="off" placeholder="registry.example.com/ops/audit@sha256:…" /></label>
        </>}
        <footer><button type="button" onClick={closeDialog}>{common.cancel}</button><button className="primary">{t.add}</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function RunnerDialog({ base, pools, onClose }: { base: string; pools: Runner[]; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  return <Dialog title={t.bindRunner} busy={pending} onClose={onClose}>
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
        return live(() => t.runnerBound)
      })
    }}>
      <p>{t.onlyRunnerPoolsApprovedBy}</p>
      {status}
      <fieldset disabled={pending}>
        <label>{t.approvedPool}<input name="poolId" list="plugin-pools" required autoComplete="off" defaultValue={pools[0]?.poolId} /></label>
        <datalist id="plugin-pools">{pools.map((p) => <option key={p.id} value={p.poolId} />)}</datalist>
        <div className="field-pair">
          <label>{t.capacity}<input name="capacity" type="number" min={1} required defaultValue={pools[0]?.capacity} /></label>
          <label>{t.concurrencyLimit}<input name="concurrency" type="number" min={1} required defaultValue={pools[0]?.concurrency} /></label>
        </div>
        <footer><button type="button" onClick={closeDialog}>{common.cancel}</button><button className="primary">{t.saveBinding}</button></footer>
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
  if (list.isPending) return <Loading label={t.loadingCredentials} />
  const nameOf = (id: string) => {
    const v = versions.data?.find((x) => x.versionId === id)
    return v ? `${v.displayName}@${v.version}` : t.removedComponent
  }
  return <>
    <Heading page title={t.credentials} note={t.onlyCredentialNamesAndApproved}>
      <button type="button" className="primary" aria-haspopup="dialog" onClick={() => edit('new')}><Plus size={16} aria-hidden="true" />{t.addReference}</button>
    </Heading>
    {status}
    <Table label={t.externalCredentials} columns={[t.credentialName, t.allowedConnections, t.authorizedComponents, '']}>
      {list.data.map((c) => <tr key={c.id}>
        <td>{c.alias}{c.status === 'revoked' ? <> <Pill tone="bad">{t.revoked}</Pill></> : null}</td>
        <td>{c.destinations?.join(common.comma) || '—'}</td>
        <td className="wrap">{c.versionIds?.map(nameOf).join(common.comma) || t.none}</td>
        <td><span className="actions">
          <button type="button" aria-haspopup="dialog" disabled={pending} onClick={() => edit(c)}>{common.edit}</button>
          {c.status === 'revoked' ? null : <button type="button" className="danger" disabled={pending}
            onClick={() => act(() => changeState(ask, t.revokeCredential(c.alias), base + '/credentials/' + enc(c.id) + '/revoke', c.revision))}>{t.revoke}</button>}
        </span></td>
      </tr>)}
      {list.data.length ? null : <tr><td colSpan={4}>{t.noExternalCredentialsAddOne}</td></tr>}
    </Table>
    {editing ? <CredentialDialog base={base} current={editing === 'new' ? undefined : editing} versions={versions.data ?? []} onClose={() => edit(undefined)} /> : null}
    {dialog}
  </>
}

function CredentialDialog({ base, current, versions, onClose }: { base: string; current?: Asset; versions: Version[]; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  const [problem, setProblem] = useState<ReactNode>()
  return <Dialog title={current ? t.editExternalCredentialReference : t.externalCredentialReference} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const versionIds = data.getAll('versionIds')
      if (!versionIds.length) return setProblem(live(() => t.authorizeAtLeastOneComponent))
      setProblem(undefined)
      void act(async () => {
        await write(base + '/credentials' + (current ? '/' + enc(current.id) : ''), {
          alias: data.get('alias'), secretRef: data.get('secretRef'), versionIds,
          destinations: [String(data.get('destination')).trim()], actions: split(data.get('actions')), expectedRevision: current?.revision ?? 0,
        }, current ? 'PUT' : 'POST')
        onClose()
        return live(() => t.saved)
      })
    }}>
      <p>{t.enterOnlyCredentialsReferenceOn}</p>
      {status}
      {problem ? <p className="message warn" role="alert">{problem}</p> : null}
      <fieldset disabled={pending}>
        <label>{t.credentialNameLettersAndDigits}<input name="alias" required placeholder="qa-mail" autoComplete="off" defaultValue={current?.alias} /></label>
        <label>{t.credentialReference(current ? t.leaveBlankToKeepCurrent : '')}<input name="secretRef" required={!current} autoComplete="off" placeholder="env:QA_MAIL_TOKEN" /></label>
        <label>{t.approvedDestination}<input name="destination" type="url" pattern="https://.+" required autoComplete="off" placeholder="https://smtp.example.com" title={t.enterUrlThatStartsWith} defaultValue={current?.destinations?.[0]} /></label>
        <label>{t.allowedActionsCommaSeparated}<input name="actions" required autoComplete="off" defaultValue={current?.actions?.join(', ')} /></label>
        <h3>{t.authorizedComponents}</h3>
        <div className="checks">{versions.map((v) => <label className="inline" key={v.versionId}>
          <input type="checkbox" name="versionIds" value={v.versionId} defaultChecked={current?.versionIds?.includes(v.versionId)} />{v.displayName} · {v.version}
        </label>)}</div>
        {current ? <Details title={t.currentSettings} data={current} /> : null}
        <footer><button type="button" onClick={closeDialog}>{common.cancel}</button><button className="primary">{common.save}</button></footer>
      </fieldset>
    </form>
  </Dialog>
}
