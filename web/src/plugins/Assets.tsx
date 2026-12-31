import { Plus } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { workspaceUrl } from '../routes'
import { Dialog, Loading } from '../ui'
import { enc, useList, write, type PanelProps, type Version } from './api'
import { imageName } from './Library'
import { bytes, changeState, closeDialog, Details, Failure, Heading, Pill, Table, useAction, useAsk } from './Shared'
import { labels, live, t } from '../i18n'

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
export const runnerStates = (): Record<string, string> => labels('plugins.runnerStates')
const split = (v: FormDataEntryValue | null) => String(v ?? '').split(/[\n,]/).map((s) => s.trim()).filter(Boolean)

export function Assets(props: PanelProps) {
  const { section, caps } = props
  const images = section === 'images'
  if (!caps.manage && !(images && caps.develop)) return <p className="empty-note">{t('plugins.youDontHavePermissionToManage')}</p>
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
  if (list.isPending) return <Loading label={t('plugins.loadingImages')} />
  const root = workspaceUrl(workspace) + '/plugins/'
  const used = (id: string) => versions.data?.some((v) => v.schema?.runtime?.imageId === id)
  return <>
    <Heading page title={t('plugins.dockerImages')} note={t('plugins.managesThisWorkspacesCopiesOnly', { detail: pools.data?.length ? pools.data.map((p) => p.name || p.poolId).join(t('common.comma')) + ' · ' : '' })}>
      <Link className="button" to={root + 'templates'}>{t('plugins.pluginLibrary')}</Link>
      {caps.manage ? <Link className="button" to={root + 'usage'}>{t('plugins.storageAndCleanup')}</Link> : null}
      <button type="button" className="primary" aria-haspopup="dialog" onClick={() => show('image')}><Plus size={16} aria-hidden="true" />{t('plugins.addImage')}</button>
    </Heading>
    {status}
    <Table label={t('plugins.dockerImages')} columns={[t('plugins.image'), t('plugins.source'), t('plugins.size'), t('common.status'), '']}>
      {list.data.map((a) => {
        const url = base + '/images/' + enc(a.id)
        return <tr key={a.id}>
          <td>{imageName(a.name || a.reference)}{a.digest ? <small><code title={a.digest}>{a.digest.slice(0, 19)}</code></small> : null}</td>
          <td>{a.reference ? 'Registry' : t('plugins.upload')}</td>
          <td>{a.sizeBytes ? bytes(a.sizeBytes) : '—'}</td>
          <td><span className="actions">
            <Pill tone={a.status === 'approved' ? 'ok' : 'warn'}>{a.status === 'approved' ? t('plugins.approved') : a.status === 'pending' ? t('plugins.notApproved') : a.status}</Pill>
            {used(a.id) ? <Pill>{t('plugins.usedByTemplates')}</Pill> : null}{a.locked ? <Pill>{t('plugins.locked')}</Pill> : null}
          </span></td>
          <td>{caps.manage ? <span className="actions">
            {a.status === 'approved' ? null : <button type="button" className="primary" disabled={pending}
              onClick={() => act(() => changeState(ask, t('plugins.approveImage'), url + '/approve', a.revision))}>{t('plugins.approve')}</button>}
            <button type="button" disabled={pending}
              onClick={() => act(() => changeState(ask, a.locked ? t('plugins.unlockImage') : t('plugins.lockImage'), url + '/lock', a.revision, { locked: !a.locked }))}>{a.locked ? t('plugins.unlock') : t('plugins.lock')}</button>
          </span> : null}</td>
        </tr>
      })}
      {list.data.length ? null : <tr><td colSpan={5}>{t('plugins.noImagesAddAndApprove')}</td></tr>}
    </Table>
    {caps.manage ? <>
      <div className="row"><h2 className="section-title">{t('plugins.runnerBindings')}</h2><button type="button" aria-haspopup="dialog" onClick={() => show('runner')}>{t('plugins.bindRunner')}</button></div>
      <Failure error={pools.error} />
      <Table label={t('plugins.runnerBindings')} columns={[t('plugins.runnerPool'), t('plugins.capacity'), t('plugins.concurrencyLimit'), t('common.status')]}>
        {pools.data?.map((p) => <tr key={p.id}>
          <td>{p.poolId}</td><td>{p.capacity}</td><td>{p.concurrency}</td><td><Pill tone={p.status === 'bound' || p.status === 'online' ? 'ok' : 'warn'}>{runnerStates()[p.status] ?? p.status}</Pill></td>
        </tr>)}
        {pools.data?.length ? null : <tr><td colSpan={4}>{t('plugins.noRunnerIsBoundSo')}</td></tr>}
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
  return <Dialog title={t('plugins.addImage')} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      void act(async () => {
        await write(base + '/images', upload ? data : { reference: data.get('reference') })
        onClose()
        return live(() => t('plugins.added'))
      })
    }}>
      <p>{t('plugins.adminMustApproveImageBefore')}</p>
      {status}
      <fieldset disabled={pending}>
        <label>{t('plugins.method')}<select value={upload ? 'upload' : 'registry'} onChange={(e) => setUpload(e.target.value === 'upload')}>
          <option value="registry">{t('plugins.registryPath')}</option><option value="upload">{t('plugins.uploadLocalFile')}</option>
        </select></label>
        {upload ? <>
          <label>{t('plugins.imageNameWithVersion')}<input key="name" name="name" required autoComplete="off" placeholder="audit:0.7" /></label>
          <label>{t('plugins.dockerSaveFile')}<input key="file" name="file" type="file" required accept=".tar,.gz,.tgz" /></label>
        </> : <>
          <label>{t('plugins.registryPathAndDigest')}<input key="reference" name="reference" required autoComplete="off" placeholder="registry.example.com/ops/audit@sha256:…" /></label>
        </>}
        <footer><button type="button" onClick={closeDialog}>{t('common.cancel')}</button><button className="primary">{t('plugins.add')}</button></footer>
      </fieldset>
    </form>
  </Dialog>
}

function RunnerDialog({ base, pools, onClose }: { base: string; pools: Runner[]; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  return <Dialog title={t('plugins.bindRunner')} busy={pending} onClose={onClose}>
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
        return live(() => t('plugins.runnerBound'))
      })
    }}>
      <p>{t('plugins.onlyRunnerPoolsApprovedBy')}</p>
      {status}
      <fieldset disabled={pending}>
        <label>{t('plugins.approvedPool')}<input name="poolId" list="plugin-pools" required autoComplete="off" defaultValue={pools[0]?.poolId} /></label>
        <datalist id="plugin-pools">{pools.map((p) => <option key={p.id} value={p.poolId} />)}</datalist>
        <div className="field-pair">
          <label>{t('plugins.capacity')}<input name="capacity" type="number" min={1} required defaultValue={pools[0]?.capacity} /></label>
          <label>{t('plugins.concurrencyLimit')}<input name="concurrency" type="number" min={1} required defaultValue={pools[0]?.concurrency} /></label>
        </div>
        <footer><button type="button" onClick={closeDialog}>{t('common.cancel')}</button><button className="primary">{t('plugins.saveBinding')}</button></footer>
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
  if (list.isPending) return <Loading label={t('plugins.loadingCredentials')} />
  const nameOf = (id: string) => {
    const v = versions.data?.find((x) => x.versionId === id)
    return v ? `${v.displayName}@${v.version}` : t('plugins.removedComponent')
  }
  return <>
    <Heading page title={t('plugins.credentials')} note={t('plugins.onlyCredentialNamesAndApproved')}>
      <button type="button" className="primary" aria-haspopup="dialog" onClick={() => edit('new')}><Plus size={16} aria-hidden="true" />{t('plugins.addReference')}</button>
    </Heading>
    {status}
    <Table label={t('plugins.externalCredentials')} columns={[t('plugins.credentialName'), t('plugins.allowedConnections'), t('plugins.authorizedComponents'), '']}>
      {list.data.map((c) => <tr key={c.id}>
        <td>{c.alias}{c.status === 'revoked' ? <> <Pill tone="bad">{t('plugins.revoked')}</Pill></> : null}</td>
        <td>{c.destinations?.join(t('common.comma')) || '—'}</td>
        <td className="wrap">{c.versionIds?.map(nameOf).join(t('common.comma')) || t('plugins.none')}</td>
        <td><span className="actions">
          <button type="button" aria-haspopup="dialog" disabled={pending} onClick={() => edit(c)}>{t('common.edit')}</button>
          {c.status === 'revoked' ? null : <button type="button" className="danger" disabled={pending}
            onClick={() => act(() => changeState(ask, t('plugins.revokeCredential', { name: c.alias }), base + '/credentials/' + enc(c.id) + '/revoke', c.revision))}>{t('plugins.revoke')}</button>}
        </span></td>
      </tr>)}
      {list.data.length ? null : <tr><td colSpan={4}>{t('plugins.noExternalCredentialsAddOne')}</td></tr>}
    </Table>
    {editing ? <CredentialDialog base={base} current={editing === 'new' ? undefined : editing} versions={versions.data ?? []} onClose={() => edit(undefined)} /> : null}
    {dialog}
  </>
}

function CredentialDialog({ base, current, versions, onClose }: { base: string; current?: Asset; versions: Version[]; onClose: () => void }) {
  const { act, status, pending } = useAction(base)
  const [problem, setProblem] = useState<ReactNode>()
  return <Dialog title={current ? t('plugins.editExternalCredentialReference') : t('plugins.externalCredentialReference')} busy={pending} onClose={onClose}>
    <form onSubmit={(e) => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      const versionIds = data.getAll('versionIds')
      if (!versionIds.length) return setProblem(live(() => t('plugins.authorizeAtLeastOneComponent')))
      setProblem(undefined)
      void act(async () => {
        await write(base + '/credentials' + (current ? '/' + enc(current.id) : ''), {
          alias: data.get('alias'), secretRef: data.get('secretRef'), versionIds,
          destinations: [String(data.get('destination')).trim()], actions: split(data.get('actions')), expectedRevision: current?.revision ?? 0,
        }, current ? 'PUT' : 'POST')
        onClose()
        return live(() => t('plugins.saved'))
      })
    }}>
      <p>{t('plugins.enterOnlyCredentialsReferenceOn')}</p>
      {status}
      {problem ? <p className="message warn" role="alert">{problem}</p> : null}
      <fieldset disabled={pending}>
        <label>{t('plugins.credentialNameLettersAndDigits')}<input name="alias" required placeholder="qa-mail" autoComplete="off" defaultValue={current?.alias} /></label>
        <label>{t('plugins.credentialReference', { detail: current ? t('plugins.leaveBlankToKeepCurrent') : '' })}<input name="secretRef" required={!current} autoComplete="off" placeholder="env:QA_MAIL_TOKEN" /></label>
        <label>{t('plugins.approvedDestination')}<input name="destination" type="url" pattern="https://.+" required autoComplete="off" placeholder="https://smtp.example.com" title={t('plugins.enterUrlThatStartsWith')} defaultValue={current?.destinations?.[0]} /></label>
        <label>{t('plugins.allowedActionsCommaSeparated')}<input name="actions" required autoComplete="off" defaultValue={current?.actions?.join(', ')} /></label>
        <h3>{t('plugins.authorizedComponents')}</h3>
        <div className="checks">{versions.map((v) => <label className="inline" key={v.versionId}>
          <input type="checkbox" name="versionIds" value={v.versionId} defaultChecked={current?.versionIds?.includes(v.versionId)} />{v.displayName} · {v.version}
        </label>)}</div>
        {current ? <Details title={t('plugins.currentSettings')} data={current} /> : null}
        <footer><button type="button" onClick={closeDialog}>{t('common.cancel')}</button><button className="primary">{t('common.save')}</button></footer>
      </fieldset>
    </form>
  </Dialog>
}
