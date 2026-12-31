import { Link, useLocation } from 'react-router'
import { common } from './i18n/common'

interface CursorPaginationProps {
  label: string
  cursor: string
  nextCursor?: string | null
  pagePath: (cursor?: string) => string
}

export function CursorPagination({ label, cursor, nextCursor, pagePath }: CursorPaginationProps) {
  const { state } = useLocation()
  if (!cursor && !nextCursor) return null

  // 每個瀏覽器歷史項目各自保留來時的游標，空字串代表最新一頁。
  const history: string[] = cursor ? state?.cursorHistory ?? [] : []
  return <nav className="button-row" aria-label={label}>
    {cursor ? <Link className="button" to={pagePath()}>{common.backToLatest}</Link> : null}
    {history.length > 0 ? <Link className="button" to={pagePath(history.at(-1))}
      state={{ cursorHistory: history.slice(0, -1) }}>{common.previousPage}</Link> : null}
    {nextCursor ? <Link className="button" to={pagePath(nextCursor)}
      state={{ cursorHistory: [...history, cursor] }}>{common.nextPage}</Link> : null}
  </nav>
}
