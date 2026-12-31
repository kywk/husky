import { t } from './i18n'
import type { BoardSummary } from './contracts'

export const boardName = ({ name, repository }: BoardSummary) =>
  name || repository.path?.split('/').at(-1) || repository.projectId || t('common.serviceBoard')
