import { ApiError } from '../api'

const messages: Record<string, string> = {
  revision_conflict: '設定已由他人更新。請重讀目前設定，再決定是否保留草稿。',
  empty_flow: '流程已啟用但沒有可執行的元件。請先加入元件，或停用流程。',
  missing_binding: '有元件缺少必要的前組輸出。請選取該元件並指定輸入來源。',
  invalid_binding: '輸入來源已不存在或型別不符。請重新指定前組輸出。',
  missing_source: '有元件需要原始碼。請在原始碼設定改為依版本取得。',
  invalid_source: '原始碼取得方式無效。',
  invalid_artifact: '產物路徑無效。請使用專案內的相對路徑。',
  unapproved_preparation: '準備腳本須為已發布且不連外的元件版本。',
  version_disabled: '流程使用的元件版本已停用。請更換版本或停用該元件。',
  locked_parameter: '此參數由範本鎖定，無法覆寫。',
  invalid_trigger: '觸發條件無效。',
  dispatch_paused: '平台目前暫停手動與試跑派送，請稍後再試。',
  source_mismatch: '來源組版或嘗試不屬於此階段。請重新核對識別碼。',
  reason_required: '請填寫操作原因。',
  evidence_required: '請填寫核對證據。',
  invalid_yaml: 'YAML 格式無法解析。請檢查縮排與欄位。',
  invalid_schema: 'YAML 欄位不符合 husky/v1 格式。',
  invalid_metadata: 'metadata 的名稱、分類或版本格式不符。',
  invalid_runtime: 'runtime 的執行資源設定不符。',
  invalid_command: 'command 須為非空的文字陣列。',
  invalid_inputs: 'inputs 設定不符。',
  invalid_parameters: 'parameters 設定不符。',
  invalid_completion: 'completion 設定不符。',
  invalid_check: '檢查條件須使用整數參數作為分數門檻。',
  invalid_connection: '對外連線或憑證設定不符。',
  unapproved_image: '此映像檔尚未核准。請先於 Docker 映像檔完成核准。',
  save_draft_first: '內容尚未儲存。請先儲存草稿再發布。',
  template_name_conflict: '元件名稱已由另一個範本使用。',
  approved_registry_digest_required: '請填入核准 Registry 的固定摘要（@sha256:…）。',
  runner_registry_auth_required: '此 Registry 需要拉取憑證。',
  images_too_large: '映像檔超過大小上限。',
  invalid_upload: '上傳檔案無效，請使用 docker save 產生的檔案。',
  invalid_archive: '映像檔封存內容無效。',
  duplicate_alias: '憑證名稱已存在。',
  invalid_destination: '目的地須為平台核准的 https:// 網址。',
  invalid_reference: '憑證名稱或參照無效。名稱限英數代號，參照須為伺服器允許的項目。',
  invalid_pool: 'Runner 池未經平台核准。',
  invalid_quota: '工作區配額無效。',
  invalid_retention: '保留政策數值無效。',
  invalid_timezone: '時區名稱無效。',
  quota_exceeded: '工作區容量不足。請先清理或調整配額。',
  preview_expired: '預覽已過期，請重新預覽清理。',
  preview_changed: '可清理項目已變更，請重新預覽清理。',
  retry_unavailable: '此執行目前無法重試。',
  cancel_unavailable: '此執行已結束，無法取消。',
  not_unknown: '此執行沒有待核對的結果。',
  result_unknown: '結果待核對，請先確認外送狀態。',
  already_registered: '此 Runner 已註冊。',
  invalid_node: 'Runner 註冊資料不符，請檢查指紋、池與容量。',
  runner_unavailable: '目前沒有可用的 Runner。',
  idempotency_conflict: '相同操作已送出，請重新載入確認結果。',
  timed_out: '執行逾時。',
  image_unavailable: 'Runner 無法取得映像檔。',
  isolation_unavailable: 'Runner 無法建立隔離環境。',
  container_failed: '容器執行失敗。',
  create_failed: '容器建立失敗。',
  prepare_failed: '準備執行資源失敗。',
  exit_code: '程式以非成功狀態結束。',
  missing_input: '缺少執行所需的輸入。',
  invalid_output: '輸出檔案不符宣告。',
  invalid_result: '結果檔案格式不符。',
  output_expired: '輸出已過期。',
  size_limit: '輸出超過大小上限。',
  lease_expired: 'Runner 中斷連線，執行未完成。',
  runner_error: 'Runner 發生錯誤。',
  proxy_unavailable: '無法建立對外連線。',
  delivery_failed: '外送失敗。',
  delivery_unknown: '外送結果待核對。',
  delivery_denied: '外送目的地未獲授權。',
}

export function explainCode(code: string) {
  if (code.startsWith('invalid_parameter_')) return `參數「${code.slice(18)}」的值不符合範本限制。`
  if (code.startsWith('invalid_limit_')) return `資源上限「${code.slice(14)}」超出允許範圍。`
  return messages[code]
}

export function explain(error: unknown) {
  if (!(error instanceof Error)) return '操作未完成，請稍後再試。'
  const code = error instanceof ApiError ? error.code : undefined
  if (!code) return error.message
  return explainCode(code) ?? (error.message && error.message !== code ? error.message : `操作未完成（${code}）。`)
}
