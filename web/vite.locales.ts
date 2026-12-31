/** 每種語言一個檔案。預設語言隨主程式載入，獨立成檔可單獨快取。 */
export const localeChunk = {
  debugName: 'locale',
  name: (id: string) => `locale-${/[\\/]locales[\\/]([^\\/]+)[\\/]/.exec(id)![1]}`,
  test: /[\\/]locales[\\/][^\\/]+[\\/][^\\/]+\.json$/,
}
