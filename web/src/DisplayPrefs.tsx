import { SlidersHorizontal } from 'lucide-react'
import { useId, useSyncExternalStore } from 'react'
import { useLocale } from './i18n'
import { shell as t } from './i18n/shell'

type ThemeChoice = 'system' | 'light' | 'dark'

declare global {
  interface Window {
    /** 由 <head> 的 theme.js 提供，是主題狀態的唯一來源。 */
    dogstackTheme?: { readonly choice: ThemeChoice; readonly dark: boolean; set(value: ThemeChoice): void }
  }
}

const themes = [['system', () => t.system], ['light', () => t.light], ['dark', () => t.dark]] as const
/** 各以自己的語言顯示，不翻譯。 */
const languages = [['zh-TW', '繁體中文'], ['en', 'English']] as const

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
      <span id={id}>{t.theme}</span>
      <div className="ds-switch" role="group" aria-labelledby={id}>
        {themes.map(([value, label]) => <button className="ds-option" type="button" key={value}
          aria-pressed={choice === value} onClick={() => window.dogstackTheme?.set(value)}>{label()}</button>)}
      </div>
    </div>
    <div className="ds-pref">
      <span id={`${id}-language`}>{t.language}</span>
      <div className="ds-switch" role="group" aria-labelledby={`${id}-language`}>
        {languages.map(([value, label]) => <button className="ds-option" type="button" key={value} lang={value}
          aria-pressed={language === value} onClick={() => window.dogstackLocale?.set(value)}>{label}</button>)}
      </div>
    </div>
  </>
}

/** 登入頁右上角的「顯示設定」。 */
export function DisplayPrefsButton() {
  const id = useId()
  return <>
    <button className="ds-prefs-button" type="button" popoverTarget={id}>
      <SlidersHorizontal aria-hidden="true" />{t.display}
    </button>
    <div className="ds-prefs" id={id} popover="auto"><DisplayPrefs /></div>
  </>
}
