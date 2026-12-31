package orchestration

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
)

func configureDependentLines(f *fixture, upstreamTarget string) {
	f.t.Helper()
	extendTestLines(f, fmt.Sprintf(`[
		{"id":"upstream","name":"Upstream","stages":[{"id":"test","name":"Test","kind":"deploy","targetId":"qa"}]},
		{"id":"downstream","name":"Downstream","stages":[{"id":"test","name":"Test","kind":"deploy","targetId":"preview","upstreamTargetId":%q}]},
		{"id":"publish","name":"Publish","stages":[{"id":"release","name":"Release","kind":"release","targetId":"prod","upstreamTargetId":"qa"}]}
	]`, upstreamTarget), `[
		{"id":"qa","name":"QA","environment":"qa/internal"},
		{"id":"preview","name":"Preview","environment":"preview/internal"},
		{"id":"prod","name":"Production","environment":"prod/internal"}
	]`)
}

func lineTarget(f *fixture, targetID string) TargetRuntime {
	f.t.Helper()
	target, err := f.store.TargetRuntime(f.ctx, f.board.ID, targetID)
	check(f.t, err)
	return target
}

func activateLine(f *fixture, targetID string) domain.Run {
	f.t.Helper()
	check(f.t, f.work.ScheduleLine(f.ctx))
	target := lineTarget(f, targetID)
	if target.Active == nil {
		f.t.Fatalf("target %s has no active run: %+v", targetID, target)
	}
	return f.run(target.Active.RunID)
}

func queueLineRebuild(f *fixture, lineID string) {
	f.t.Helper()
	check(f.t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		if err := lockBoard(f.ctx, tx, f.board.ID); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `SELECT queue_deployment_line_rebuild($1, $2, 'test', NULL, $3)`, f.board.ID, lineID, f.now)
		return err
	}))
}

func TestPostgresAC08ConfiguredUpstreamFailureWaitsForConfirmedSuccess(t *testing.T) {
	for _, failure := range []string{"merge", "ci", "deployment"} {
		t.Run(failure, func(t *testing.T) {
			f, ci, git := deploymentFixture(t)
			configureDependentLines(f, "qa")
			local := f.list(domain.ListLocal)
			upstreamCard := f.card(local, "PAY-21", sha("b"), 0)
			downstreamCard := f.card(local, "PAY-22", sha("c"), 1)
			queueTestLine(f, "upstream", upstreamCard)
			queueTestLine(f, "downstream", downstreamCard)
			f.now = f.now.Add(10 * time.Second)
			previous := activateLine(f, "qa")
			f.phase(3)
			f.now = f.now.Add(5 * time.Second)
			previousEvidence := f.success(ci, f.run(previous.ID))
			f.phase(2)
			f.now = f.now.Add(10 * time.Second)
			downstream := activateLine(f, "preview")
			f.phase(3)
			f.now = f.now.Add(5 * time.Second)
			f.success(ci, f.run(downstream.ID))
			f.phase(2)

			replacementCard := f.card(local, "PAY-28", sha("d"), 2)
			_, err := f.db.Pool().Exec(f.ctx, `DELETE FROM deployment_line_assignments WHERE board_id = $1 AND card_id = $2`,
				f.board.ID, upstreamCard)
			check(t, err)
			queueTestLine(f, "upstream", replacementCard)
			queueLineRebuild(f, "downstream")
			// The card trigger uses database time. Advance past the full debounce window.
			f.now = f.now.Add(time.Minute)
			attempted := activateLine(f, "qa")
			wantStatus, wantReason := domain.RunFailed, "等待 qa/internal"
			if failure == "merge" {
				f.git.conflict = replacementCard
				wantStatus = domain.RunBlocked
			} else {
				f.phase(3)
				attempt := f.run(attempted.ID).Deployments[0]
				failed := domain.DeploymentCIFailed
				if failure == "deployment" {
					failed, wantReason = domain.DeploymentFailed, "等待核對 qa/internal"
				}
				ci.reports[attempt.OperationID] = domain.DeploymentAttempt{OperationID: attempt.OperationID, Status: failed}
				f.now = f.now.Add(5 * time.Second)
			}
			f.phase(1)
			f.work = f.withProviders(f.repo, git, ci)
			check(t, f.work.ScheduleLine(f.ctx))
			if got := f.run(attempted.ID); got.Status != wantStatus {
				t.Fatalf("failed upstream run: %+v", got)
			}
			if got := lineTarget(f, "qa"); got.Active != nil || got.Current == nil || got.Current.DeploymentID != previousEvidence.DeploymentID {
				t.Fatalf("upstream failure changed confirmed version or kept reservation: %+v", got)
			}
			waiting := lineTarget(f, "preview")
			if waiting.Active != nil || waiting.Current == nil || waiting.Current.RunID != downstream.ID ||
				len(waiting.Queue) != 1 || waiting.Queue[0].Reason != wantReason ||
				waiting.Queue[0].ReasonParams["target"] != "qa/internal" || !strings.HasPrefix(waiting.Queue[0].ReasonCode, "upstream_") {
				t.Fatalf("downstream did not preserve its version and wait: %+v", waiting)
			}

			f.git.conflict = ""
			queueLineRebuild(f, "upstream")
			f.now = f.now.Add(10 * time.Second)
			replacement := activateLine(f, "qa")
			f.phase(3)
			f.now = f.now.Add(5 * time.Second)
			evidence := f.success(ci, f.run(replacement.ID))
			f.phase(1)
			check(t, f.work.ScheduleLine(f.ctx))
			if got := lineTarget(f, "preview"); got.Active != nil {
				t.Fatalf("downstream started before upstream ref sync: %+v", got)
			}
			f.phase(1)
			f.now = f.now.Add(10 * time.Second)
			run := activateLine(f, "preview")
			if up := run.Snapshot.Upstream; up == nil || up.RunID != replacement.ID || up.DeploymentID != evidence.DeploymentID || up.SHA != sha("d") {
				t.Fatalf("downstream did not inherit the replacement version: %+v", run.Snapshot.Upstream)
			}
		})
	}
}

func TestPostgresAC08UnknownPhysicalUpstreamPreventsScheduleAndDispatch(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	configureDependentLines(f, "uat")
	queueTestLine(f, "downstream", f.card(f.list(domain.ListLocal), "PAY-23", sha("b"), 0))
	f.now = f.now.Add(10 * time.Second)
	check(t, f.store.RequestReconcile(f.ctx, f.board.ID, domain.EnvUAT, f.now))
	check(t, f.work.ScheduleLine(f.ctx))
	target := lineTarget(f, "preview")
	if target.Active != nil || len(target.Queue) != 1 || !reflect.DeepEqual(target.Queue[0].Message, message.UpstreamUnverified.With("target", "UAT")) {
		t.Fatalf("downstream scheduled before upstream observation: %+v", target)
	}
	check(t, f.work.Observe(f.ctx))
	run := activateLine(f, "preview")
	f.phase(2)
	leased, err := f.store.claimRun(f.ctx, f.now, f.now.Add(time.Minute))
	check(t, err)
	a, err := f.store.activeAttempt(f.ctx, leased)
	check(t, err)

	check(t, f.store.RequestReconcile(f.ctx, f.board.ID, domain.EnvUAT, f.now))
	ci.current[domain.EnvUAT] = &domain.DeploymentEvidence{Environment: domain.EnvUAT, SHA: sha("c")}
	check(t, f.work.Observe(f.ctx))
	claimed, err := f.store.ClaimDispatch(f.ctx, leased.repo, a.request)
	check(t, err)
	if claimed {
		t.Fatal("guard claimed a dispatch with unknown physical upstream")
	}
	check(t, f.work.step(f.ctx, leased))
	if got := f.run(run.ID); ci.starts != 0 || got.Deployments[0].Status != domain.DeploymentPending || !reflect.DeepEqual(got.Message, message.UpstreamUnverified.With("target", "UAT")) {
		t.Fatalf("pending dispatch did not wait for upstream: %+v", got)
	}

	delete(ci.current, domain.EnvUAT)
	f.now = f.now.Add(5 * time.Second)
	check(t, f.work.Observe(f.ctx))
	f.phase(1)
	if got := f.run(run.ID); ci.starts != 1 || got.Deployments[0].OperationID != a.request.OperationID ||
		got.Deployments[0].Status != domain.DeploymentDeploying {
		t.Fatalf("dispatch did not resume the pending operation: %+v", got)
	}
}

func TestPostgresAC08ReplacesPendingSnapshotAfterUpstreamRecovers(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	configureDependentLines(f, "qa")
	local := f.list(domain.ListLocal)
	queueTestLine(f, "downstream", f.card(local, "PAY-26", sha("b"), 0))
	f.now = f.now.Add(10 * time.Second)
	downstream := activateLine(f, "preview")
	f.phase(2)
	leased, err := f.store.claimRun(f.ctx, f.now, f.now.Add(time.Minute))
	check(t, err)
	a, err := f.store.activeAttempt(f.ctx, leased)
	check(t, err)

	upstreamCard := f.card(local, "PAY-27", sha("c"), 1)
	queueTestLine(f, "upstream", upstreamCard)
	f.git.conflict = upstreamCard
	f.now = f.now.Add(10 * time.Second)
	activateLine(f, "qa")
	f.phase(1)
	claimed, err := f.store.ClaimDispatch(f.ctx, leased.repo, a.request)
	check(t, err)
	if claimed {
		t.Fatal("guard claimed a dispatch with a blocked upstream")
	}

	f.git.conflict = ""
	queueLineRebuild(f, "upstream")
	f.now = f.now.Add(10 * time.Second)
	upstream := activateLine(f, "qa")
	f.phase(3)
	f.now = f.now.Add(5 * time.Second)
	evidence := f.success(ci, f.run(upstream.ID))
	f.phase(2)
	check(t, f.work.step(f.ctx, leased))
	if got := f.run(downstream.ID); got.Status != domain.RunSuperseded || ci.starts != 1 {
		t.Fatalf("stale downstream candidate was not superseded: %+v", got)
	}
	f.now = f.now.Add(10 * time.Second)
	replacement := activateLine(f, "preview")
	if up := replacement.Snapshot.Upstream; up == nil || up.DeploymentID != evidence.DeploymentID {
		t.Fatalf("replacement snapshot does not inherit the latest success: %+v", replacement.Snapshot)
	}
}

func TestPostgresAC08LegacyDispatchAfterTargetBecomesProduction(t *testing.T) {
	for _, started := range []bool{false, true} {
		t.Run(fmt.Sprintf("claimed=%t", started), func(t *testing.T) {
			f, ci, _ := deploymentFixture(t)
			list := f.release("legacy", 3)
			f.card(list, "PAY-24", sha("b"), 0)
			f.queue(list, true)
			f.now = f.now.Add(10 * time.Second)
			run := f.buildNext(list)
			operationID := run.Deployments[0].OperationID
			if started {
				f.phase(1)
				f.now = f.now.Add(5 * time.Second)
			}
			extendTestLines(f, `[{"id":"publish","name":"Publish","stages":[
				{"id":"test","name":"Test","kind":"deploy","targetId":"source"},
				{"id":"release","name":"Release","kind":"release","targetId":"uat","upstreamTargetId":"source"}]}]`,
				`[{"id":"source","name":"Source","environment":"source/internal"}]`)
			f.phase(1)
			got := f.run(run.ID)
			var closed, reserved bool
			check(t, f.db.Pool().QueryRow(f.ctx, `
				SELECT d.closed_at IS NOT NULL, EXISTS (
				    SELECT 1 FROM orchestration_target_reservations p
				     WHERE p.board_id = d.board_id AND p.target_environment = d.target_environment
				) FROM orchestration_dispatches d WHERE d.operation_id = $1
			`, operationID).Scan(&closed, &reserved))
			if !started {
				if ci.starts != 0 || got.Status != domain.RunBlocked || !closed || reserved ||
					got.Deployments[0].Status != domain.DeploymentCIFailed || f.environments()[domain.EnvUAT].State != domain.EnvironmentEmpty {
					t.Fatalf("unclaimed dispatch retained production target: run=%+v closed=%t reserved=%t", got, closed, reserved)
				}
				return
			}
			if ci.starts != 1 || got.Status != domain.RunAwaitingReconciliation || closed || !reserved {
				t.Fatalf("claimed operation no longer reconcilable: run=%+v closed=%t reserved=%t", got, closed, reserved)
			}
			f.now = f.now.Add(5 * time.Second)
			f.success(ci, got)
			f.phase(2)
			if got := f.run(run.ID); got.Status != domain.RunSucceeded || ci.starts != 1 || lineTarget(f, "uat").Active != nil {
				t.Fatalf("claimed operation did not finish in place: %+v", got)
			}
		})
	}
}

func TestPostgresAC08UpstreamSuccessQueuesNeverAssignedDependent(t *testing.T) {
	f, ci, _ := deploymentFixture(t)
	configureDependentLines(f, "qa")
	_, err := f.db.Pool().Exec(f.ctx, `UPDATE deployment_line_configs
		SET topology = jsonb_set(topology, '{lines,0,stages,2,upstreamTargetId}', '"qa"')
		WHERE board_id = $1 AND revision = 2`, f.board.ID)
	check(t, err)
	queueTestLine(f, "upstream", f.card(f.list(domain.ListLocal), "PAY-25", sha("e"), 0))
	f.now = f.now.Add(10 * time.Second)
	run := activateLine(f, "qa")
	f.phase(3)
	f.now = f.now.Add(5 * time.Second)
	evidence := f.success(ci, f.run(run.ID))
	f.phase(1)
	if target := lineTarget(f, "preview"); target.Active != nil || target.Latest != nil || len(target.Queue) != 0 {
		t.Fatalf("new dependent queued before confirmation: %+v", target)
	}
	f.phase(1)
	if target := lineTarget(f, "preview"); len(target.Queue) != 1 || target.Queue[0].LineID != "downstream" {
		t.Fatalf("dependent with no assignments or history was not queued: %+v", target)
	}
	if target := lineTarget(f, "uat"); len(target.Queue) != 0 {
		t.Fatalf("unexpected unbatched UAT work: %+v", target.Queue)
	}
	if target := lineTarget(f, "prod"); len(target.Queue) != 0 {
		t.Fatalf("unexpected automatic publication work: %+v", target.Queue)
	}
	f.now = f.now.Add(10 * time.Second)
	downstream := activateLine(f, "preview")
	if downstream.ListID != "" || len(downstream.Snapshot.Cards) != 0 || downstream.Snapshot.Upstream == nil ||
		downstream.Snapshot.Upstream.DeploymentID != evidence.DeploymentID {
		t.Fatalf("empty stage did not compose solely from the confirmed upstream: %+v", downstream.Snapshot)
	}
}
