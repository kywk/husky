function storageKey(userId?: string) {
  return `husky:last-workspace:${import.meta.env.BASE_URL}:${userId === undefined ? 'development' : `user:${userId}`}`
}

export function loadLastWorkspace(userId?: string) {
  try {
    return window.localStorage.getItem(storageKey(userId))
  } catch {
    return null
  }
}

export function rememberWorkspace(workspaceId: string, userId?: string) {
  try {
    window.localStorage.setItem(storageKey(userId), workspaceId)
  } catch {
    // 瀏覽器停用儲存時仍能從可見清單進入工作區。
  }
}
