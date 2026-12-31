package message

// 組版與部署。
var (
	BaseLookupPending       = define("base_lookup_pending", "等待讀取基底分支")
	UpstreamLookupPending   = define("upstream_lookup_pending", "等待核對上游部署")
	ReleaseApprovalNeeded   = define("release_approval_needed", "正式部署目標須經發版核准")
	DeploymentCheckPending  = define("deployment_check_pending", "等待核對 CI 與部署結果")
	ClaimedDeploymentLookup = define("claimed_deployment_lookup_pending", "等待查得已領取的部署")
	ClaimedDeploymentCheck  = define("claimed_deployment_check_pending", "等待核對已領取的部署")
	CIStartCheckPending     = define("ci_start_check_pending", "等待核對 CI 啟動結果")
	DeploymentResultPending = define("deployment_result_pending", "等待核對部署結果")
	OperationMismatch       = define("operation_mismatch", "外部操作識別與已保存的部署不符")
	EvidenceMismatch        = define("evidence_mismatch", "部署證據與候選 SHA、產物或環境不符")
	CIFailed                = define("ci_failed", "CI 執行失敗")
	DeploymentFailed        = define("deployment_failed", "部署執行失敗")
	EnvironmentRemapped     = define("environment_remapped", "GitLab 環境映射已變更")
	EnvironmentRemapPending = define("environment_remap_check_pending", "環境映射已變更，等待核對部署目標")
	UpstreamChanged         = define("upstream_changed", "組版的上游已變更")
	RunInputsChanged        = define("run_inputs_changed", "組版內容、基底或上游已變更")
	TargetMismatch          = define("target_mismatch", "部署目標與執行快照不符")
	BuildReportMismatch     = define("build_report_mismatch", "組版器回報與快照不符")
	MergeConflict           = define("merge_conflict", "合併衝突")
	SourceBranchDeleted     = define("source_branch_deleted", "來源分支已刪除")
	BuildFailed             = define("build_failed", "無法完成 Git 組版或發布預覽分支")
	CandidateRefUnverified  = define("candidate_ref_unverified", "無法核對固定的候選分支")
	FixedRefWaiting         = define("fixed_ref_waiting", "等待固定分支同步")
	FixedRefLookupPending   = define("fixed_ref_lookup_pending", "已部署，等待讀取固定分支")
	FixedRefChanged         = define("fixed_ref_changed", "固定分支已變更，請核對後重試同步")
	FixedRefSyncPending     = define("fixed_ref_sync_pending", "已部署，固定分支待同步")
	FixedRefCheckPending    = define("fixed_ref_check_pending", "已部署，等待核對固定分支 SHA")
	WorkflowFiltered        = define("ci_workflow_filtered", "CI 的 workflow 規則阻止建立 pipeline")
	JobsFiltered            = define("ci_jobs_filtered", "CI 規則未留下可執行的 job，無法建立 pipeline")
	DispatchRejected        = define("ci_dispatch_rejected", "CI 拒絕建立 pipeline")
)

// 環境核對。上游等待的兩句由 migration 0048 的 SQL 函式產生，測試確認內容一致。
var (
	UpstreamUnverified      = define("upstream_unverified", "等待核對 {target}")
	UpstreamBusy            = define("upstream_busy", "等待 {target}")
	EnvironmentCheckPending = define("environment_check_pending", "等待環境核對")
	ObservationPending      = define("observation_pending", "等待核對環境部署與產物")
	DeploymentUnattributed  = define("deployment_unattributed", "實際部署尚未對應至 Husky 組版")
	ProductionEnvironment   = define("production_environment", "正式環境")
)

// 正式發版的進度。
var (
	ProductionSettingsChanged   = define("production_settings_changed", "請恢復此發版原先指定的正式部署環境後重試。")
	ProductionRefCleanup        = define("production_ref_cleanup", "已驗證正式部署，等待清理暫存分支。")
	MainCheckPending            = define("main_check_pending", "等待核對基底分支。")
	MainHistoryPending          = define("main_history_pending", "等待核對基底分支的歷程。")
	MainUpdatePending           = define("main_update_pending", "等待核對基底分支是否已快轉。")
	ProductionRefCheckPending   = define("production_ref_check_pending", "等待核對正式部署的候選分支。")
	ProductionRefChanged        = define("production_ref_changed", "正式部署的候選分支已變更，請修正分支後重試。")
	ProductionRefCreatePending  = define("production_ref_create_pending", "等待建立正式部署的候選分支。")
	ProductionTargetBusy        = define("production_target_busy", "等待正式部署目標上的工作完成。")
	ProductionResultPending     = define("production_result_pending", "等待查詢正式部署結果。")
	ProductionStartedPending    = define("production_started_pending", "等待核對已啟動的正式部署。")
	ProductionPipelinePending   = define("production_pipeline_pending", "等待核對 GitLab 是否已建立正式 pipeline。")
	ProductionOperationMismatch = define("production_operation_mismatch", "GitLab 回報的操作或部署識別不符，等待核對正式部署。")
	ProductionEvidenceMismatch  = define("production_evidence_mismatch", "正式部署的候選或產物不符，請核對後再重試。")
	ProductionFailed            = define("production_failed", "正式部署失敗，請處理 pipeline 問題後重試。")
	ProductionEvidencePending   = define("production_evidence_pending", "已找到正式 pipeline，等待核對部署環境、候選 SHA 與產物。")
	ProductionDispatchPending   = define("production_dispatch_pending", "等待查回原派送操作的正式 pipeline。")
	ProductionWorkflowFiltered  = define("production_workflow_filtered", "GitLab 回報："+WorkflowFiltered.Reason+"。請修正 CI 設定後續作同一批發版。")
	ProductionJobsFiltered      = define("production_jobs_filtered", "GitLab 回報："+JobsFiltered.Reason+"。請修正 CI 設定後續作同一批發版。")
)

// 退版的進度。
var (
	RollbackRefChanged        = define("rollback_ref_changed", "退版的候選分支已變更，請修正分支後重試。")
	RollbackRefCreatePending  = define("rollback_ref_create_pending", "等待建立退版的候選分支。")
	RollbackRefCheckPending   = define("rollback_ref_check_pending", "等待核對退版的候選分支。")
	RollbackResultPending     = define("rollback_result_pending", "等待查詢退版部署結果。")
	RollbackStartedPending    = define("rollback_started_pending", "等待核對已啟動的退版部署。")
	RollbackPipelinePending   = define("rollback_pipeline_pending", "等待核對 GitLab 是否已建立退版 pipeline。")
	RollbackOperationMismatch = define("rollback_operation_mismatch", "GitLab 回報的操作或部署識別不符，等待核對退版部署。")
	RollbackEvidenceMismatch  = define("rollback_evidence_mismatch", "退版部署的版本或產物不符，請核對正式環境後再重試。")
	RollbackFailed            = define("rollback_failed", "退版部署失敗，請處理 pipeline 問題後重試。")
	RollbackEvidencePending   = define("rollback_evidence_pending", "等待核對退版部署的環境、版本與產物。")
	RollbackWorkflowFiltered  = define("rollback_workflow_filtered", "GitLab 回報："+WorkflowFiltered.Reason+"。請修正 CI 設定後重試。")
	RollbackJobsFiltered      = define("rollback_jobs_filtered", "GitLab 回報："+JobsFiltered.Reason+"。請修正 CI 設定後重試。")
)

// 發版、退版與凍結期的操作錯誤。
var (
	CandidateChanged           = define("candidate_changed", "Release 內容已變更，請重新組版、部署 UAT 並核准。")
	MainChanged                = define("main_changed", "基底分支已變更，請重新組版、部署 UAT 並核准。")
	UATNotCurrent              = define("uat_not_current", "UAT 目前無法確認這個候選及產物。")
	ApprovalRequired           = define("approval_required", "找不到這個候選及產物的 UAT 核准。")
	ReleasePublishing          = define("release_publishing", "此 repo 仍有發版工作，請先完成該工作。")
	ReleaseArchived            = define("release_archived", "這個 release 已封存。")
	SecondApproverRequired     = define("second_approver_required", "此看板要求核准者與發版者不同。你是這個候選的核准者，請由另一位成員發版或續作，或由另一位成員核准後再發版。")
	FreezeSecondApprover       = define("freeze_second_approver_required", "凍結期覆寫要求核准者與發版者不同。你是這個候選的核准者，請由另一位成員發版或續作，或由另一位成員核准後再發版。")
	PublishNotAbandonable      = define("publish_not_abandonable", "只有 main 已快轉、正式部署確定停下並等待續作的發版工作可以放棄。部署結果未知時請先核對。")
	ReleaseFrozen              = define("release_frozen", "目前在發版凍結期，無法建立新的發版工作。解除時間 {endsAt}；原因：{reason}")
	FreezeNotCancellable       = define("freeze_not_cancellable", "這段凍結期已結束或已取消。")
	SecondApproverForced       = define("second_approver_forced", "部署設定要求所有看板啟用雙人規則，無法在看板關閉。")
	RollbackDisabled           = define("rollback_disabled", "這個部署尚未啟用退版。")
	RollbackInProgress         = define("rollback_in_progress", "此看板仍有未結束的退版，請等它完成。")
	RollbackVersionUnavailable = define("rollback_version_unavailable", "這個封存版本不符退版條件：需為目前正式目標上成功部署過、且與現行版本不同的版本。")
	RollbackTargetBusy         = define("rollback_target_busy", "正式目標有進行中或尚未核對的部署，請稍後再試。")
	RollbackNotRetryable       = define("rollback_not_retryable", "只有最近一次失敗的退版可以重試。")
	RollbackNotAbandonable     = define("rollback_not_abandonable", "只有部署結果未知的退版可以放棄。")
	ApprovalPredatesRollback   = define("approval_predates_rollback", "這個核准早於退版保留，請重新核准後再發版。")
	RollbackAcknowledgement    = define("rollback_acknowledgement_required", "正式環境因退版而落後 main，發版時須確認退版保留並說明本批如何處理問題。")
	InvalidCursor              = define("invalid_cursor", "分頁游標無效。")
)

// GitLab 接入。
var (
	WorkspaceGitLabChanged     = define("workspace_gitlab_changed", "工作區 GitLab 設定已更新，請重新載入後再試。")
	GitLabTokenKeyUnavailable  = define("gitlab_token_key_unavailable", "伺服器尚未配置有效的 GitLab 權杖加密金鑰。")
	GitLabCredentialUnreadable = define("gitlab_credential_unavailable", "無法讀取 GitLab 權杖，請檢查伺服器設定或重新儲存權杖。")
	SecretRefNotAllowed        = define("secret_ref_not_allowed", "此伺服器參照未列入白名單或屬保留名稱，請洽維運人員確認 HUSKY_ALLOWED_SECRET_REFS。")
	GitLabHostNotAllowed       = define("gitlab_host_not_allowed", "此 GitLab 主機未列入白名單，請洽維運人員確認 HUSKY_GITLAB_ALLOWED_HOSTS。")
	GitLabCatalogMissing       = define("gitlab_catalog_missing", "伺服器尚未設定 GitLab 專案目錄。")
	GitLabQueryInvalid         = define("gitlab_query_invalid", "GitLab 專案查詢參數無效")
	GitLabProjectInvalid       = define("gitlab_project_invalid", "GitLab 專案 ID 或設定版本無效")
	GitLabProjectArchived      = define("gitlab_project_archived", "GitLab 專案已封存")
	GitLabCursorInvalid        = define("gitlab_cursor_invalid", "GitLab 專案分頁參數無效")
	GitLabProjectOutsideGroup  = define("gitlab_project_outside_group", "此 GitLab 專案已不在設定的群組範圍內")
	GitLabAccessDenied         = define("gitlab_access_denied", "GitLab 拒絕存取，請確認權杖是否有效並具備 API 讀取權限。")
	GitLabNotFound             = define("gitlab_not_found", "GitLab 找不到群組或專案，請確認路徑及權杖的可見範圍。")
	GitLabRateLimited          = define("gitlab_rate_limited", "GitLab 暫時限制查詢頻率，請稍後重試。")
	GitLabTLSFailed            = define("gitlab_tls_failed", "GitLab 的 TLS 憑證驗證失敗。請確認憑證信任設定，或在受信任的內網連線啟用忽略驗證。")
	GitLabUnavailable          = define("gitlab_unavailable", "無法讀取 GitLab，請確認實例網址與連線狀態後重試。")
	GitLabMethodRequired       = define("gitlab_method_required", "請選擇一種 GitLab 接入方式")
	GitLabTLSRequiresHTTPS     = define("gitlab_tls_requires_https", "忽略 TLS 憑證驗證需要 HTTPS 的 GitLab 網址")
	GitLabGroupInvalid         = define("gitlab_group_invalid", "GitLab 群組須為數字 ID 或完整路徑")
	GitLabGroupPathInvalid     = define("gitlab_group_path_invalid", "GitLab 群組路徑無效")
	WebhookSecretRefInvalid    = define("webhook_secret_ref_invalid", "Webhook 驗證參照須使用 env:NAME")
	GitLabAuthMismatch         = define("gitlab_auth_mismatch", "請選擇對應的 GitLab 驗證方式")
	GitLabTokenRefInvalid      = define("gitlab_token_ref_invalid", "權杖參照須使用 env:NAME")
	GitLabTokenInvalid         = define("gitlab_token_invalid", "GitLab Access Token 格式無效")
	GitLabAuthInvalid          = define("gitlab_auth_invalid", "GitLab 驗證方式無效")
	GitLabTokenRequired        = define("gitlab_token_required", "請輸入此 GitLab 實例的 Access Token")
)

// 看板、部署線與 CI 設定。
var (
	TopologyUnavailable   = define("topology_unavailable", "無法使用自訂部署線")
	BranchPatternRequired = define("branch_pattern_required", "至少需要一組分支比對規則")
	BranchPatternInvalid  = define("branch_pattern_invalid", "第 {position} 組分支比對規則須為有效的 glob")
	SuccessBranchOverlap  = define("success_branch_overlap", "部署目標「{target}」的成功部署分支「{branch}」與「{otherTarget}」的分支「{otherBranch}」衝突。請改用不同路徑的分支名稱。")
	CIFieldsRequired      = define("ci_fields_required", "CI 設定必須提供觸發時機、部署 Job 與產物路徑")
	CITriggerInvalid      = define("ci_trigger_invalid", "CI 觸發時機無效")
	CIJobInvalid          = define("ci_job_invalid", "請填寫 GitLab 部署 Job 的完整名稱")
	CIPathsNeedJob        = define("ci_paths_need_job", "設定產物收集路徑時須填寫部署 Job")
	CIPathsNotList        = define("ci_paths_not_list", "產物路徑須為陣列")
	CIPathInvalid         = define("ci_path_invalid", "產物路徑 {path} 須為 repo 相對檔案路徑")
	CITriggerMismatch     = define("target_ci_trigger_mismatch", "部署目標 {target} 的 CI 觸發時機與發版用途不符")
)

var targetProblems = func() map[string]Message {
	problems := map[string]Message{}
	for _, m := range []Message{CITriggerInvalid, CIJobInvalid, CIPathsNeedJob, CIPathsNotList, CIPathInvalid} {
		problems[m.ReasonCode] = define("target_"+m.ReasonCode, "部署目標 {target}："+m.Reason)
	}
	return problems
}()

// InTarget 在 CI 設定的問題前標明部署目標。
func InTarget(target string, problem Message) Message {
	m := targetProblems[problem.ReasonCode]
	for name, value := range problem.ReasonParams {
		m = m.With(name, value)
	}
	return m.With("target", target)
}

// Webhook 端點。
var (
	WebhookNameInvalid      = define("webhook_name_invalid", "請填寫 1 至 100 字的端點名稱。")
	WebhookEnabledRequired  = define("webhook_enabled_required", "請指定端點是否啟用。")
	WebhookFormatInvalid    = define("webhook_format_invalid", "通知格式必須為 husky、slack 或 teams。")
	WebhookURLRefForbidden  = define("webhook_url_ref_forbidden", "Husky 格式請直接填寫 Webhook 網址。")
	WebhookKeyRequired      = define("webhook_key_required", "啟用端點前請設定簽章金鑰參照。")
	WebhookKeyUnavailable   = define("webhook_key_unavailable", "找不到可用的簽章金鑰參照。")
	WebhookURLNotAllowed    = define("webhook_url_not_allowed", "請使用出站允許清單中的 HTTPS 網址。")
	WebhookURLUnverified    = define("webhook_url_unverified", "無法驗證此 Webhook 網址的 DNS 與目的位址。")
	WebhookEventUnknown     = define("webhook_event_unknown", "含有無法辨識的 Webhook 事件。")
	WebhookEventDuplicated  = define("webhook_event_duplicated", "Webhook 事件不可重複。")
	WebhookEventRequired    = define("webhook_event_required", "請至少選擇一個通知事件。")
	ChatURLForbidden        = define("chat_url_forbidden", "聊天通知請改用網址參照，勿直接填寫網址。")
	ChatKeyForbidden        = define("chat_key_forbidden", "聊天通知不使用簽章金鑰。")
	ChatURLRefRequired      = define("chat_url_ref_required", "請設定聊天網址參照。")
	ChatURLRefUnavailable   = define("chat_url_ref_unavailable", "網址參照無法使用。請確認參照名稱，以及網址主機已列入出站允許清單。")
	IncludeDeletedInvalid   = define("include_deleted_invalid", "includeDeleted 必須為 true 或 false。")
	ExpectedRevisionInvalid = define("expected_revision_invalid", "expectedRevision 必須為正整數。")
	DeliveryCursorInvalid   = define("delivery_cursor_invalid", "投遞紀錄的分頁游標無效。")
	InvalidLimit            = define("invalid_limit", "limit 必須介於 1 至 100。")
)

// 附件。
var (
	ArtifactExpired            = define("artifact_expired", "附件保存期限已到。")
	ArtifactStorageUnavailable = define("artifact_storage_unavailable", "附件儲存空間暫時無法使用。")
)
