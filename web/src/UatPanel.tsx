import { compactId } from './displayText'
import { useQuery } from '@tanstack/react-query'
import { RadioTower } from 'lucide-react'
import { useId } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import type { Board, DeploymentVersion, Environment } from './contracts'
import { queries } from './queries'
import { runUrl } from './routes'
import { RoutingReading } from './RoutingReading'
import { Badge, HotfixBadge, LoadError, PipelineLink, Sha, StatusBadge, Time, deploymentStatuses } from './ui'
import { serverText, t, waitingText } from './i18n'

export function EnvironmentPanel({ board, environment, origin, renderVersion }: {
  board: Board
  environment: Environment
  origin?: string
  renderVersion?: (runId: string, sha: string) => ReactNode
}) {
  const heading = useId()
  const state = board.environments[environment]
  const current = state?.state !== 'unknown' ? state?.current : null
  const last = state?.lastSuccessful
  const active = state?.active
  const queue = state?.queue ?? []
  const href = (id: string) => runUrl(board.workspaceId, board.id, id)
  const failures = useQuery(queries.environmentRunFailure(board.workspaceId, board.id, environment))
  const failure = failures.isError ? undefined : failures.data?.failure
  const laterFailure = failure && (!last || Date.parse(failure.at) > Date.parse(last.deployedAt))

  function versionPanel(label: string, version: DeploymentVersion) {
    return <Version label={label} version={version} href={href(version.runId)}>
      {renderVersion?.(version.runId, version.sha)}
    </Version>
  }

  return <section className="uat-panel" aria-labelledby={heading}>
    <div className="uat-header">
      <div className="section-title">
        <div className="environment-mark"><RadioTower size={21} aria-hidden="true" /></div>
        <div><h2 id={heading}>{t('environments.environment', { environment })}</h2>{origin ? <p>{t('environments.sourceReleaseLine', { origin })}</p> : null}</div>
      </div>
      {state?.state === 'unknown' ? <Badge tone="warning">{t('environments.statusUnverified', { environment })}</Badge>
        : state?.state === 'deploying' ? <Badge tone="info">{t('common.deploying')}</Badge>
        : state?.state === 'confirmed' ? <Badge tone="success">{t('common.deploymentVerified')}</Badge>
        : <Badge>{state ? t('common.noSuccessfulDeployment') : t('environments.noEnvironmentData')}</Badge>}
    </div>
    <div className="uat-body">
      <div className="uat-version">
        {current && state?.state === 'confirmed'
          ? versionPanel(t('environments.currentIn', { environment }), current)
          : last ? versionPanel(t('environments.lastSuccessful'), last)
          : current ? versionPanel(t('environments.previouslyVerifiedVersion2'), current)
          : <p className="muted">{t('environments.noVerifiedDeploymentYet2', { environment })}</p>}
        {current && last && current.runId !== last.runId ? <>
          {state?.state === 'confirmed' ? versionPanel(t('environments.lastSuccessful'), last) : versionPanel(t('environments.previouslyVerifiedVersion2'), current)}
        </> : null}
      </div>
      <div className="uat-activity">
        {active ? <div className="activity-row">
          <div>
            <span className="activity-label">{state?.state === 'unknown' ? t('environments.unverifiedBatch') : t('environments.batchInProgress')}</span>
            <Link to={href(active.runId)}>{active.releaseKey ? `release/${active.releaseKey} ` : ''}#{compactId(active.runId)}</Link>
          </div>
          <div className="meta-line">
            <Sha value={active.candidateSha} /><Time value={active.startedAt} />
            {active.pipeline ? <PipelineLink pipeline={active.pipeline} /> : null}
          </div>
        </div> : null}
        {state?.waitingReason ? <p className="waiting-reason">{waitingText(state)}</p> : null}
        {failures.isError ? <LoadError error={failures.error} retry={() => void failures.refetch()} /> : null}
        {laterFailure ? <div className="activity-row">
          <div>
            <StatusBadge value={deploymentStatuses()[failure.status]} />
            <Link to={href(failure.runId)}>{t('common.build2', { runId: compactId(failure.runId) })}</Link>
          </div>
          <div className="meta-line">
            {failure.reason ? <span>{serverText(failure)}</span> : null}
            {failure.pipeline ? <PipelineLink pipeline={failure.pipeline} /> : null}
          </div>
        </div> : null}
        <div className="queue">
          <h3>{t('environments.waitingToBuild')}<span className="count">{queue.length}</span></h3>
          {queue.length === 0 ? <p className="muted">{t('environments.noQueuedBatches')}</p> : <ol>
            {queue.map((item) => <li key={item.listId}>
              <span>{item.releaseKey ? `release/${item.releaseKey}` : item.listId} <span className="muted">{t('environments.revision', { listRevision: item.listRevision })}</span>
                {board.lists.some((list) => list.id === item.listId && list.priority === 'hotfix') ? <> <HotfixBadge /></> : null}</span>
              <span className="muted">{t('environments.oldest')}<Time value={item.readyAt} /></span>
            </li>)}
          </ol>}
        </div>
      </div>
    </div>
  </section>
}

function Version({ label, version, href, children }: { label: string; version: DeploymentVersion; href: string; children?: ReactNode }) {
  return <div className="version-block">
    <div className="version-head">
      <h3>{label}</h3>
      <Link to={href}>{version.releaseKey ? `release/${version.releaseKey} ` : ''}#{compactId(version.runId)}</Link>
    </div>
    <dl className="version-details">
      <div><dt>{t('common.candidateSha')}</dt><dd><Sha value={version.sha} /></dd></div>
      <div><dt>{t('common.artifact')}</dt><dd><code title={version.artifactId}>{compactId(version.artifactId)}</code></dd></div>
      <div><dt>{t('common.deployedAt')}</dt><dd><Time value={version.deployedAt} /></dd></div>
      <div><dt>CI/CD</dt><dd><PipelineLink pipeline={version.pipeline} /></dd></div>
      {version.routing ? <RoutingReading reading={version.routing} /> : null}
    </dl>
    {children}
  </div>
}
