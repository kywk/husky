import { Runs } from './Runs'
import { Editor } from './Editor'
import './style.css'
import { Library } from './Library'
import { Assets } from './Assets'
import { useParams } from 'react-router'
import { scope, useRead, useList, type Capabilities, type PanelProps } from './api'
import { LoadError, Loading } from '../ui'

export default function PluginPage() {
  const { workspaceId: workspace = '', boardId: board, section = '' } = useParams()
  const base = scope(workspace, board)
  const caps = useRead<Capabilities>(base, '/capabilities', true, 30000)
  if (!(board ? ['flows', 'runs'] : ['templates', 'images', 'usage', 'credentials']).includes(section))
    return <p>找不到此功能。</p>
  if (caps.error) return <LoadError error={caps.error} retry={() => void caps.refetch()} />
  if (!caps.data) return <Loading />
  if (!caps.data.enabled || !caps.data.read) return <p>{caps.data.enabled ? '沒有外掛讀取權限' : '外掛未啟用'}</p>
  const View =
    section === 'runs'
      ? Runs
      : section === 'flows'
        ? Editor
        : section === 'templates'
          ? Library
          : section === 'images' || section === 'credentials'
            ? Assets
            : Panel
  return (
    <section className="pl">
      <View
        key={base + section + JSON.stringify(caps.data)}
        {...{ base, workspace, board, section, caps: caps.data }}
      />
    </section>
  )
}

function Panel({ base, section }: PanelProps) {
  const rows = useList<{ id: string; displayName?: string; stageId?: string; alias?: string }>(
    base,
    '/' + section,
    section !== 'usage',
  )
  const usage = useRead<{ usedBytes: number }>(base, '/usage', section === 'usage')
  const active = section === 'usage' ? usage : rows
  if (active.error) return <LoadError error={active.error} retry={() => void active.refetch()} />
  if (active.isPending) return <Loading />
  if (usage.data) return <p>已使用 {usage.data.usedBytes} bytes</p>
  return rows.data?.length ? (
    <ul>
      {rows.data.map((item, i) => (
        <li key={i}>{item.displayName || item.stageId || item.alias || item.id}</li>
      ))}
    </ul>
  ) : (
    <p>尚無資料</p>
  )
}
