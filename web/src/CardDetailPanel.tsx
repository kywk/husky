import './card-detail.css'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, GitBranch, GitPullRequest, Info, MessageSquare } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { Link } from 'react-router'
import { ApiError, api, apiSessionScope, isUnavailable } from './api'
import { queries, refreshTickets } from './queries'
import { TicketInfo } from './TicketTools'
import type { CardComment, CardCommentInput, CardDetail, CardMergeRequest, CardScope } from './cardDetailContracts'
import type { BoardSummary } from './contracts'
import { runUrl, ticketUrl } from './routes'
import { TabList, TabPanel } from './Tabs'
import { Badge, Dialog, LoadError, Loading, Notice, Sha, Time } from './ui'
import { labels, localError, t } from './i18n'

type DetailScope = { board: BoardSummary; cardId: string; session: ReturnType<typeof apiSessionScope> }

const detailTabs = [
  { id: 'overview', get title() { return t('tickets.overview') }, Icon: Info },
  { id: 'merge-requests', get title() { return t('tickets.mergeRequests') }, Icon: GitPullRequest },
  { id: 'discussion', get title() { return t('tickets.discussion') }, Icon: MessageSquare },
] as const

type DetailTab = (typeof detailTabs)[number]['id']

const readOptions = {
  initialPageParam: '', gcTime: 0, retry: false as const, refetchOnWindowFocus: false, refetchOnReconnect: false,
}

function cardQueryKey({ board, cardId, session }: DetailScope, resource: string) {
  return ['workspace', board.workspaceId, 'board', board.id, 'card', cardId, session.userId, session.generation, resource]
}

function scoped<T extends CardScope>(data: T, { board, cardId }: DetailScope): T {
  if (data.boardId !== board.id || data.cardId.toLowerCase() !== cardId.toLowerCase()) {
    throw localError(() => t('tickets.apiResponseDoesntMatchThis'))
  }
  return data
}

function invalidCursor(error: unknown) {
  return error instanceof ApiError && error.code === 'invalid_cursor'
}

export default function CardDetailPanel({ board, cardId, actionsRef, onClose }: Omit<DetailScope, 'session'> & {
  actionsRef: (node: HTMLDivElement | null) => void
  onClose: () => void
}) {
  const scope = { board, cardId, session: apiSessionScope() }
  const client = useQueryClient()
  const queryKey = cardQueryKey(scope, 'detail')
  const detail = useInfiniteQuery({
    ...readOptions, queryKey,
    queryFn: async ({ pageParam, signal }) => scoped(await api.cardDetail(board.id, cardId, pageParam, signal), scope),
    getNextPageParam: (page) => page.conflicts.nextCursor,
  })
  const card = detail.data?.pages[0]
  const unavailable = isUnavailable(detail.error)
  const conflicts = detail.data?.pages.flatMap((page) => page.conflicts.items) ?? []
  const service = board.name || board.repository.path
  const heading = card?.title || card?.ticketKey
  const conflictTitle = useId()
  const tabsId = useId()
  const [tab, setTab] = useState<DetailTab>('overview')
  const runHref = (runId: string) => runUrl(board.workspaceId, board.id, runId)

  return <Dialog title={heading && !unavailable ? t('tickets.ticketDetails', { heading }) : t('tickets.ticketDetails2')} onClose={onClose}>
    <div className="card-detail">
      {unavailable ? <LoadError error={detail.error!} /> : <>
      <TabList uid={tabsId} label={t('tickets.ticketDetails2')} tabs={detailTabs} active={tab} onSelect={setTab} follow />
      <TabPanel uid={tabsId} id="overview" active={tab}>
      {detail.isPending ? <Loading label={t('tickets.loadingTicketDetails')} /> : null}
      {detail.isError && !card
        ? <LoadError error={detail.error} retry={() => void detail.refetch()} /> : null}
      {card ? <>
        <dl className="card-detail-facts ds-facts">
          <dt>{t('common.service')}</dt><dd>{service}{card.archived ? <Badge>{t('common.archived')}</Badge> : null}</dd>
          <dt>{t('tickets.gitlabProject')}</dt><dd><code>{card.repository.path || card.repository.projectId}</code></dd>
          <dt>{t('tickets.ticketNumber')}</dt><dd><code>{card.ticketKey || t('common.unidentified')}</code></dd>
          <dt>{t('tickets.ticketBranch')}</dt><dd><GitBranch size={15} aria-hidden="true" /><code>{card.branchRef}</code></dd>
          <dt>{t('tickets.plannedPosition')}</dt><dd><PlannedPositions card={card} /></dd>
          <dt>{t('tickets.deployedTo')}</dt><dd>{card.positions.length ? <ul>
            {card.positions.map(({ columnId, targetId, version }) => {
              const environment = columnId.replace(/^(role|env):/, '')
              const name = environment.toLowerCase() === targetId.toLowerCase() ? environment : `${environment} · ${targetId}`
              return <li key={targetId}>
                <Link to={runHref(version.runId)}>{name}</Link> {' '}<Sha value={version.sha} />
              </li>
            })}
          </ul> : <span className="muted">{t('tickets.noVerifiedCurrentDeployment')}</span>}</dd>
        </dl>
        {!card.archived ? <>
          <div ref={actionsRef} />
          <OrphanArchive board={board} cardId={cardId} close={onClose} />
        </> : null}
        {card.ticketKey ? <TicketInfo key={card.ticketKey} workspaceId={board.workspaceId} ticketKey={card.ticketKey} fields={card} /> : null}
        {card.ticketKey ? <Link to={ticketUrl(board.workspaceId, card.ticketKey)}>{t('tickets.viewDeploymentProgress')}</Link> : null}
        <section aria-labelledby={conflictTitle} className="card-detail-section">
          <h2 id={conflictTitle}>{t('tickets.mergeConflicts')}</h2>
          {conflicts.length ? <ol className="card-detail-list">
            {conflicts.map((step) => <li className="card-detail-conflict" key={`${step.runId}:${step.stepOrdinal}`}>
              <strong><Link to={runHref(step.runId)}>{t('common.build2', { runId: step.runId })}</Link>{t('tickets.step', { position: step.stepOrdinal + 1 })}</strong>
              <p className="muted">{[step.lineId, step.stageId].filter(Boolean).join(' / ')} <Sha value={step.inputSha} /></p>
              {step.conflictFiles.length ? <ul>{step.conflictFiles.map((file) => <li key={file}><code>{file}</code></li>)}</ul>
                : <p>{t('tickets.noFileListWasSaved')}</p>}
            </li>)}
          </ol> : <p className="muted">{t('tickets.noMergeConflictsRecordedFor')}</p>}
          {detail.isError ? <LoadError error={detail.error} retry={() => {
            if (invalidCursor(detail.error)) void client.resetQueries({ queryKey, exact: true })
            else void (detail.isFetchNextPageError ? detail.fetchNextPage() : detail.refetch())
          }} /> : null}
          {detail.hasNextPage && !detail.isError ? <MoreButton label={t('tickets.moreConflicts')} busy={detail.isFetching}
            load={() => void detail.fetchNextPage()} /> : null}
        </section>
      </> : null}
      </TabPanel>
      <TabPanel uid={tabsId} id="merge-requests" active={tab}><MergeRequests scope={scope} branchRef={card?.branchRef} /></TabPanel>
      <TabPanel uid={tabsId} id="discussion" active={tab}><Discussion scope={scope} /></TabPanel>
      </>}
    </div>
  </Dialog>
}

function PlannedPositions({ card }: { card: CardDetail }) {
  if (card.archived) return <>{t('common.archived')}</>
  if (!card.assignments.length) return <>LOCAL</>
  return <ul>{card.assignments.map((assignment) => <li key={assignment.id}>
    {assignment.lineName} / {assignment.stageName}{assignment.releaseKey ? ` / ${assignment.releaseKey}` : ''}
  </li>)}</ul>
}

function MoreButton({ label, busy, load }: { label: string; busy: boolean; load: () => void }) {
  return <button className="button" type="button" disabled={busy} onClick={load}>{busy ? t('common.loading') : label}</button>
}

const mergeRequestStatus = (): Record<string, string> => labels('tickets.mergeRequestStatus')

function MergeRequestRow({ item }: { item: CardMergeRequest }) {
  const title = <> <code>!{item.iid}</code> {item.title}</>
  let link: URL | undefined
  try {
    const url = new URL(item.url)
    if (['https:', 'http:'].includes(url.protocol) && !url.username && !url.password) link = url
  } catch {
    // A provider item can remain readable if it has no usable external URL.
  }
  return <li className="card-mr-row">
    <div className="card-mr-title">
      {link ? <a href={link.href} target="_blank" rel="noreferrer">{title} <ArrowUpRight size={15} aria-hidden="true" /></a>
        : <strong>{title}</strong>}
      <Badge tone={item.state === 'merged' ? 'success' : 'neutral'}>{mergeRequestStatus()[item.state] ?? item.state}</Badge>
    </div>
    <p className="muted">
      <code>{item.source.repository.path || item.source.repository.projectId} · {item.source.branchRef.replace(/^refs\/heads\//, '')}</code>
      {' → '}<code>{item.target.repository.path || item.target.repository.projectId} · {item.target.branchRef.replace(/^refs\/heads\//, '')}</code>
    </p>
  </li>
}

function MergeRequests({ scope, branchRef }: { scope: DetailScope; branchRef?: string }) {
  const titleId = useId()
  const client = useQueryClient()
  const { board, cardId } = scope
  const queryKey = cardQueryKey(scope, 'merge-requests')
  const query = useInfiniteQuery({
    ...readOptions, queryKey,
    queryFn: async ({ pageParam, signal }) => scoped(await api.cardMergeRequests(board.id, cardId, pageParam, signal), scope),
    getNextPageParam: (page) => page.nextCursor,
  })
  const code = query.error instanceof ApiError ? query.error.code : undefined
  const denied = code === 'mr_access_denied'
  const expired = code === 'snapshot_expired' || code === 'invalid_cursor'
  const pages = denied || expired || isUnavailable(query.error) ? [] : query.data?.pages ?? []
  const items = pages.flatMap((page) => page.items)
  const stale = pages.find((page) => page.state === 'stale')
  const message = denied ? t('tickets.gitlabDeniedAccessToThis')
    : expired ? t('tickets.mergeRequestListHasExpired')
    : code === 'mr_unavailable' ? t('tickets.mergeRequestsAreTemporarilyUnavailable') : query.error?.message
  return <section className="card-detail-section" aria-labelledby={titleId}>
    <h2 id={titleId}>{t('tickets.mergeRequests')}</h2>
    {branchRef ? <p className="muted">{t('tickets.gitlabTargetBranch')}<code>{branchRef.replace(/^refs\/heads\//, '')}</code></p> : null}
    {query.isPending ? <Loading label={t('tickets.loadingGitlabMergeRequests')} /> : null}
    {query.isError ? <Notice tone="danger"><p>{message}</p></Notice> : null}
    {stale ? <div role="status"><Notice tone="warning">{t('tickets.gitlabCantBeRefreshedRight')}<Time value={stale.fetchedAt} />{t('tickets.staleResultSuffix')}</Notice></div> : null}
    {items.length ? <ul className="card-detail-list">{items.map((item) => <MergeRequestRow key={item.id} item={item} />)}</ul> : null}
    {pages.length && !items.length && !query.isError
      ? <p className="muted">{stale ? t('tickets.lastQueryReturnedNoMerge') : t('tickets.noMergeRequestsTargetThis')}</p> : null}
    <div className="card-detail-actions">
      {query.hasNextPage && !query.isError ? <MoreButton label={t('tickets.moreMergeRequests')} busy={query.isFetching}
        load={() => void query.fetchNextPage()} /> : null}
      {!query.isPending ? <button className="button" type="button" disabled={query.isFetching}
        onClick={() => void client.resetQueries({ queryKey, exact: true })}>{t('tickets.refreshMergeRequests')}</button> : null}
    </div>
  </section>
}

function Discussion({ scope }: { scope: DetailScope }) {
  const titleId = useId()
  const fieldId = useId()
  const client = useQueryClient()
  const { board, cardId } = scope
  const queryKey = cardQueryKey(scope, 'comments')
  const query = useInfiniteQuery({
    ...readOptions, queryKey,
    queryFn: async ({ pageParam, signal }) => scoped(await api.cardComments(board.id, cardId, pageParam, signal), scope),
    getNextPageParam: (page) => page.nextCursor,
  })
  const [body, setBody] = useState('')
  const [validation, setValidation] = useState<string>()
  const textarea = useRef<HTMLTextAreaElement>(null)
  const lastRequest = useRef<CardCommentInput>(undefined)
  const submit = useMutation({
    mutationFn: async (input: CardCommentInput) => scoped(await api.postCardComment(board.id, cardId, input), scope),
  })
  function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (submit.isPending) return
    const trimmed = body.trim()
    const issue = commentIssue(trimmed)
    if (issue) {
      setValidation(issue)
      textarea.current?.focus()
      return
    }
    if (lastRequest.current?.body !== trimmed) {
      lastRequest.current = { body: trimmed, clientRequestId: crypto.randomUUID() }
    }
    submit.mutate(lastRequest.current, { onSuccess: () => {
      const current = apiSessionScope()
      if (current.userId !== scope.session.userId || current.generation !== scope.session.generation) return
      setBody('')
      setValidation(undefined)
      lastRequest.current = undefined
      void client.invalidateQueries({ queryKey, exact: true })
    } })
  }
  const unavailable = isUnavailable(query.error)
  const items = unavailable ? [] : query.data?.pages.flatMap((page) => page.items) ?? []
  return <section className="card-detail-section" aria-labelledby={titleId}>
    <h2 id={titleId}>{t('tickets.discussion')}</h2>
    {query.isPending ? <Loading label={t('tickets.loadingComments')} /> : null}
    {query.isError ? <LoadError error={query.error} retry={() => {
      if (invalidCursor(query.error)) void client.resetQueries({ queryKey, exact: true })
      else void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())
    }} /> : null}
    {query.isSuccess && !items.length ? <p className="muted">{t('tickets.noCommentsYet')}</p> : null}
    {items.length ? <ol className="card-detail-list card-discussion">{items.map((comment) => <li key={comment.id}>
      <p className="card-comment-by"><strong>{comment.author.displayName}</strong><Time value={comment.createdAt} /></p>
      {comment.updatedAt ? <p className="muted">{t('tickets.edited')}<Time value={comment.updatedAt} /></p> : null}
      <p className="card-comment-body">{comment.body}</p>
      {scope.session.named && scope.session.userId === comment.author.id
        ? <CommentActions scope={scope} comment={comment} /> : null}
    </li>)}</ol> : null}
    {query.hasNextPage && !query.isError ? <MoreButton label={t('tickets.moreComments')} busy={query.isFetching}
      load={() => void query.fetchNextPage()} /> : null}
    {!unavailable && scope.session.named ? <form className="card-comment-form form" method="post" onSubmit={send}>
      <label htmlFor={fieldId}>{t('tickets.addComment')}</label>
      <textarea ref={textarea} id={fieldId} name="body" rows={3} required value={body} disabled={submit.isPending}
        aria-invalid={Boolean(validation)} aria-describedby={`${fieldId}-limit`}
        onBlur={(event) => {
          if (event.currentTarget.value) setValidation(commentIssue(event.currentTarget.value.trim()))
        }}
        placeholder={t('tickets.shareProgressOrHandoverNotes')} onChange={(event) => {
          setBody(event.target.value)
          if (validation && !commentIssue(event.target.value.trim())) setValidation(undefined)
          if (submit.isError || submit.isSuccess) submit.reset()
        }} />
      <p id={`${fieldId}-limit`} className="muted" aria-live="polite">
        {validation ?? t('tickets.upTo4000Characters')}
      </p>
      {submit.isError ? <Notice tone="danger">{t('tickets.commentNotSent', { message: submit.error.message })}</Notice> : null}
      {submit.isSuccess ? <p role="status">{t('tickets.commentSent')}</p> : null}
      <button className="button primary" type="submit" disabled={submit.isPending}>
        {submit.isPending ? t('tickets.sending') : t('tickets.sendComment')}
      </button>
    </form> : !unavailable ? <p className="muted">{t('tickets.signInWithNamedAccount')}</p> : null}
  </section>
}

function commentIssue(body: string) {
  if (!body) return t('tickets.enterComment')
  if (Array.from(body).length > 4000) return t('tickets.commentIsLongerThan4')
}

function OrphanArchive({ board, cardId, close }: Pick<DetailScope, 'board' | 'cardId'> & { close: () => void }) {
  const client = useQueryClient()
  const options = queries.board(board.workspaceId, board.id)
  const current = useQuery({ ...options, enabled: false })
  const card = current.data?.lists.flatMap(list => list.cards).find(item => item.id === cardId)
  const [reason, setReason] = useState('')
  const archive = useMutation({
    mutationFn: (revision: number) => api.archiveOrphan(board.id, cardId, revision, reason.trim()),
    onSuccess: () => {
      void refreshTickets(client, board.workspaceId)
    },
    onError: () => client.invalidateQueries({ queryKey: options.queryKey, exact: true }),
  })
  const conflict = archive.error instanceof ApiError && archive.error.code === 'revision_conflict'
  return <>
    {archive.error ? <Notice tone="danger">{conflict ? t('tickets.boardHasChangedCheckReloaded') : archive.error.message}</Notice> : null}
    {card?.branchPresent === false ? <form className="form" onSubmit={event => {
      event.preventDefault()
      if (reason.trim() && current.data) archive.mutate(current.data.revision, { onSuccess: close })
    }}>
      <label>{t('tickets.archiveReasonBranchDeleted')}<input required maxLength={500} value={reason}
        disabled={archive.isPending} onChange={event => setReason(event.target.value)} /></label>
      <button className="button" disabled={!reason.trim() || current.isError || archive.isPending}>{t('tickets.archiveOrphanCard')}</button>
    </form> : null}
  </>
}

function CommentActions({ scope, comment }: { scope: DetailScope; comment: CardComment }) {
  const { board, cardId } = scope
  const client = useQueryClient()
  const [mode, setMode] = useState<'edit' | 'delete'>()
  const [body, setBody] = useState(comment.body)
  const change = useMutation({
    mutationFn: async () => {
      if (mode === 'delete') await api.deleteComment(board.id, cardId, comment.id)
      else scoped(await api.editComment(board.id, cardId, comment.id, body.trim()), scope)
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: cardQueryKey(scope, 'comments'), exact: true })
      setMode(undefined)
    },
  })
  if (!mode) return <div className="button-row">
    <button className="button" onClick={() => { setBody(comment.body); setMode('edit') }}>{t('tickets.editComment')}</button>
    <button className="button" onClick={() => setMode('delete')}>{t('tickets.deleteComment')}</button>
  </div>
  const issue = mode === 'edit' && commentIssue(body.trim())
  return <form className="form" onSubmit={event => { event.preventDefault(); change.mutate() }}>
    {mode === 'edit' ? <label>{t('tickets.editYourComment')}<textarea rows={3} required value={body} disabled={change.isPending}
      onChange={event => setBody(event.target.value)} /></label> : <p>{t('tickets.deleteThisComment')}</p>}
    {issue || change.error ? <Notice tone="danger">{issue || change.error?.message}</Notice> : null}
    <div className="button-row">
      <button className="button" type="button" disabled={change.isPending}
        onClick={() => { change.reset(); setMode(undefined) }}>{t('common.cancel')}</button>
      <button className="button primary" disabled={Boolean(issue) || change.isPending}>
        {mode === 'edit' ? t('tickets.saveComment') : t('tickets.confirmDeletion')}
      </button>
    </div>
  </form>
}
