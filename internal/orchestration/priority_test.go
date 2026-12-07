package orchestration

import (
	"testing"
	"time"

	"husky/internal/domain"
)

func (f *fixture) hotfix(list string) {
	f.t.Helper()
	_, err := f.db.Pool().Exec(f.ctx, `UPDATE board_lists SET priority='hotfix' WHERE id=$1`, list)
	check(f.t, err)
}

func TestPostgresHotfixJumpsWaitingUATBatches(t *testing.T) {
	f := testPostgres(t)
	f.initializeEnvironments()
	active, first, urgent := f.release("active", 3), f.release("first", 4), f.release("urgent", 5)
	f.queue(active, true)
	f.now = f.now.Add(time.Minute)
	check(t, f.work.Schedule(f.ctx))
	f.queue(first, true)
	f.now = f.now.Add(time.Second)
	f.queue(urgent, true)
	f.hotfix(urgent)
	f.now = f.now.Add(time.Minute)

	// 進行中的組版不中斷，hotfix 排到等待中的第一位。
	check(t, f.work.Schedule(f.ctx))
	queue := f.environments()[domain.EnvUAT].Queue
	if len(f.runs()) != 1 || f.runs()[0].ListID != active || len(queue) != 2 || queue[0].ListID != urgent || queue[1].ListID != first {
		t.Fatalf("runs = %+v, queue = %+v", f.runs(), queue)
	}
	claimed, err := f.store.claimIntent(f.ctx, f.now, f.now.Add(time.Minute))
	if err == nil {
		t.Fatalf("claimed %+v while UAT is occupied", claimed)
	}
}

func TestPostgresHotfixOrdersLegacyAndConfiguredQueuesAlike(t *testing.T) {
	f := testPostgres(t)
	configureTestLines(f)
	f.initializeEnvironments()
	local := f.list(domain.ListLocal)
	queueTestLine(f, "shared", f.card(local, "PAY-1", sha("b"), 0))
	batch := func(key string, position int) string {
		id := f.release(key, position)
		_, err := f.db.Pool().Exec(f.ctx, `UPDATE deployment_line_release_batches
			SET line_id='internal', stage_id='test', release_stage_id='publish' WHERE list_id=$1`, id)
		check(t, err)
		_, err = f.db.Pool().Exec(f.ctx, `SELECT queue_deployment_line_rebuild($1,'internal','test',$2,$3)`, f.board.ID, id, f.now)
		check(t, err)
		f.now = f.now.Add(time.Second)
		return id
	}
	older, urgentLine := batch("older", 3), batch("urgent-line", 4)
	urgentLegacy := f.release("urgent-legacy", 5)
	f.queue(urgentLegacy, true)
	f.hotfix(urgentLine)
	f.hotfix(urgentLegacy)
	f.now = f.now.Add(time.Minute)

	runtime := func(target string) TargetRuntime {
		view, err := f.store.TargetRuntime(f.ctx, f.board.ID, target)
		check(t, err)
		return view
	}
	if queue := runtime("qa").Queue; len(queue) != 2 || queue[0].ListID != urgentLine || queue[1].ListID != older {
		t.Fatalf("configured queue = %+v", queue)
	}
	if queue := runtime("uat").Queue; len(queue) != 2 || queue[0].ListID != urgentLegacy || queue[1].LineID != "shared" {
		t.Fatalf("shared queue = %+v", queue)
	}
	claimed, err := f.store.claimLineWork(f.ctx, f.now, f.now.Add(time.Minute))
	check(t, err)
	if claimed.listID != urgentLine {
		t.Fatalf("claimed = %+v", claimed)
	}
	check(t, f.work.Schedule(f.ctx))
	if runs := f.runs(); len(runs) != 1 || runs[0].ListID != urgentLegacy {
		t.Fatalf("runs = %+v", runs)
	}
}
