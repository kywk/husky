import { RotateCw, SlidersHorizontal } from 'lucide-react'
import { useEffect, useId, useRef, useSyncExternalStore } from 'react'
import { i18n, switchLanguage, t, useFailedLanguage, useLocale } from './i18n'

type ThemeChoice = 'system' | 'light' | 'dark'

declare global {
  interface Window {
    /** 由 <head> 的 theme.js 提供，是主題狀態的唯一來源。 */
    dogstackTheme?: { readonly choice: ThemeChoice; readonly dark: boolean; set(value: ThemeChoice): void }
  }
}

const themes = [['system', () => t('shell.system')], ['light', () => t('shell.light')], ['dark', () => t('shell.dark')]] as const

function subscribe(onChange: () => void) {
  window.addEventListener('dogstack:theme', onChange)
  return () => window.removeEventListener('dogstack:theme', onChange)
}

/** 主題與語言共用的選單內容，每個偏好一列。 */
export function DisplayPrefs() {
  const id = useId()
  const language = useLocale()
  const choice = useSyncExternalStore(subscribe, () => window.dogstackTheme?.choice ?? 'system')
  return <>
    <div className="ds-pref">
      <span id={id}>{t('shell.theme')}</span>
      <div className="ds-switch" role="group" aria-labelledby={id}>
        {themes.map(([value, label]) => <button className="ds-option" type="button" key={value}
          aria-pressed={choice === value} onClick={() => window.dogstackTheme?.set(value)}>{label()}</button>)}
      </div>
    </div>
    <div className="ds-pref">
      <span id={`${id}-language`}>{t('shell.language')}</span>
      {i18n.locales.length > 3
        ? <select aria-labelledby={`${id}-language`} value={language} onChange={event => switchLanguage(event.target.value)}>
          {i18n.locales.map(({ tag, name }) => <option key={tag} value={tag} lang={tag}>{name}</option>)}
        </select>
        : <div className="ds-switch" role="group" aria-labelledby={`${id}-language`}>
            {i18n.locales.map(({ tag, name }) => <button className="ds-option" type="button" key={tag} lang={tag}
              aria-pressed={language === tag} onClick={() => switchLanguage(tag)}>{name}</button>)}
          </div>}
    </div>
  </>
}

/** 登入頁右上角的「顯示設定」。 */
export function DisplayPrefsButton() {
  const id = useId()
  return <>
    <button className="ds-prefs-button" type="button" popoverTarget={id}>
      <SlidersHorizontal aria-hidden="true" />{t('shell.display')}
    </button>
    <div className="ds-prefs" id={id} popover="auto"><DisplayPrefs /></div>
  </>
}

/** 語言包載入失敗的提示。放在最上層，選單開啟時仍看得到。 */
export function LanguageNotice() {
  const tag = useFailedLanguage()
  const notice = useRef<HTMLDivElement>(null)
  useEffect(() => { notice.current?.showPopover() }, [tag])
  if (!tag) return null
  return <div ref={notice} className="notice notice-warning language-notice" role="alert" popover="manual">
    <p>{t('shell.languageNotLoaded')}</p>
    <button className="button" type="button" onClick={() => switchLanguage(tag)}>
      <RotateCw size={15} aria-hidden="true" />{t('shell.tryAgain')}
    </button>
  </div>
}
