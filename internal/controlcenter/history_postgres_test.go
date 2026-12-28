package controlcenter

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

// 讀取端使用部署成功時收合的紀錄。以固定亂數產生部署歷史，逐列比對從原始紀錄重算的結果。
func TestPostgresHistoryMatchesRecompute(t *testing.T) {
	f := seedMatrixDatabase(t)
	boards := []string{f.boards["commerce-staff"], f.boards["commerce-cms"]}
	ccExec(t, f.db, `UPDATE boards SET production_environment = 'SIT' WHERE id = $1`, boards[1])
	random := rand.New(rand.NewPCG(47, 1))
	cards := map[string][]domain.CardSnapshot{}
	for _, board := range boards {
		for i := range 8 {
			card := domain.CardSnapshot{BranchRef: fmt.Sprintf("refs/heads/random/R-%d", i), TicketKey: fmt.Sprintf("R-%d", i),
				SHA: strings.Repeat("d", 40), BranchPresent: true}
			card.CardID = ccID(t, f.db, `INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
				SELECT board_id, id, $2, $3, $4, 100 + $5 FROM board_lists WHERE board_id = $1 AND kind = $6 RETURNING id::text`,
				board, card.BranchRef, card.TicketKey, card.SHA, i, []string{"local", "dev", "sit"}[i%3])
			cards[board] = append(cards[board], card)
		}
	}
	base := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	type attempt struct {
		operation string
		proof     *domain.DeploymentEvidence
	}
	var open []attempt
	seen, warnings := map[string]int{}, 0
	for step := range 160 {
		if step%8 == 7 {
			warnings += assertHistoryMatchesRecompute(t, f, boards, step)
		}
		board := boards[random.IntN(len(boards))]
		environment := []string{"DEV", "SIT"}[random.IntN(2)]
		at := base.Add(time.Duration(random.IntN(40)) * time.Minute) // 部署時間會重複也會倒退
		snapshot := fixtureSnapshot()
		for _, card := range cards[board] {
			if random.IntN(3) == 0 {
				if random.IntN(6) == 0 {
					card.TicketKey = "OLD-" + card.TicketKey
				}
				snapshot.Cards = append(snapshot.Cards, card)
			}
		}
		sha := fmt.Sprintf("%040x", step+1)
		runStatus := domain.RunSucceeded
		if random.IntN(4) == 0 {
			runStatus = domain.RunBlocked
			ccExec(t, f.db, `UPDATE board_lists SET revision = 1 WHERE board_id = $1`, board)
		}
		run := f.newRun(t, board, strings.ToLower(environment), environment, snapshot, sha, runStatus, at, "")
		if runStatus == domain.RunBlocked {
			continue
		}
		if random.IntN(8) == 0 {
			ccExec(t, f.db, `UPDATE orchestration_merge_steps SET status = 'failed' WHERE run_id = $1 AND ordinal = 0`, run)
		}
		operation := fmt.Sprintf("random-%03d", step)
		proof := ccProof(environment, operation, sha, at)
		status := []domain.DeploymentStatus{domain.DeploymentSucceeded, domain.DeploymentSucceeded, domain.DeploymentSucceeded,
			domain.DeploymentDeploying, domain.DeploymentUnknown, domain.DeploymentCIFailed, domain.DeploymentFailed}[random.IntN(7)]
		seen[string(status)]++
		switch {
		case status != domain.DeploymentSucceeded:
			f.addAttempt(t, run, operation, status, nil, at)
			if status == domain.DeploymentDeploying || status == domain.DeploymentUnknown {
				open = append(open, attempt{operation, proof})
			}
		case random.IntN(5) == 0:
			seen["unverified"]++
			proof.SHA = strings.Repeat("f", 40) // 回報成功但證據不符，只能算可能改動過環境
			f.addAttempt(t, run, operation, status, proof, at)
		default:
			f.addAttempt(t, run, operation, status, proof, at)
			if random.IntN(3) == 0 {
				seen["publication"]++
				f.publish(t, run, operation+"-publish", ccProof(environment, operation+"-publish", sha, at.Add(time.Minute)), random.IntN(2) == 0)
			}
			if random.IntN(4) == 0 {
				seen["fanout"]++
				target := "SIT"
				if environment == "SIT" {
					target = "DEV"
				}
				fanout := f.newRun(t, board, strings.ToLower(target), target, snapshot, sha, domain.RunSucceeded, at, run)
				next := ccProof(target, operation+"-fanout", sha, at.Add(time.Minute))
				next.ArtifactID = proof.ArtifactID
				f.addAttempt(t, fanout, operation+"-fanout", domain.DeploymentSucceeded, next, at.Add(time.Minute))
			}
		}
		if len(open) > 0 && random.IntN(2) == 0 {
			index := random.IntN(len(open))
			late := open[index]
			open = slices.Delete(open, index, index+1)
			seen["late"]++
			ccExec(t, f.db, `UPDATE orchestration_deployments SET status = 'succeeded', finished_at = now(), pipeline_id = $2,
				deployment_id = $3, evidence = $4 WHERE operation_id = $1`, late.operation, late.proof.Pipeline.ID, late.proof.DeploymentID, late.proof)
		}
		if random.IntN(10) == 0 {
			card := cards[board][random.IntN(len(cards[board]))]
			ccExec(t, f.db, `UPDATE cards SET ticket_key = $2 WHERE id = $1`, card.CardID, fmt.Sprintf("REKEY-%d", step))
			if random.IntN(3) == 0 {
				ccExec(t, f.db, `UPDATE cards SET archived_at = now() WHERE id = $1`, card.CardID)
			}
		}
	}
	if warnings == 0 {
		t.Error("random history never produced a conflict warning")
	}
	// 發版失敗只留在工作日誌，沒有部署紀錄時仍須視為可能改動過環境。
	only := domain.CardSnapshot{BranchRef: "refs/heads/random/JOURNAL", TicketKey: "JOURNAL-1", SHA: strings.Repeat("d", 40), BranchPresent: true}
	only.CardID = ccID(t, f.db, `INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
		SELECT board_id, id, $2, $3, $4, 999 FROM board_lists WHERE board_id = $1 AND kind = 'dev' RETURNING id::text`,
		boards[0], only.BranchRef, only.TicketKey, only.SHA)
	journal := fixtureSnapshot()
	journal.Cards = []domain.CardSnapshot{only}
	run := f.newRun(t, boards[0], "dev", "DEV", journal, strings.Repeat("c", 40), domain.RunSucceeded, base, "")
	f.publish(t, run, "random-999-publish", ccProof("DEV", "journal", strings.Repeat("c", 40), base.Add(time.Minute)), false)
	records, err := readBranches(t.Context(), f.db.Pool(), boards)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(records, func(b branchRecord) bool {
		return b.cardID == only.CardID && len(b.deployed) == 0 && slices.Equal(b.possible, []string{"DEV"})
	}) {
		t.Fatal("failed publication is missing from possible environments")
	}
	assertHistoryMatchesRecompute(t, f, boards, -2)

	// 升級時由既有紀錄回填，結果須與逐筆收合一致。
	migration, err := os.ReadFile("../store/migrations/0047_control_center_history.sql")
	if err != nil {
		t.Fatal(err)
	}
	ccExec(t, f.db, `DROP TRIGGER control_center_history_recorded ON orchestration_deployments;
		DROP FUNCTION control_center_record_history; DROP VIEW control_center_candidate_branches;
		DROP TABLE control_center_branch_history, control_center_latest_successes;
		DROP INDEX orchestration_runs_blocked; ALTER TABLE orchestration_deployments DROP COLUMN history_recorded`)
	ccExec(t, f.db, string(migration))
	assertHistoryMatchesRecompute(t, f, boards, -1)

	for _, kind := range []string{"succeeded", "deploying", "unknown", "ci_failed", "deployment_failed", "unverified", "publication", "fanout", "late"} {
		if seen[kind] == 0 {
			t.Errorf("random history never produced %s", kind)
		}
	}
}

func assertHistoryMatchesRecompute(t *testing.T, f postgresFixture, boards []string, step int) (warnings int) {
	t.Helper()
	for name, query := range map[string]string{"branches": branchesSQL, "targets": targetsSQL, "warnings": warningsSQL} {
		original, err := os.ReadFile("testdata/recompute/" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		read := func(query string) []string {
			rows, err := f.db.Pool().Query(t.Context(), "SELECT q::text FROM (\n"+query+"\n) q ORDER BY 1", boards)
			if err != nil {
				t.Fatal(err)
			}
			result, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return result
		}
		want, got := read(string(original)), read(query)
		if name == "warnings" {
			warnings = len(want)
		} else if len(want) == 0 {
			t.Fatalf("step %d: %s has no rows to compare", step, name)
		}
		if !slices.Equal(got, want) {
			for i := range max(len(got), len(want)) {
				if i >= len(got) || i >= len(want) || got[i] != want[i] {
					t.Fatalf("step %d: %s differs at row %d (%d rows, want %d)\n got: %q\nwant: %q", step, name, i, len(got), len(want),
						got[min(i, len(got)):min(i+1, len(got))], want[min(i, len(want)):min(i+1, len(want))])
				}
			}
		}
	}
	return warnings
}

// publish 模擬正式發版：成功寫入部署紀錄，失敗只留在發版工作的日誌。
func (f postgresFixture) publish(t *testing.T, run, operation string, proof *domain.DeploymentEvidence, succeeded bool) {
	t.Helper()
	ccExec(t, f.db, `INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha, environment,
		    target_environment, explicit_target, dispatch_started_at, publication)
		SELECT $2, board_id, id, preview_ref, candidate_sha, environment, target_environment, false, $3, true
		  FROM orchestration_runs WHERE id = $1`, run, operation, proof.DeployedAt)
	if succeeded {
		ccExec(t, f.db, `INSERT INTO orchestration_deployments (operation_id, status, started_at, finished_at, pipeline_id, deployment_id, evidence)
			VALUES ($1, 'succeeded', $2, $2, $3, $4, $5)`, operation, proof.DeployedAt, proof.Pipeline.ID, proof.DeploymentID, proof)
		return
	}
	f.failPublication(t, run, operation, proof.DeployedAt)
}

func (f postgresFixture) failPublication(t *testing.T, run, operation string, at time.Time) {
	t.Helper()
	status := "deployment_failed"
	if at.Minute()%2 == 0 {
		status = "ci_failed"
	}
	ccExec(t, f.db, `
		WITH release AS (
		    INSERT INTO board_lists (board_id, kind, release_key, position)
		    SELECT board_id, 'release', $5, 1000 + (SELECT count(*) FROM board_lists) FROM orchestration_runs WHERE id::text = $1
		    RETURNING id, board_id, release_key
		), approval AS (
		    INSERT INTO release_approvals (board_id, list_id, release_key, run_id, candidate_sha, artifact_id, actor_id, uat_deployment)
		    SELECT board_id, id, release_key, $1, 'sha', $2, 'approver', '{}' FROM release RETURNING *
		)
		INSERT INTO release_publish_jobs (board_id, list_id, approval_id, run_id, artifact_id, requested_by, candidate, phase, main_sha, deployments)
		SELECT board_id, list_id, id, run_id, artifact_id, 'publisher', '{}', 'abandoned', 'sha',
		       jsonb_build_array(jsonb_build_object('operationId', $2::text, 'status', $3::text, 'finishedAt', $4::timestamptz))
		  FROM approval`, run, operation, status, at, fmt.Sprint(20270000+len(operation)*1000)+operation[7:10])
}
