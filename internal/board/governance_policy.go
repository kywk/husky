package board

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/server"
)

type governancePolicy struct {
	BoardID  string          `json:"boardId"`
	Revision domain.Revision `json:"revision"`
	// RequireSecondApprover 是看板自己的開關；實際生效值另含 SecondApproverForced。
	RequireSecondApprover bool `json:"requireSecondApprover"`
	SecondApproverForced  bool `json:"secondApproverForced"`
	// ActiveFreeze 是目前阻擋新發版工作的凍結期。
	ActiveFreeze *governance.Freeze `json:"activeFreeze,omitempty"`
	// RollbackHold 是最新的退版保留；看板有多個正式目標時另見 RollbackHolds。
	RollbackHold  *governance.RollbackHold  `json:"rollbackHold,omitempty"`
	RollbackHolds []governance.RollbackHold `json:"rollbackHolds,omitempty"`
}

func (h handler) readState(ctx context.Context, boardID string, policy *governancePolicy) (err error) {
	if policy.ActiveFreeze, err = governance.ActiveFreeze(ctx, h.db.Pool(), boardID); err != nil {
		return err
	}
	policy.RollbackHolds, err = governance.ActiveRollbackHolds(ctx, h.db.Pool(), boardID)
	if len(policy.RollbackHolds) > 0 {
		policy.RollbackHold = &policy.RollbackHolds[0]
	}
	return err
}

type queryRow interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (h handler) readGovernance(ctx context.Context, db queryRow, boardID, lock string) (governancePolicy, error) {
	policy := governancePolicy{BoardID: boardID, SecondApproverForced: h.server.SecondApproverForced()}
	err := db.QueryRow(ctx, `SELECT governance_revision, require_second_approver FROM boards WHERE id=$1`+lock, boardID).
		Scan(&policy.Revision, &policy.RequireSecondApprover)
	return policy, err
}

func (h handler) getGovernance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.Board(ctx, r.PathValue("id"))
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	policy, err := h.readGovernance(ctx, h.db.Pool(), board.ID, "")
	if err == nil {
		err = h.readState(ctx, board.ID, &policy)
	}
	respond(w, http.StatusOK, policy, err)
}

func (h handler) putGovernance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := h.server.RequireBoardAdmin(ctx, r.PathValue("id"))
	if err != nil {
		respond(w, http.StatusOK, nil, err)
		return
	}
	var input struct {
		ExpectedRevision      domain.Revision `json:"expectedRevision"`
		RequireSecondApprover *bool           `json:"requireSecondApprover"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.RequireSecondApprover == nil {
		writeCode(w, http.StatusBadRequest, "invalid_request")
		return
	}
	required := *input.RequireSecondApprover
	if !required && h.server.SecondApproverForced() {
		server.WriteJSON(w, http.StatusConflict, map[string]string{
			"code": "second_approver_forced", "message": "部署設定要求所有看板啟用雙人規則，無法在看板關閉。",
		})
		return
	}
	subject, _ := server.SubjectFromContext(ctx)
	var policy governancePolicy
	err = pgx.BeginFunc(ctx, h.db.Pool(), func(tx pgx.Tx) error {
		// 與發版指令鎖同一列，政策異動和發版要求依序生效。
		policy, err = h.readGovernance(ctx, tx, board.ID, " FOR UPDATE")
		if err != nil {
			return err
		}
		if policy.Revision != input.ExpectedRevision {
			return revisionConflict{current: policy.Revision}
		}
		if policy.RequireSecondApprover == required {
			return nil
		}
		policy.RequireSecondApprover = required
		err = tx.QueryRow(ctx, `UPDATE boards SET require_second_approver=$2, governance_revision=governance_revision+1
			WHERE id=$1 RETURNING governance_revision`, board.ID, required).Scan(&policy.Revision)
		if err != nil {
			return err
		}
		return governance.Record(ctx, tx, governance.Event{BoardID: board.ID, ActorID: subject.ID,
			Action: governance.PolicyUpdated, SubjectID: board.ID,
			Detail: map[string]any{"requireSecondApprover": required, "revision": policy.Revision}})
	})
	if err == nil {
		err = h.readState(ctx, board.ID, &policy)
	}
	respond(w, http.StatusOK, policy, err)
}
