import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { activateBrowserSession, activateWorkspaceRequests, api, ApiError, isUnavailable, setBearerToken, shareTagged } from '../src/api'
import type { Board } from '../src/contracts'

const send = vi.fn<(url: string, init: RequestInit) => Promise<Response>>()
const json = (body: unknown, init?: ResponseInit) => Response.json(body, init)
const sent = (index = 0) => ({ url: send.mock.calls[index][0], init: send.mock.calls[index][1], headers: new Headers(send.mock.calls[index][1].headers) })
const signal = () => new AbortController().signal
let cleanup: (() => void)[] = []

beforeEach(() => vi.stubGlobal('fetch', send))
afterEach(() => {
  cleanup.forEach((run) => run())
  cleanup = []
  setBearerToken('')
  send.mockReset()
  vi.unstubAllGlobals()
})

test('具名工作階段只在寫入時帶 CSRF，讀寫都不使用快取', async () => {
  cleanup.push(activateBrowserSession('csrf', () => {}, 'alice'))
  send.mockImplementation(async () => json({}))
  await api.boardSettings('a/b', signal())
  await api.updateBoardSettings('a/b', {})
  expect(sent(0).url).toBe('/api/v1/boards/a%2Fb/settings')
  expect(sent(0).headers.has('X-CSRF-Token')).toBe(false)
  expect(sent(1).headers.get('X-CSRF-Token')).toBe('csrf')
  expect(sent(1).init).toMatchObject({ cache: 'no-store', credentials: 'same-origin', mode: 'same-origin' })
})

test('具名工作階段啟用時不送出開發 Token', async () => {
  setBearerToken('development')
  send.mockImplementation(async () => json([]))
  await api.workspaces()
  cleanup.push(activateBrowserSession('csrf', () => {}, 'alice'))
  await api.workspaces()
  expect(sent(0).headers.get('Authorization')).toBe('Bearer development')
  expect(sent(1).headers.has('Authorization')).toBe(false)
})

test('401 使工作階段失效一次，並中止同一工作階段的其他請求', async () => {
  const expire = vi.fn()
  cleanup.push(activateBrowserSession('csrf', expire, 'alice'))
  send.mockImplementationOnce((_, init) => new Promise((_, reject) =>
    init.signal!.addEventListener('abort', () => reject(init.signal!.reason))))
  const pending = api.workspaces()
  send.mockResolvedValueOnce(json({ code: 'unauthenticated' }, { status: 401 }))
  await expect(api.workspaces()).rejects.toThrow('登入已失效')
  await expect(pending).rejects.toMatchObject({ name: 'AbortError' })
  expect(expire).toHaveBeenCalledOnce()
})

test('離開工作區會中止該區請求，工作區清單不受影響', async () => {
  const leave = activateWorkspaceRequests()
  let finish: (response: Response) => void
  send.mockImplementation(() => new Promise((resolve) => { finish = resolve }))
  const boards = api.boards('commerce', signal())
  leave()
  finish!(json([]))
  await expect(boards).rejects.toMatchObject({ name: 'AbortError' })

  cleanup.push(activateWorkspaceRequests())
  const list = api.workspaces()
  finish!(json([{ id: 'commerce' }]))
  await expect(list).resolves.toEqual([{ id: 'commerce' }])
})

test('錯誤回應保留狀態、代碼與細節，並轉成可理解的說明', async () => {
  const failure = async (status: number, body: unknown) => {
    send.mockResolvedValueOnce(body === undefined ? new Response('<html>', { status }) : json(body, { status }))
    return api.workspaces().then(() => undefined, (error: unknown) => error)
  }
  expect(await failure(409, { code: 'revision_conflict', message: '已由他人更新', details: { currentRevision: 5 } }))
    .toMatchObject({ status: 409, code: 'revision_conflict', message: '已由他人更新', details: { currentRevision: 5 } })
  expect(await failure(422, { error: { code: 'invalid', message: '格式不符', field: 'name' } }))
    .toMatchObject({ code: 'invalid', message: '格式不符', details: { field: 'name' } })
  expect(await failure(502, undefined)).toMatchObject({ status: 502, message: 'Husky API 回應 HTTP 502。' })
  expect(await failure(403, {})).toMatchObject({ message: '你的身分無法執行這項操作。' })
  send.mockRejectedValueOnce(new TypeError('network'))
  await expect(api.workspaces()).rejects.toThrow('無法連線至 Husky API')
  send.mockResolvedValueOnce(new Response('<html>', { headers: { 'content-type': 'text/html' } }))
  await expect(api.workspaces()).rejects.toThrow('回應格式錯誤')
})

test('304 沿用原物件，結構共享後仍帶同一版本標籤，內容改變時換新', async () => {
  const body = { id: 'payments', revision: 1, lists: [] }
  send.mockResolvedValueOnce(json(body, { headers: { ETag: 'W/"1"' } }))
  const first = await api.board('payments', signal())
  send.mockResolvedValueOnce(new Response(null, { status: 304 }))
  expect(await api.board('payments', signal(), first)).toBe(first)
  expect(sent(1).headers.get('If-None-Match')).toBe('W/"1"')

  send.mockResolvedValueOnce(json(body, { headers: { ETag: 'W/"2"' } }))
  const shared = shareTagged<Board>(first, await api.board('payments', signal(), first))
  expect(shared).toBe(first)
  send.mockResolvedValueOnce(json({ ...body, revision: 2 }))
  const changed = shareTagged<Board>(shared, await api.board('payments', signal(), shared))
  expect(sent(3).headers.get('If-None-Match')).toBe('W/"2"')
  expect(changed.revision).toBe(2)
  send.mockResolvedValueOnce(json(body))
  await api.board('payments', signal(), changed)
  expect(sent(4).headers.has('If-None-Match')).toBe(false)
})

test('只有無法存取的狀態停止輪詢', () => {
  expect([401, 403, 404].every((status) => isUnavailable(new ApiError(status, '')))).toBe(true)
  expect([409, 500].some((status) => isUnavailable(new ApiError(status, '')))).toBe(false)
  expect(isUnavailable(new Error('offline'))).toBe(false)
})
