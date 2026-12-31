import { useState } from 'react'
import type { BoardSummary } from './contracts'
import { compactId } from './displayText'
import { RunArtifactPanel } from './RunArtifacts'
import { Sha } from './ui'
import { common } from './i18n/common'
import { environments as t } from './i18n/environments'

type ArtifactRunChoice = { runId: string; label: string; sha?: string; releaseKey?: string }

export function TargetArtifactDownloads({ board, targetId, environment, runs }: {
  board: Pick<BoardSummary, 'id' | 'workspaceId'>
  targetId: string
  environment: string
  runs: (ArtifactRunChoice | undefined)[]
}) {
  const [selection, setSelection] = useState('')
  const options = runs.filter((run, index): run is ArtifactRunChoice => Boolean(run &&
    runs.findIndex((entry) => entry?.runId === run.runId) === index))
  const selected = options.find(({ runId }) => runId === selection) ?? options[0]

  if (!selected) return <p className="muted" role="status">{t.thisEnvironmentHasNoRuns}</p>
  return <div className="artifact-section">
    <div className="artifact-target-context">
      <label>{t.runAndVersion}
        <select value={selected.runId} onChange={(event) => setSelection(event.target.value)}>
          {options.map((run) => <option key={run.runId} value={run.runId}>
            {t.build2(run.label, run.releaseKey ? `${run.releaseKey} · ` : '', compactId(run.runId))}
          </option>)}
        </select>
      </label>
      <p className="meta-line"><span>{common.gitlabEnvironment2}<code>{environment}</code></span>
        <span>{t.candidateSha}<Sha value={selected.sha} /></span></p>
    </div>
    <RunArtifactPanel key={selected.runId} board={board} targetId={targetId} runId={selected.runId} />
  </div>
}
