import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, Search } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { api } from './api'
import { queries, refreshTickets } from './queries'
import { ticketUrl } from './routes'
import { LoadError, Loading, Notice } from './ui'
import { common } from './i18n/common'
import { tickets as t } from './i18n/tickets'

export function TicketSearch({ workspaceId, ticketKey = '' }: { workspaceId: string; ticketKey?: string }) {
  const [value, setValue] = useState(ticketKey)
  const navigate = useNavigate()
  return <form className="search-form" onSubmit={(event) => {
    event.preventDefault()
    if (value.trim()) navigate(ticketUrl(workspaceId, value.trim()))
  }}>
    <label>{t.ticketNumber2}<input type="search" required value={value} placeholder={t.eGPay123}
      onChange={(event) => setValue(event.target.value)} /></label>
    <button className="button primary" disabled={!value.trim()}>
      <Search size={17} aria-hidden="true" />{t.findTicket}
    </button>
  </form>
}

export function ExternalTicket({ url, ticketKey }: { url?: string; ticketKey?: string }) {
  if (!url || !/^https?:\/\//i.test(url) || !URL.canParse(url)) return null
  const target = new URL(url)
  if (target.username || target.password) return null
  const label = t.openExternalIssue(ticketKey ?? '')
  return <a className="inline-link" href={url} target="_blank" rel="noreferrer" aria-label={label} title={label}>
    <ArrowUpRight size={16} aria-hidden="true" />
  </a>
}

interface TicketScope { workspaceId: string; ticketKey: string }

export function TicketInfo({ workspaceId, ticketKey, fields }: TicketScope & {
  fields: { title?: string; notes?: string; externalUrl?: string }
}) {
  const [editing, setEditing] = useState(false)
  return <section className="section-stack ticket-info">
    <div className="button-row">
      <strong>{fields.title || ticketKey}</strong>
      <ExternalTicket url={fields.externalUrl} ticketKey={ticketKey} />
      {!editing ? <button className="button" onClick={() => setEditing(true)}>{t.editTicket}</button> : null}
    </div>
    {editing ? <TicketEditor workspaceId={workspaceId} ticketKey={ticketKey} close={() => setEditing(false)} />
      : fields.notes ? <p style={{ whiteSpace: 'pre-wrap' }}>{fields.notes}</p> : null}
  </section>
}

function TicketEditor({ workspaceId, ticketKey, close }: TicketScope & { close: () => void }) {
  const client = useQueryClient()
  const metadata = useQuery(queries.ticketMetadata(workspaceId, ticketKey))
  const save = useMutation({
    mutationFn: (input: { title: string; notes: string }) => api.saveTicketMetadata(workspaceId, ticketKey, input),
    onSuccess: async (data) => {
      client.setQueryData(queries.ticketMetadata(workspaceId, ticketKey).queryKey, data)
      await refreshTickets(client, workspaceId)
      close()
    },
  })
  return <form className="form" onSubmit={event => {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    save.mutate({ title: String(fields.get('title')).trim(), notes: String(fields.get('notes')) })
  }}>
    {metadata.isPending ? <Loading label={t.loadingTicket} /> : metadata.isError
      ? <LoadError error={metadata.error} retry={() => void metadata.refetch()} /> : <>
        <label>{t.ticketTitle}<input name="title" maxLength={200} defaultValue={metadata.data.title} disabled={save.isPending} /></label>
        <label>{t.ticketNotes}<textarea name="notes" rows={3} maxLength={4000} defaultValue={metadata.data.notes} disabled={save.isPending} /></label>
      </>}
    {save.error ? <Notice tone="danger">{save.error.message}</Notice> : null}
    <div className="button-row">
      <button type="button" className="button" disabled={save.isPending} onClick={close}>{common.cancel}</button>
      <button className="button primary" disabled={!metadata.isSuccess || save.isPending}>{t.saveTicket}</button>
    </div>
  </form>
}
