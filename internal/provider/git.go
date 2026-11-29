package provider

import (
	"context"
	"errors"

	"husky/internal/domain"
)

var ErrRefChanged = errors.New("git ref changed")

type RefUpdate struct {
	Ref                string
	ExpectedSHA        string
	NewSHA             string
	RequireFastForward bool
	// SuccessRunID lets the executor authorize a ref against a confirmed run.
	SuccessRunID string
}

type GitExecutor interface {
	// Build 在隔離 checkout 從 BaseSHA 依快照組版，逐步呼叫 recordStep。
	// 已包含的來源 SHA 視為 merged。
	// 回報失敗時中止。衝突或分支缺失時保存阻塞步驟並回傳空 SHA 與 nil。
	// 完成後將候選發布至該次 preview ref，再回傳候選 SHA。
	Build(ctx context.Context, repo domain.RepositoryID, previewRef string, snapshot domain.RunSnapshot, recordStep func(domain.MergeStep) error) (candidateSHA string, err error)

	// CompareAndSwapRef 原子核對 ExpectedSHA。空 ExpectedSHA 代表 ref 必須不存在，
	// 比對失敗回傳 ErrRefChanged。空 NewSHA 僅用於清理 preview ref。
	// 更新範圍限於 preview、husky 固定分支、成功 run 固定的 ref 及配置的基底 ref。
	// 基底更新須要求快轉。
	CompareAndSwapRef(ctx context.Context, repo domain.RepositoryID, update RefUpdate) error
}
