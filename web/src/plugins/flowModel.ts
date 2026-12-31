import type { Flow, Schema, Step, Values, Version } from './api'
import { t } from '../i18n'

type Groups = Flow['groups']
type Find = (step: Step) => Version | undefined
export type Tone = 'scan' | 'doc' | 'mail' | 'images' | 'library' | 'link' | 'code'

const categories: [pattern: RegExp, tone: Tone, label: () => string][] = [
  [/secur|scan|安全|弱點/i, 'scan', () => t('flows.securityChecks')],
  [/doc|文件/i, 'doc', () => t('flows.documentation')],
  [/notif|mail|通知|郵件/i, 'mail', () => t('flows.notifications')],
  [/artifact|image|產物|映像/i, 'images', () => t('flows.artifactChecks')],
  [/report|audit|報告|稽核/i, 'library', () => t('flows.reports')],
  [/sync|link|integration|跨系統|同步/i, 'link', () => t('flows.integrations')],
]

export function categoryOf(category = ''): { tone: Tone; label: string } {
  const known = categories.find(([pattern]) => pattern.test(category))
  if (known) return { tone: known[1], label: /[^\x00-\x7f]/.test(category) ? category : known[2]() }
  return { tone: 'code', label: !category || category === 'custom' ? t('flows.custom') : category }
}

export function compareVersions(a: string, b: string) {
  return a.localeCompare(b, 'en', { numeric: true })
}

/** 每個範本只取一個代表版本。有已發布版本時取最新已發布版，否則取最新版。 */
export function latestVersions(versions: Version[]) {
  const latest = new Map<string, Version>()
  for (const next of versions) {
    const current = latest.get(next.templateId)
    const rank = (v: Version) => (v.status === 'published' ? 1 : 0)
    if (
      !current ||
      rank(next) > rank(current) ||
      (rank(next) === rank(current) && compareVersions(next.version, current.version) > 0)
    )
      latest.set(next.templateId, next)
  }
  return [...latest.values()]
}

/** 找出引用已不成立的步驟。引用只能指向前面各組中已啟用步驟的相同型別輸出。 */
export function brokenReference(groups: Groups, find: Find) {
  const preceding = new Map<string, Step>()
  for (const group of groups) {
    for (const step of group.steps) {
      const broken = step.bindings?.some((binding) => {
        const source = preceding.get(binding.stepId)
        const output = source && find(source)?.schema.outputs?.find((port) => port.name === binding.output)
        return !output || !find(step)?.schema.inputs?.upstream?.some(
          (port) => port.name === binding.input && port.mediaType === output.mediaType,
        )
      })
      if (broken) return step
    }
    for (const step of group.steps) if (step.enabled) preceding.set(step.id, step)
  }
  return undefined
}

export function missingInputs(step: Step, version?: Version) {
  if (!step.enabled) return []
  return (version?.schema.inputs?.upstream ?? [])
    .filter((port) => port.required && !step.bindings?.some((binding) => binding.input === port.name))
    .map((port) => port.name)
}

export function firstIncomplete(groups: Groups, find: Find) {
  for (const group of groups)
    for (const step of group.steps) {
      const inputs = missingInputs(step, find(step))
      if (inputs.length) return { step, inputs }
    }
  return undefined
}

/** 將步驟放到指定組。target 等於組數時另建一組，小於零時移除。 */
export function placeStep(groups: Groups, step: Step, target: number, groupId: string): Groups {
  const next = groups.map((group) => ({ ...group, steps: group.steps.filter(({ id }) => id !== step.id) }))
  if (target === groups.length) next.push({ id: groupId, steps: [] })
  if (target >= 0) {
    const position = groups[target]?.steps.findIndex(({ id }) => id === step.id) ?? -1
    next[target].steps.splice(position < 0 ? next[target].steps.length : position, 0, step)
  }
  return next.filter((group) => group.steps.length)
}

export function swapGroups(groups: Groups, from: number, to: number): Groups {
  const next = [...groups]
  next.splice(to, 0, ...next.splice(from, 1))
  return next
}

export function effectiveValue(schema: Schema | undefined, name: string, overrides: Values = {}, defaults: Values = {}) {
  return overrides[name] ?? defaults[name] ?? schema?.parameters?.[name]?.default
}

export function stepSummary(step: Step, version?: Version, defaults?: Values) {
  if (!version) return t('flows.versionNotFound')
  if (!step.enabled) return t('flows.disabled')
  const missing = missingInputs(step, version)
  if (missing.length) return t('flows.missingInput', { names: missing.join(t('common.comma')) })
  const { schema } = version
  const check = schema.completion?.check?.parameter
  const name = check && schema.parameters?.[check] ? check : Object.keys(schema.parameters ?? {})[0]
  const value = name && effectiveValue(schema, name, step.overrides, defaults)
  if (value === undefined || value === '') return 'v' + version.version
  return name === check ? t('flows.recommended', { value: String(value) }) : String(value)
}
