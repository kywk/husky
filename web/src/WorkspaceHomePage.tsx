import { ArrowRight, Plus } from 'lucide-react'
import { Link } from 'react-router'
import logo from './assets/logo.webp'
import { boardName, boardUrl, useWorkspace, workspaceUrl } from './routes'
import { Empty } from './ui'

export function WorkspaceHomePage() {
  const { workspace, boards } = useWorkspace()
  return <section className="page-stack workspace-home" aria-labelledby="workspace-home-title">
    <header className="workspace-home-intro">
      <div>
        <h1 id="workspace-home-title">環境部署總覽</h1>
        <p>{boards.length} 個服務</p>
      </div>
      <img src={logo} alt="" width={1014} height={872} />
    </header>
    {boards.length ? <section className="surface workspace-services" aria-labelledby="workspace-service-title">
      <h2 id="workspace-service-title">服務看板</h2>
      <ul className="link-list">
        {boards.map((board) => <li key={board.id}>
          <Link to={boardUrl(workspace.id, board.id)}>
            <span>{boardName(board)}<code>{board.repository.path || board.repository.projectId}</code></span>
            <ArrowRight size={17} aria-hidden="true" />
          </Link>
        </li>)}
      </ul>
    </section> : <Empty title="此工作區尚無服務">
      {workspace.canManageGitLab !== false ? <Link className="button primary" to={`${workspaceUrl(workspace.id)}/boards/new`}>
        <Plus size={17} aria-hidden="true" />接入服務
      </Link> : null}
    </Empty>}
  </section>
}
