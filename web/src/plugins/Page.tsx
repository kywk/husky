import { Operations } from './Operations'
import { Runs } from './Runs'
import { Editor } from './Editor'
import './style.css'
import { Library } from './Library'
import { Assets } from './Assets'
import { useParams } from 'react-router'
import { scope, useRead, type Capabilities } from './api'
import { Empty, LoadError, Loading } from '../ui'
import { plugins as t } from '../i18n/plugins'

export default function PluginPage() {
  const { workspaceId: workspace = '', boardId: board, section = '' } = useParams()
  const base = scope(workspace, board)
  const caps = useRead<Capabilities>(base, '/capabilities', true, 30000)
  if (!(board ? ['flows', 'runs'] : ['templates', 'images', 'usage', 'credentials']).includes(section))
    return <Empty page={!board} title={t.featureNotFound} />
  if (caps.error) return <LoadError error={caps.error} retry={() => void caps.refetch()} />
  if (!caps.data) return <Loading />
  if (!caps.data.enabled) return <Empty page={!board} title={t.pluginsArentEnabled} />
  if (!caps.data.read) return <Empty page={!board} title={t.youDontHavePermissionTo} />
  if (section === 'flows' && caps.data.design === false) return <Empty page={!board} title={t.flowEditingIsntAvailableYet} />
  const View =
    section === 'runs'
      ? Runs
      : section === 'flows'
        ? Editor
        : section === 'templates'
          ? Library
          : section === 'images' || section === 'credentials'
            ? Assets
            : Operations
  return (
    <section className={'pl' + (section === 'flows' ? ' flow-page' : '')}>
      <View
        key={base + section + JSON.stringify(caps.data)}
        {...{ base, workspace, board, section, caps: caps.data }}
      />
    </section>
  )
}
