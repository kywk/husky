package controlcenter

import (
	"cmp"
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/store"
)

type RelatedService struct {
	domain.TicketFields
	TicketKey          string `json:"ticketKey"`
	BoardID            string `json:"boardId"`
	BoardName          string `json:"boardName"`
	HighestEnvironment string `json:"highestEnvironment,omitempty"`
	State              string `json:"state"`
}

type RelatedServices struct {
	Items []RelatedService `json:"items"`
}

const (
	relatedDeployed    = "deployed"
	relatedNotDeployed = "not_deployed"
	relatedUnknown     = "unknown"
)

var releaseListID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// 傳統列表的卡片記在 cards.list_id，配置部署線的批次記在 assignments。
const batchTicketsSQL = `
	SELECT ticket_key FROM cards
	 WHERE board_id = $1 AND list_id = $2 AND archived_at IS NULL AND ticket_key <> ''
	UNION
	SELECT c.ticket_key FROM deployment_line_assignments a
	  JOIN cards c ON (c.board_id, c.id) = (a.board_id, a.card_id)
	 WHERE a.board_id = $1 AND a.release_list_id = $2 AND c.archived_at IS NULL AND c.ticket_key <> ''
`

// 先找出有這些主單的看板，避免為了提示讀取整個工作區的部署紀錄。
const relatedBoardsSQL = `
	SELECT board_id::text FROM cards WHERE board_id = ANY($1::text[]::uuid[]) AND ticket_key = ANY($2::text[])
	UNION
	SELECT board_id::text FROM release_archive_ticket_cards
	 WHERE board_id = ANY($1::text[]::uuid[]) AND ticket_key = ANY($2::text[])
`

// 封存且帶有正式部署證據的分支。退版保留期間，晚於還原版本的封存已不在正式環境。
const releasedBranchesSQL = `
	SELECT DISTINCT a.board_id::text, a.ticket_key, a.branch_ref
	  FROM release_archive_ticket_cards a
	  JOIN release_archives archive ON (archive.board_id, archive.id) = (a.board_id, a.archive_id)
	 WHERE a.board_id = ANY($1::text[]::uuid[]) AND a.ticket_key = ANY($2::text[])
	   AND archive.snapshot->'productionDeployment' IS NOT NULL
	   AND NOT EXISTS (
	       SELECT 1 FROM release_rollback_holds h
	         JOIN release_rollbacks rollback ON rollback.id = h.rollback_id
	         JOIN release_archives restored ON restored.id = rollback.archive_id
	        WHERE h.board_id = a.board_id AND h.released_at IS NULL AND archive.published_at > restored.published_at
	          AND COALESCE(archive.snapshot#>>'{approval,targetConfigs,production,environment}',
	                       h.target_environment) = h.target_environment)
`

type releasedBranch struct{ boardID, ticketKey, branchRef string }

func (h handler) relatedServices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	listID := r.PathValue("id")
	if !releaseListID.MatchString(listID) {
		respond(w, nil, store.ErrNotFound)
		return
	}
	var boardID string
	err := h.pool.QueryRow(ctx, `SELECT board_id::text FROM board_lists WHERE id = $1 AND kind = 'release'`, listID).Scan(&boardID)
	if err == pgx.ErrNoRows {
		err = store.ErrNotFound
	}
	if err != nil {
		respond(w, nil, err)
		return
	}
	current, err := h.server.Board(ctx, boardID)
	if err != nil {
		respond(w, nil, err)
		return
	}
	scope, err := h.authorize(ctx, current.WorkspaceID, "related-services")
	if err != nil {
		respond(w, nil, err)
		return
	}
	others := slices.DeleteFunc(scope.boards, func(id string) bool { return id == boardID })
	result := RelatedServices{Items: []RelatedService{}}
	err = pgx.BeginTxFunc(ctx, h.pool, pageTransaction, func(tx pgx.Tx) error {
		keys, err := readStrings(ctx, tx, batchTicketsSQL, boardID, listID)
		if err != nil || len(keys) == 0 || len(others) == 0 {
			return err
		}
		related, err := readStrings(ctx, tx, relatedBoardsSQL, others, keys)
		if err != nil || len(related) == 0 {
			return err
		}
		m, err := readMatrix(ctx, tx, scope.workspace, related)
		if err != nil {
			return err
		}
		released, err := readReleased(ctx, tx, related, keys)
		if err != nil {
			return err
		}
		result.Items = m.relatedServices(keys, released)
		return nil
	})
	respond(w, result, err)
}

func readStrings(ctx context.Context, db orchestration.Queryer, query string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]string{}, rows, pgx.RowTo[string])
}

func readReleased(ctx context.Context, db orchestration.Queryer, ids, keys []string) (map[releasedBranch]bool, error) {
	rows, err := db.Query(ctx, releasedBranchesSQL, ids, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	released := make(map[releasedBranch]bool)
	for rows.Next() {
		var branch releasedBranch
		if err := rows.Scan(&branch.boardID, &branch.ticketKey, &branch.branchRef); err != nil {
			return nil, err
		}
		released[branch] = true
	}
	return released, rows.Err()
}

func (m matrix) relatedServices(keys []string, released map[releasedBranch]bool) []RelatedService {
	items := []RelatedService{}
	for _, board := range m.boards {
		byKey := make(map[string][]*branchEvidence)
		for _, branch := range branchesByEvidence(m.branches[board.BoardID], m.targets[board.BoardID]) {
			if branch.visible() && slices.Contains(keys, branch.ticketKey) {
				byKey[branch.ticketKey] = append(byKey[branch.ticketKey], branch)
			}
		}
		for key, group := range byKey {
			// 看板上仍有進行中的分支時，過去的版本不能代表這次的進度。
			if slices.ContainsFunc(group, func(b *branchEvidence) bool { return b.active }) {
				group = slices.DeleteFunc(group, func(b *branchEvidence) bool { return !b.active })
			}
			item := RelatedService{TicketFields: m.metadata[key].TicketFields, TicketKey: key, BoardID: board.BoardID, BoardName: board.Name}
			item.State, item.HighestEnvironment = highestEnvironment(board.BoardID, group, released)
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(a, b RelatedService) int {
		return cmp.Or(strings.Compare(a.TicketKey, b.TicketKey), strings.Compare(a.BoardName, b.BoardName),
			strings.Compare(a.BoardID, b.BoardID))
	})
	return items
}

// highestEnvironment 取各分支中最高的已確認環境。DEV～PROD 角色依序排序，自訂環境低於任何角色。
func highestEnvironment(boardID string, branches []*branchEvidence, released map[releasedBranch]bool) (string, string) {
	best, rank, unknown := "", -1, false
	consider := func(label string, value int) {
		if value > rank || (value == rank && label < best) {
			best, rank = label, value
		}
	}
	for _, branch := range branches {
		for _, target := range branch.current {
			consider(target.Column.Label, slices.Index(roleOrder, target.Column.Role)+1)
		}
		wasReleased := !branch.active && released[releasedBranch{boardID, branch.ticketKey, branch.branchRef}]
		if wasReleased {
			consider("PROD", slices.Index(roleOrder, "PROD")+1)
		}
		state := branch.state()
		unknown = unknown || state == "unknown" || (state == "not_current" && !wasReleased)
	}
	switch {
	case rank >= 0:
		return relatedDeployed, best
	case unknown:
		return relatedUnknown, ""
	default:
		return relatedNotDeployed, ""
	}
}
