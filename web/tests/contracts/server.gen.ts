// 由 internal/server 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/server -run APIContract，再執行 npm run typecheck。
import type { NamedSession } from '../../src/api'
import type { BoardConfiguration, BoardSummary, BoardSyncStatus, GitLabProjectPage, Workspace, WorkspaceGitLab } from '../../src/contracts'

export const workspaces = [
  {
    "id": "sample",
    "name": "sample",
    "canManageDeploymentTemplates": true,
    "canManageGitLab": true
  }
] satisfies Workspace[]

export const boards = [
  {
    "id": "sample",
    "workspaceId": "sample",
    "name": "sample",
    "repository": {
      "provider": "sample",
      "instance": "sample",
      "projectId": "sample",
      "path": "sample"
    },
    "revision": 1
  }
] satisfies BoardSummary[]

export const boardSettings = {
  "baseBranch": "sample",
  "ticketBranchPattern": "sample",
  "ticketKeyPattern": "sample",
  "scanIntervalSeconds": 1,
  "debounceSeconds": 1,
  "debounceMaxSeconds": 1,
  "environments": {
    "DEV": "sample",
    "SIT": "sample",
    "UAT": "sample"
  },
  "productionEnvironment": "sample",
  "ticketBranchPatterns": [
    "sample"
  ],
  "connection": {
    "id": "sample",
    "baseUrl": "sample",
    "credentialRef": "sample",
    "webhookSecretRef": "sample",
    "workspaceManaged": true
  }
} satisfies BoardConfiguration

export const workspaceGitLab = {
  "baseUrl": "sample",
  "groupIdentifier": "sample",
  "includeSubgroups": true,
  "skipTlsVerify": true,
  "authentication": "token",
  "credentialRef": "sample",
  "webhookSecretRef": "sample",
  "revision": 1
} satisfies WorkspaceGitLab

export const gitLabProjects = {
  "items": [
    {
      "id": "sample",
      "name": "sample",
      "path": "sample",
      "defaultBranch": "sample",
      "visibility": "sample",
      "archived": true,
      "registered": true,
      "boardId": "sample"
    }
  ],
  "nextCursor": "sample"
} satisfies GitLabProjectPage

export const boardSync = {
  "lastScanAt": "2026-01-02T03:04:05Z",
  "lastSuccessfulScanAt": "2026-01-02T03:04:05Z",
  "scanError": "sample",
  "eventError": "sample"
} satisfies BoardSyncStatus

export const session = {
  "user": {
    "id": "sample",
    "displayName": "sample",
    "email": "sample"
  },
  "expiresAt": "2026-01-02T03:04:05Z",
  "csrfToken": "sample"
} satisfies NamedSession
