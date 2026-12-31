import { RotateCw } from 'lucide-react'
import { Component } from 'react'
import type { ReactNode } from 'react'
import { Dialog, Notice } from './ui'
import { t } from './i18n'

// Chrome、Firefox、Safari 與 Vite 預載在分段檔案載入失敗時的訊息。
const chunkError = /dynamically imported module|Importing a module script failed|Unable to preload CSS/i

interface Props {
  children: ReactNode
  /** 值改變時（例如換頁）清除錯誤，重新嘗試顯示內容。 */
  resetKey?: string
  /** 原內容是對話框時，錯誤提示也以可關閉的對話框呈現。 */
  dialog?: { title: string; onClose: () => void }
}

interface State {
  error: unknown
  failed: boolean
  resetKey?: string
}

export class PageErrorBoundary extends Component<Props, State> {
  state: State = { error: null, failed: false, resetKey: this.props.resetKey }

  static getDerivedStateFromError(error: unknown) {
    return { error, failed: true }
  }

  static getDerivedStateFromProps({ resetKey }: Props, state: State) {
    return resetKey === state.resetKey ? null : { error: null, failed: false, resetKey }
  }

  render() {
    const { children, dialog } = this.props
    const { error, failed } = this.state
    if (!failed) return children
    const outdated = error instanceof Error && chunkError.test(error.message)
    const prompt = <div role="alert">
      <Notice tone={outdated ? 'warning' : 'danger'}>
        <p>{outdated
          ? t('shell.thisPageCouldntBeLoaded')
          : t('shell.somethingWentWrongAndThis')}</p>
        <button className="button" type="button" onClick={() => window.location.reload()}>
          <RotateCw size={15} aria-hidden="true" />{t('shell.reloadPage')}
        </button>
      </Notice>
    </div>
    return dialog ? <Dialog title={dialog.title} onClose={dialog.onClose}>{prompt}</Dialog> : prompt
  }
}
