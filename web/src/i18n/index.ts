import { createElement, Fragment, useSyncExternalStore } from 'react'
import type { ReactNode } from 'react'
import manifest from '../../locales/manifest.json'
import type { EnvironmentStatus, ServerMessage } from '../contracts'
import { createI18n } from './dogstack-i18n'
import type { KeysOf } from './dogstack-i18n'
import { initial, load } from './packs'

declare global {
  interface Window {
    /** 由 <head> 的 theme.js 提供，保存語言選擇。 */
    dogstackLocale?: { readonly value: string; set(value: string): void }
  }
}

/** 原文語言包決定可用的鍵，缺鍵時型別檢查失敗。 */
interface Source {
  board: typeof import('../../locales/zh-TW/board.json')
  common: typeof import('../../locales/zh-TW/common.json')
  demo: typeof import('../../locales/zh-TW/demo.json')
  environments: typeof import('../../locales/zh-TW/environments.json')
  flows: typeof import('../../locales/zh-TW/flows.json')
  lines: typeof import('../../locales/zh-TW/lines.json')
  overview: typeof import('../../locales/zh-TW/overview.json')
  plugins: typeof import('../../locales/zh-TW/plugins.json')
  releases: typeof import('../../locales/zh-TW/releases.json')
  runs: typeof import('../../locales/zh-TW/runs.json')
  settings: typeof import('../../locales/zh-TW/settings.json')
  shell: typeof import('../../locales/zh-TW/shell.json')
  tickets: typeof import('../../locales/zh-TW/tickets.json')
  webhooks: typeof import('../../locales/zh-TW/webhooks.json')
}
type Key = KeysOf<Source>
type Group = Key extends infer K ? K extends `${infer N}.${infer G}.${string}` ? `${N}.${G}` : never : never
type Member<G extends string> = Key extends infer K ? K extends `${G}.${infer M}` ? M : never : never

export const i18n = createI18n<Key>({ manifest, initial, load })
/** 請在渲染時取用，不要存進常數或 state，切換語言後才會一起更新。 */
export const t = i18n.t

/** 以代碼對應名稱的一組文字，例如 labels('flows.states')。 */
export function labels<G extends Group>(group: G) {
  const [namespace, name] = group.split('.')
  const keys = Object.keys(initial.pack[namespace]).filter(key => key.startsWith(name + '.'))
  return Object.fromEntries(keys.map(key => [key.slice(name.length + 1), t(`${namespace}.${key}` as Key)])) as Record<Member<G>, string>
}

/** 後端固定句，中文介面顯示原文。 */
export const serverText = ({ reason, reasonCode, reasonParams }: ServerMessage) => i18n.server(reasonCode, reasonParams, reason ?? '')

export const waitingText = (state: EnvironmentStatus) =>
  i18n.server(state.waitingReasonCode, state.waitingReasonParams, state.waitingReason ?? '')

const current = () => i18n.locale

/** 訂閱語言。App 根層已訂閱，memo 元件與依賴文字的 effect、useMemo 需自行使用。 */
export const useLocale = () => useSyncExternalStore(i18n.subscribe, current, current)

let failed: string | undefined
const failure = new Set<() => void>()
function setFailed(tag?: string) {
  failed = tag
  for (const notify of failure) notify()
}
i18n.onError = () => setFailed(window.dogstackLocale?.value ?? manifest.default)
i18n.subscribe(() => setFailed())

/** 語言包載入失敗時保留目前語言，由 LanguageNotice 提示重試。 */
export function switchLanguage(tag: string) {
  setFailed()
  i18n.set(tag).catch(() => setFailed(tag))
}

/** 載入失敗的語言，沒有時為 undefined。 */
export const useFailedLanguage = () => useSyncExternalStore(notify => {
  failure.add(notify)
  return () => failure.delete(notify)
}, () => failed)

function Live({ text }: { text: () => ReactNode }) {
  useLocale()
  return createElement(Fragment, null, text())
}

/** 存進 state 的訊息，切換語言後仍會更新。 */
export const live = (text: () => ReactNode): ReactNode => createElement(Live, { text })

/** 由前端產生的錯誤，讀取 message 時才決定語言。 */
export function localError(text: () => string) {
  return withMessage(new Error(), text)
}

export function withMessage<T extends Error>(error: T, text: () => string) {
  return Object.defineProperty(error, 'message', { configurable: true, get: text })
}
