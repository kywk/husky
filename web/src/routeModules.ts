// 頁面模組的載入函式。路由以 React.lazy 使用，導覽在游標移入或聚焦時預先載入同一份模組。
export const pages = {
  archives: () => import('./ArchivePage'),
  board: () => import('./BoardPage'),
  boardSettings: () => import('./BoardSettings'),
  environments: () => import('./BoardEnvironmentsPage'),
  governance: () => import('./GovernanceEventsPage'),
  lineSettings: () => import('./DeploymentLineSettings'),
  plugins: () => import('./plugins/Page'),
  release: () => import('./ReleasePage'),
  rollback: () => import('./RollbackPage'),
  runs: () => import('./RunPages'),
  templates: () => import('./DeploymentTemplatesPage'),
  ticket: () => import('./TicketPage'),
  workspaceGitLab: () => import('./WorkspaceGitLab'),
}

/** 展開到導覽連結。載入失敗時不處理，React.lazy 在實際換頁時會重試並顯示錯誤。 */
export function preload(page: keyof typeof pages) {
  const load = () => { pages[page]().catch(() => {}) }
  return { onPointerEnter: load, onFocus: load }
}
