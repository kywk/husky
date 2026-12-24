import { useQuery } from '@tanstack/react-query'
import { request, apiSessionScope } from '../api'

export type Capabilities = Record<
  'enabled' | 'read' | 'manage' | 'edit' | 'develop' | 'operate' | 'platform',
  boolean
> & { design?: boolean }
export type Values = Record<string, string | number | boolean>
export interface Port {
  name: string
  mediaType: string
  required: boolean
}
export interface Schema {
  parameters: Record<
    string,
    {
      type: 'integer' | 'string' | 'select' | 'boolean'
      label: string
      default?: Values[string]
      min?: number
      max?: number
      choices?: string[]
      overridable: boolean
    }
  >
  inputs: { source: string; artifacts: string; upstream: Port[] }
  outputs: Port[]
  runtime: { imageId: string }
  connections?: unknown[]
  completion?: { check?: { operator?: string; parameter: string } }
}
export interface Version {
  id: string
  templateId: string
  versionId: string
  revision?: number
  version: string
  name: string
  displayName: string
  category: string
  yaml: string
  schema: Schema
  status: string
}
export interface Step {
  id: string
  versionId: string
  enabled: boolean
  overrides: Values
  onError: string
  bindings?: { input: string; stepId: string; output: string }[]
}
export interface Flow {
  lineId: string
  stageId: string
  revision: number
  enabled: boolean
  trigger: string
  latest?: Run
  groups: { id: string; steps: Step[] }[]
  topologyRevision: number
  defaultsRevision: number
  source: { mode: string; scriptVersionId?: string }
  artifacts?: { job: string; paths: string[] }
}
export interface Result {
  id: string
  execution: string
  check?: string
  score?: number
  threshold?: number
  reason?: string
}
export interface Run extends Result {
  boardId: string
  lineId: string
  stageId: string
  targetId: string
  sourceRunId: string
  attemptId: string
  pipelineId: string
  flowRevision: number
  kind: string
  revision: number
  steps: (Result & { versionId?: string })[]
  createdAt?: string
}
export const enc = encodeURIComponent
export const scope = (workspace: string, board?: string) =>
  (board ? '/boards/' + enc(board) : '/workspaces/' + enc(workspace)) + '/plugins'
export const key = (base: string) => ['plugins', apiSessionScope(), base] as const

export function useRead<T>(base: string, path: string, enabled = true, interval?: number) {
  return useQuery({
    queryKey: [...key(base), path],
    queryFn: ({ signal }) => request<T>(base + path, { signal }),
    enabled,
    retry: false,
    refetchInterval: interval,
    refetchOnWindowFocus: 'always',
  })
}
export function useList<T>(base: string, path: string, enabled = true, interval?: number) {
  return useQuery({
    queryKey: [...key(base), path, 'items'],
    enabled,
    retry: false,
    refetchInterval: interval,
    queryFn: async ({ signal }) => {
      const rows: T[] = []
      let cursor = ''
      do {
        const suffix = cursor ? (path.includes('?') ? '&' : '?') + 'cursor=' + enc(cursor) : ''
        const page = await request<{ items: T[]; nextCursor?: string }>(base + path + suffix, { signal })
        rows.push(...page.items)
        cursor = page.nextCursor || ''
      } while (cursor)
      return rows
    },
  })
}
// 內網 HTTP 也能以 Web Crypto 建立獨立的命令與實例識別碼。
export function newId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) => n.toString(16).padStart(2, '0')).join('')
}
export function write<T>(path: string, body: unknown, method: 'POST' | 'PUT' = 'POST', id = newId()) {
  return request<T>(path, {
    method,
    headers: { 'Idempotency-Key': id },
    body: body instanceof FormData ? body : JSON.stringify(body),
  })
}
export interface PanelProps {
  base: string
  workspace: string
  board?: string
  caps: Capabilities
  section: string
}
