import { ApiError } from '../api'
import { labels, t } from '../i18n'

const messages = (): Record<string, string> => labels('flows.messages')

export function explainCode(code: string) {
  if (code.startsWith('invalid_parameter_')) return t('flows.valueOfParameterIsOutside', { slice: code.slice(18) })
  if (code.startsWith('invalid_limit_')) return t('flows.resourceLimitIsOutsideAllowed', { slice: code.slice(14) })
  return messages()[code]
}

export function explain(error: unknown) {
  if (!(error instanceof Error)) return t('flows.actionDidntFinishTryAgain')
  const code = error instanceof ApiError ? error.code : undefined
  if (!code) return error.message
  return explainCode(code) ?? (error.message && error.message !== code ? error.message : t('flows.actionDidntFinish', { code }))
}
