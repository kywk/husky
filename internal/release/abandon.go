package release

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	maxAbandonReason = 500
	// 暫存分支清理失敗時的重試間隔；工作已結案，不需密集輪詢。
	abandonedCleanupDelay = time.Minute
)

var errNotAbandonable = &problem{"publish_not_abandonable",
	"只有 main 已快轉、正式部署確定停下並等待續作的發版工作可以放棄。部署結果未知時請先核對。"}

// abandonable 回報工作是否停在可放棄狀態。main_applied 且沒有排程表示派送已結案、
// 目標席位已釋放；結果未知的派送停在 deploying，不可放棄。
func (j job) abandonable() bool { return j.phase == phaseMainApplied && j.nextAttempt == nil }

// abandonPublish 在持有看板列鎖的交易內結束卡住的發版工作。不建立封存，列表與卡片保留。
func abandonPublish(ctx context.Context, tx pgx.Tx, boardID, publishID, actor, reason string) (job, error) {
	j, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobFields+` FROM release_publish_jobs
		WHERE id=$1 AND board_id=$2 FOR UPDATE`, publishID, boardID))
	if err != nil {
		return job{}, mapNotFound(err)
	}
	if !j.abandonable() {
		return job{}, errNotAbandonable
	}
	// 保留最後一次失敗的 code 與 reason；next_attempt_at 讓 worker 清除暫存分支。
	j.phase = phaseAbandoned
	err = tx.QueryRow(ctx, `UPDATE release_publish_jobs SET phase=$2,next_attempt_at=clock_timestamp(),lease_until=NULL
		WHERE id=$1 RETURNING next_attempt_at`, j.ID, j.phase).Scan(&j.nextAttempt)
	if err != nil {
		return job{}, err
	}
	// main 已含本批內容，列表須以新基底重新組版、驗收及核准。
	if err := queueRebuilds(ctx, tx, boardID, &j.ReleaseListID, nil, time.Now()); err != nil {
		return job{}, err
	}
	detail := releaseDetail(j.candidate.Approval)
	detail["reason"], detail["previousCode"], detail["mainSha"] = reason, j.Code, j.MainSHA
	return j, recordPublish(ctx, tx, j, actor, governance.ReleasePublishAbandoned, detail)
}

func (s *Store) abandon(ctx context.Context, boardID, publishID, actor, reason string) (Publish, error) {
	var abandoned job
	err := s.withBoard(ctx, boardID, func(tx pgx.Tx) (err error) {
		abandoned, err = abandonPublish(ctx, tx, boardID, publishID, actor, reason)
		return err
	})
	return abandoned.view(), err
}

type abandonRequest struct {
	Reason string `json:"reason"`
}

func (r *abandonRequest) validate() error {
	r.Reason = strings.TrimSpace(r.Reason)
	if !validText(r.Reason, maxAbandonReason) {
		return fmt.Errorf("%w: reason is required and limited to %d characters", store.ErrInvalid, maxAbandonReason)
	}
	return nil
}

func (h routes) abandon(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	published, err := h.state.readPublish(ctx, r.PathValue("id"))
	if err == nil {
		_, err = h.server.Board(ctx, published.BoardID)
	}
	if err == nil {
		err = h.server.RequireGlobalAdmin(ctx)
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	request, err := server.ReadJSON[abandonRequest](w, r)
	if err == nil {
		err = request.validate()
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	subject, _ := server.SubjectFromContext(ctx)
	abandoned, err := h.state.abandon(ctx, published.BoardID, published.ID, subject.ID, request.Reason)
	if err != nil {
		writeCommandError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, abandoned)
}

// cleanAbandoned 移除已放棄工作的暫存分支；失敗時稍後再試，保留原失敗原因。
func (w *Worker) cleanAbandoned(ctx context.Context, repoTarget target, j job) error {
	err := w.removePin(ctx, repoTarget.repo, j)
	j.nextAttempt = nil
	if err != nil {
		next := time.Now().Add(abandonedCleanupDelay)
		j.nextAttempt = &next
	}
	return errors.Join(w.state.saveProgress(ctx, j, ""), err)
}
