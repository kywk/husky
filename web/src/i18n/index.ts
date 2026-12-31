import { createElement, Fragment, useSyncExternalStore } from 'react'
import type { ReactNode } from 'react'

export type Locale = 'zh-TW' | 'en'
/** 代入句子的值。 */
export type V = string | number
interface Table { [key: string]: string | ((...values: never[]) => string) | Record<string, string> }

declare global {
  interface Window {
    /** 由 <head> 的 theme.js 提供，是語言狀態的唯一來源。 */
    dogstackLocale?: { readonly value: Locale; set(value: Locale): void }
  }
}

export const locale = (): Locale => (typeof window === 'undefined' ? undefined : window.dogstackLocale?.value) ?? 'zh-TW'

function subscribe(onChange: () => void) {
  window.addEventListener('dogstack:locale', onChange)
  return () => window.removeEventListener('dogstack:locale', onChange)
}

/** 訂閱語言。App 根層已訂閱，memo 元件與依賴文字的 effect、useMemo 需自行使用。 */
export const useLocale = () => useSyncExternalStore(subscribe, locale, locale)

/** 合併兩份對照表。每次取值都依目前語言，請在渲染時讀取，不要存進常數或 state。 */
export function messages<T extends Table>(zh: T, en: T): Readonly<T> {
  const table = {}
  for (const key of Object.keys(zh)) {
    Object.defineProperty(table, key, { enumerable: true, get: () => (locale() === 'en' ? en : zh)[key] })
  }
  return table as T
}

/** 英文數量與單複數，例如 1 card、2 cards。 */
export const plural = (count: V, one: string, other: string) => `${number(count)} ${unit(count, one, other)}`

export const unit = (count: V, one: string, other: string) => Number(count) === 1 ? one : other

export const number = (value: V) => typeof value === 'number' ? value.toLocaleString(locale()) : value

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
