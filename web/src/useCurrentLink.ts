import { useLayoutEffect, useRef } from 'react'
import { useLocation } from 'react-router'
import type { BoardSummary } from './contracts'
import type { Capabilities } from './plugins/api'

// Keep deep links visible without scrolling the page away from its content.
// The links can arrive after the route when boards or permissions load.
export function useCurrentLink(permissions?: Capabilities, boards?: BoardSummary[], layout?: string) {
  const { pathname } = useLocation()
  const navigation = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const nav = navigation.current
    const link = nav?.querySelector<HTMLElement>('[aria-current="page"]')
    if (!nav || !link) return
    const reveal = () => {
      const item = link.getBoundingClientRect()
      const bounds = nav.getBoundingClientRect()
      if (item.left < bounds.left || item.right > bounds.right) nav.scrollLeft += item.left - bounds.left
      if (item.top < bounds.top || item.bottom > bounds.bottom) nav.scrollTop += item.top - bounds.top
    }
    const observer = new ResizeObserver(reveal)
    observer.observe(nav)
    reveal()
    return () => observer.disconnect()
  }, [pathname, boards, permissions, layout])
  return navigation
}
