import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, test } from 'vitest'
import { ExternalTicket } from '../src/TicketTools'
import { PipelineLink, Time } from '../src/ui'

const ticket = (url?: string) => renderToStaticMarkup(createElement(ExternalTicket, { url, ticketKey: 'PAY-1' }))

test('外部議題只連往不含帳密的 HTTP 網址', () => {
  expect(ticket('https://jira.example.com/PAY-1')).toContain('href="https://jira.example.com/PAY-1"')
  expect(ticket('https://jira.example.com/PAY-1')).toContain('rel="noreferrer"')
  for (const url of [undefined, '', 'javascript:alert(1)', '//evil.example', 'https://', 'https://user:pw@jira.example.com/'])
    expect(ticket(url)).toBe('')
})

test('Pipeline 網址無效時仍顯示編號', () => {
  const link = (url: string) => renderToStaticMarkup(createElement(PipelineLink, { pipeline: { id: 7, url } as never }))
  expect(link('https://gitlab.example.com/7')).toContain('<a ')
  for (const url of ['', 'javascript:alert(1)']) {
    expect(link(url)).toContain('Pipeline #7')
    expect(link(url)).not.toContain('<a')
  }
})

test('缺漏與 Go 零值時間顯示破折號', () => {
  for (const value of [undefined, 'bad', '0001-01-01T00:00:00Z'])
    expect(renderToStaticMarkup(createElement(Time, { value }))).toBe('—')
})
