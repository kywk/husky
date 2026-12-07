// 由 internal/artifacts 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/artifacts -run APIContract，再執行 npm run typecheck。
import type { RunArtifactPage } from '../../src/artifactContracts'

export const runArtifacts = {
  "boardId": "sample",
  "runId": "sample",
  "items": [
    {
      "id": "sample",
      "boardId": "sample",
      "runId": "sample",
      "candidateId": "sample",
      "targetId": "sample",
      "operationId": "sample",
      "pipelineId": "sample",
      "jobId": "sample",
      "candidateSha": "sample",
      "deploymentArtifactId": "sample",
      "path": "sample",
      "filename": "sample",
      "sizeBytes": 1,
      "sha256": "sample",
      "receivedAt": "2026-01-02T03:04:05Z",
      "expiresAt": "2026-01-02T03:04:05Z",
      "state": "available"
    }
  ],
  "nextCursor": "sample"
} satisfies RunArtifactPage
