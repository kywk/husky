import { expect, test } from 'vitest'
import { boardName } from '../src/boardName'
import { boardEnvironmentsUrl, boardUrl, cardDetailUrl, lineSettingsUrl, rollbackUrl, runHistoryUrl, runUrl, ticketUrl } from '../src/routes'

test('路徑片段與查詢參數一律編碼', () => {
  expect(boardUrl('w/1', 'b?2')).toBe('/workspaces/w%2F1/boards/b%3F2')
  expect(ticketUrl('w', 'PAY-1/甲')).toBe('/workspaces/w/tickets/PAY-1%2F%E7%94%B2')
  expect(runUrl('w', 'b', '#1')).toBe('/workspaces/w/boards/b/runs/%231')
  expect(cardDetailUrl('w', 'b', 'a&b')).toBe('/workspaces/w/boards/b?card=a%26b&detail=1')
  expect(lineSettingsUrl('w', 'b', { target: 'uat', line: 'default', stage: 'sit' }))
    .toBe('/workspaces/w/boards/b/lines/settings?section=targets&target=uat&line=default&stage=sit')
})

test('選填參數空白時不留下問號', () => {
  const board = '/workspaces/w/boards/b'
  expect(ticketUrl('w')).toBe('/workspaces/w/tickets')
  expect(boardEnvironmentsUrl('w', 'b')).toBe(`${board}/environments`)
  expect(runHistoryUrl('w', 'b')).toBe(`${board}/runs`)
  expect(runHistoryUrl('w', 'b', undefined, 'c')).toBe(`${board}/runs?cursor=c`)
  expect(lineSettingsUrl('w', 'b')).toBe(`${board}/lines/settings`)
  expect(rollbackUrl('w', 'b')).toBe(`${board}/archives/rollback`)
})

test('服務名稱依序採用自訂名稱、專案末段與專案 ID', () => {
  const board = { id: 'b', workspaceId: 'w', name: '', repository: { provider: '', instance: '', baseUrl: '', projectId: '7', path: 'team/cms' } }
  expect(boardName({ ...board, name: 'CMS' })).toBe('CMS')
  expect(boardName(board)).toBe('cms')
  expect(boardName({ ...board, repository: { ...board.repository, path: '' } })).toBe('7')
})
