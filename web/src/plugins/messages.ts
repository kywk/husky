import { ApiError } from '../api'
import { flows as t } from '../i18n/flows'

const messages = (): Record<string, string> => t.messages

export function explainCode(code: string) {
  if (code.startsWith('invalid_parameter_')) return t.valueOfParameterIsOutside(code.slice(18))
  if (code.startsWith('invalid_limit_')) return t.resourceLimitIsOutsideAllowed(code.slice(14))
  return messages()[code]
}

export function explain(error: unknown) {
  if (!(error instanceof Error)) return t.actionDidntFinishTryAgain
  const code = error instanceof ApiError ? error.code : undefined
  if (!code) return error.message
  return explainCode(code) ?? (error.message && error.message !== code ? error.message : t.actionDidntFinish(code))
}
