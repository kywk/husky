package plugins

// HA01 baseline: two service replicas share one PostgreSQL schema, each with
// its own pool and machine listener behind one logical front door. Two Runner
// identities claim through it. Cases that the current code fails call
// hatest.Gap with the batch that owns the fix; HUSKY_HA_STRICT=1 fails them.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"husky/internal/hatest"
	"husky/internal/pluginrunner"
	"husky/internal/pluginsource"
	"husky/internal/plugintransport"
	"husky/internal/server"
	"husky/internal/store"
)

type haReplica struct {
	name    string
	db      *store.Store
	backend Backend
	faults  *hatest.Faults
	machine *httptest.Server
	api     *server.Server
}

type haCluster struct {
	fixture
	a, b    *haReplica
	runners []hatest.Machine
	front   *hatest.Front
	board   string
}

// haSetup builds the shared fixture with a two-group flow: g1 runs scan and
// lint in parallel, g2 runs report after g1.
func haSetup(t *testing.T) *haCluster {
	f := setup(t)
	d := f.flow()
	versionID := text(obj(array(obj(array(d["groups"])[0])["steps"])[0])["versionId"])
	step := func(id string) object {
		return object{"id": id, "versionId": versionID, "enabled": true, "onError": "continue", "overrides": object{"threshold": 0}}
	}
	d["expectedRevision"] = 1
	d["groups"] = []any{object{"id": "g1", "steps": []any{step("scan"), step("lint")}}, object{"id": "g2", "steps": []any{step("report")}}}
	f.call("PUT", f.b+"flows/default/sit", d, 200)

	serverID, runners := hatest.PKI(t, 2)
	bindings := `{"` + runners[0].Fingerprint + `":"local","` + runners[1].Fingerprint + `":"local"}`
	t.Setenv("HUSKY_PLUGINS_MANUAL", "true")
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "true")
	t.Setenv("HUSKY_PLUGINS_POOLS", "local")
	t.Setenv("HUSKY_PLUGINS_RUNNERS", bindings)
	for i, r := range runners {
		f.call("POST", "/api/v1/platform/plugins/runners", object{"name": "runner-" + string(rune('1'+i)), "fingerprint": r.Fingerprint, "poolId": "local", "capacity": 2, "platform": "linux/amd64"}, 201)
	}
	f.call("PUT", f.w+"runner-bindings", object{"poolId": "local", "capacity": 2, "concurrency": 2, "expectedRevision": 0}, 200)

	c := &haCluster{fixture: f, runners: runners, board: strings.Split(f.b, "/")[4]}
	c.a, c.b = c.replica(t, "A", serverID), c.replica(t, "B", serverID)
	c.front = hatest.NewFront(t, c.a.machine.Listener.Addr().String())
	return c
}

func (c *haCluster) replica(t *testing.T, name string, id hatest.Machine) *haReplica {
	var path string
	if err := c.db.Pool().QueryRow(context.Background(), "SHOW search_path").Scan(&path); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(c.dsn())
	q := u.Query()
	q.Set("search_path", path)
	u.RawQuery = q.Encode()
	db, err := store.Open(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	r := &haReplica{name: name, db: db, faults: hatest.NewFaults()}
	r.backend = Backend{DB: db, Prepare: func(context.Context, *plugintransport.Job, pluginsource.Event) error { return nil }}
	r.machine = httptest.NewUnstartedServer(r.faults.Wrap(plugintransport.Handler(r.backend)))
	if r.machine.TLS, err = id.Files.ServerConfig(); err != nil {
		t.Fatal(err)
	}
	r.machine.StartTLS()
	t.Cleanup(r.machine.Close)
	if r.api, err = server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "plugin-test-only"}); err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(r.api, db)
	return r
}

func (c *haCluster) dsn() string { return os.Getenv("HUSKY_TEST_DATABASE_URL") }

// enqueue observes one trusted pipeline success and returns the run id.
func (c *haCluster) enqueue(t *testing.T, key string) string {
	t.Helper()
	e := pluginsource.Event{BoardID: c.board, LineID: "default", StageID: "sit", Kind: "deployment.succeeded", At: c.eventTime(), Key: key}
	if err := c.a.backend.observe(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := c.db.Pool().QueryRow(context.Background(), `SELECT run_id FROM plugin_events WHERE event_key=$1`, key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (c *haCluster) state(t *testing.T, id string) (state string, generation int64) {
	t.Helper()
	if err := c.db.Pool().QueryRow(context.Background(), `SELECT state,generation FROM plugin_jobs WHERE id=$1`, id).Scan(&state, &generation); err != nil {
		t.Fatal(err)
	}
	return
}

func (c *haCluster) waitState(t *testing.T, id string, want string, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if s, _ := c.state(t, id); s == want {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func (c *haCluster) expire(t *testing.T, id string, backoff time.Duration) {
	t.Helper()
	_, err := c.db.Pool().Exec(context.Background(), `UPDATE plugin_jobs SET expires_at=clock_timestamp()-interval '1 second',updated_at=clock_timestamp()-$2::interval WHERE id=$1`, id, backoff.String())
	if err != nil {
		t.Fatal(err)
	}
}

var claim = plugintransport.ClaimRequest{PoolID: "local", Platform: "linux/amd64", Capacity: 2}

// recorder is a deterministic executor: it records every step it starts and
// can stop before a chosen step until the test releases it.
type recorder struct {
	mu      sync.Mutex
	started []string
	runs    atomic.Int32
	pauseAt string
	paused  chan struct{}
	resume  chan struct{}
}

func newRecorder(pauseAt string) *recorder {
	return &recorder{pauseAt: pauseAt, paused: make(chan struct{}), resume: make(chan struct{})}
}

func (r *recorder) Prepare(context.Context, plugintransport.Job) error { return nil }

func (r *recorder) Run(ctx context.Context, p pluginrunner.Plan, _ *pluginrunner.Proxy, gate func(context.Context) error) (pluginrunner.Result, error) {
	r.runs.Add(1)
	zero := 0
	res := pluginrunner.Result{Execution: "succeeded"}
	for _, group := range p.Groups {
		for _, s := range group {
			if s.ID == r.pauseAt {
				close(r.paused)
				select {
				case <-r.resume:
				case <-ctx.Done():
					return res, ctx.Err()
				}
			}
			if err := gate(ctx); err != nil {
				return res, err
			}
			r.mu.Lock()
			r.started = append(r.started, s.ID)
			r.mu.Unlock()
			res.Steps = append(res.Steps, pluginrunner.StepResult{ID: s.ID, Execution: "succeeded", ExitCode: &zero})
		}
	}
	return res, nil
}

func (c *haCluster) runClient(t *testing.T, m hatest.Machine, exec plugintransport.Executor) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	client := plugintransport.Client{WorkerURL: "https://" + c.front.Addr(), TLS: m.Files, Claim: claim, BaseDir: t.TempDir(), Executor: exec, RenewEvery: 100 * time.Millisecond}
	go func() { defer close(done); client.Run(ctx) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

// HA-AC03: two Runners race through different replicas. One wins the whole
// plan; the other stays idle. A draining node takes no new work.
func TestHAClaimRace(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "race")
	ctx := context.Background()
	var wg sync.WaitGroup
	jobs := make([]*plugintransport.Job, 2)
	errs := make([]error, 2)
	for i, r := range []*haReplica{c.a, c.b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			jobs[i], errs[i] = r.backend.Claim(ctx, c.runners[i].Fingerprint, claim)
		}()
	}
	wg.Wait()
	won := 0
	for i := range jobs {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if jobs[i] != nil {
			won++
			if jobs[i].AttemptID != id || len(jobs[i].Plan.Groups) != 2 || len(jobs[i].Plan.Groups[0]) != 2 {
				t.Fatalf("wrong plan %+v", jobs[i].Plan)
			}
		}
	}
	if s, g := c.state(t, id); won != 1 || s != "preparing" || g != 1 {
		t.Fatalf("won=%d state=%s generation=%d", won, s, g)
	}
	winner, loser := 0, 1
	if jobs[1] != nil {
		winner, loser = 1, 0
	}
	c.call("POST", "/api/v1/platform/plugins/runners/"+c.runners[loser].Fingerprint+"/drain", object{"expectedRevision": 1}, 201)
	c.enqueue(t, "race-2")
	if j, err := c.b.backend.Claim(ctx, c.runners[loser].Fingerprint, claim); err != nil || j != nil {
		t.Fatalf("draining node claimed %v %v", j, err)
	}
	reason := func() (string, object) {
		t.Helper()
		q := c.call("GET", "/api/v1/platform/plugins/queue", nil, 200)
		items := array(q["items"])
		if len(items) != 1 {
			t.Fatalf("queue %v", q)
		}
		return text(obj(items[0])["reason"]), obj(q["summary"])
	}
	if r, summary := reason(); r != "nodes_busy" || number(summary["queued"]) != 1 || number(summary["active"]) != 1 || number(summary["drainingNodes"]) != 1 {
		t.Fatalf("busy reason %s summary %v", r, summary)
	}
	c.call("POST", "/api/v1/platform/plugins/runners/"+c.runners[winner].Fingerprint+"/drain", object{"expectedRevision": 1}, 201)
	if r, _ := reason(); r != "nodes_draining" {
		t.Fatalf("draining reason %s", r)
	}
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "false")
	if r, _ := reason(); r != "dispatch_paused" {
		t.Fatalf("paused reason %s", r)
	}
}

// HA-AC04: replica A disappears mid-plan; the Runner renews through B within
// the safety window and finishes with one start and one execution.
func TestHARunnerFailover(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "failover")
	rec := newRecorder("report")
	c.runClient(t, c.runners[0], rec)
	select {
	case <-rec.paused:
	case <-time.After(10 * time.Second):
		t.Fatal("plan never reached group 2")
	}
	c.front.Switch("")
	for deadline := time.Now().Add(5 * time.Second); c.front.Refused() == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	c.front.Switch(c.b.machine.Listener.Addr().String())
	close(rec.resume)
	if !c.waitState(t, id, "succeeded", 5*time.Second) {
		s, _ := c.state(t, id)
		t.Fatalf("failover did not finish the plan (state %s, runs %d)", s, rec.runs.Load())
	}
	if rec.runs.Load() != 1 || c.a.faults.Count("started")+c.b.faults.Count("started") != 1 || c.b.faults.Count("complete") != 1 {
		t.Fatalf("runs=%d started=%d", rec.runs.Load(), c.a.faults.Count("started"))
	}
	if strings.Join(rec.started, ",") != "scan,lint,report" {
		t.Fatalf("steps %v", rec.started)
	}
}

// HA-AC04: the started commit succeeds but its acknowledgement is lost. The
// Runner must confirm by resending, then start the plan exactly once.
func TestHALostStartedAck(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "lost-started")
	c.a.faults.Inject("started", hatest.DropAfter, 1)
	rec := newRecorder("")
	c.runClient(t, c.runners[0], rec)
	if !c.waitState(t, id, "succeeded", 5*time.Second) {
		s, _ := c.state(t, id)
		t.Fatalf("lost started ack abandoned the job (state %s, started requests %d)", s, c.a.faults.Count("started"))
	}
	if rec.runs.Load() != 1 {
		t.Fatalf("executed %d times", rec.runs.Load())
	}
}

// HA-AC04: the completion commits but its acknowledgement is lost. The
// identical report replays successfully; a different report is refused.
func TestHALostCompleteAck(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "lost-complete")
	c.a.faults.Inject("complete", hatest.DropAfter, 1)
	rec := newRecorder("")
	c.runClient(t, c.runners[0], rec)
	if !c.waitState(t, id, "succeeded", 5*time.Second) {
		t.Fatal("completion not committed")
	}
	var gen int64
	c.db.Pool().QueryRow(context.Background(), `SELECT generation FROM plugin_jobs WHERE id=$1`, id).Scan(&gen)
	lease := plugintransport.Lease{AttemptID: id, LeaseGeneration: gen}
	other := plugintransport.Report{Result: pluginrunner.Result{Execution: "failed"}, Failure: "invalid_manifest"}
	if err := c.b.backend.Complete(context.Background(), c.runners[0].Fingerprint, lease, other); err == nil {
		t.Fatal("conflicting report accepted after completion")
	}
	deadline := time.Now().Add(3 * time.Second)
	for c.a.faults.Count("complete") < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if c.a.faults.Count("complete") < 2 {
		t.Fatal("Runner did not resend the identical report after a lost completion ack")
	}
	if rec.runs.Load() != 1 {
		t.Fatalf("executed %d times", rec.runs.Load())
	}
}

// HA-AC05: preparing leases requeue twice with 15s and 60s backoff, then
// fail. Two reapers on different replicas move each expiry exactly once.
func TestHAPreparingExpiry(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "prep")
	ctx := context.Background()
	backoff := []time.Duration{0, 16 * time.Second, 61 * time.Second}
	var first plugintransport.Lease
	for round, wait := range backoff {
		if round > 0 {
			if j, _ := c.a.backend.Claim(ctx, c.runners[1].Fingerprint, claim); j != nil {
				t.Fatalf("round %d claimed before backoff", round)
			}
			c.expire(t, id, wait)
		}
		j, err := c.a.backend.Claim(ctx, c.runners[round%2].Fingerprint, claim)
		if err != nil || j == nil || j.LeaseGeneration != int64(round+1) {
			t.Fatalf("round %d claim %v %v", round, j, err)
		}
		if round == 0 {
			first = j.Lease
		}
		c.expire(t, id, 0)
		var wg sync.WaitGroup
		for _, r := range []*haReplica{c.a, c.b} {
			wg.Add(1)
			go func() { defer wg.Done(); r.backend.Reap(ctx) }()
		}
		wg.Wait()
		want := "queued"
		if round == 2 {
			want = "failed"
		}
		if s, g := c.state(t, id); s != want || g != int64(round+1) {
			t.Fatalf("round %d state=%s generation=%d", round, s, g)
		}
	}
	if _, err := c.b.backend.Heartbeat(ctx, c.runners[0].Fingerprint, first); err == nil {
		t.Fatal("stale generation renewed")
	}
}

// HA-AC05: a started lease that expires becomes unknown. No second Runner
// takes over and late reports from the old generation are refused.
func TestHARunningExpiry(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "running")
	ctx := context.Background()
	j, err := c.a.backend.Claim(ctx, c.runners[0].Fingerprint, claim)
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
	if err := c.a.backend.Started(ctx, c.runners[0].Fingerprint, j.Lease); err != nil {
		t.Fatal(err)
	}
	c.expire(t, id, 0)
	var wg sync.WaitGroup
	for _, r := range []*haReplica{c.a, c.b} {
		wg.Add(1)
		go func() { defer wg.Done(); r.backend.Reap(ctx) }()
	}
	wg.Wait()
	if s, _ := c.state(t, id); s != "unknown" {
		t.Fatalf("state %s", s)
	}
	if other, _ := c.b.backend.Claim(ctx, c.runners[1].Fingerprint, claim); other != nil {
		t.Fatal("second runner took over an unknown run")
	}
	zero := 0
	late := plugintransport.Report{Result: pluginrunner.Result{Execution: "succeeded", Steps: []pluginrunner.StepResult{{ID: "scan", Execution: "succeeded", ExitCode: &zero}, {ID: "lint", Execution: "succeeded", ExitCode: &zero}, {ID: "report", Execution: "succeeded", ExitCode: &zero}}}}
	if err := c.b.backend.Complete(ctx, c.runners[0].Fingerprint, j.Lease, late); err == nil {
		t.Fatal("late report overwrote unknown")
	}
	if _, err := c.b.backend.Heartbeat(ctx, c.runners[0].Fingerprint, j.Lease); err == nil {
		t.Fatal("late heartbeat accepted")
	}
}

// HA-AC05 / HA06: a replica that cannot reach the database must answer 503 so
// the Runner retries within its window; a stale lease must stay 409.
func TestHATransientStatus(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "status")
	j, err := c.a.backend.Claim(context.Background(), c.runners[0].Fingerprint, claim)
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
	post := func(r *haReplica, lease plugintransport.Lease) int {
		body := `{"attemptId":"` + lease.AttemptID + `","leaseGeneration":` + itoa(lease.LeaseGeneration) + `}`
		req := httptest.NewRequest("POST", "/internal/v1/plugin-runner/attempts/"+id+"/heartbeat", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{c.runners[0].Leaf}}}
		w := httptest.NewRecorder()
		plugintransport.Handler(r.backend).ServeHTTP(w, req)
		return w.Code
	}
	if code := post(c.a, plugintransport.Lease{AttemptID: id, LeaseGeneration: j.LeaseGeneration + 5}); code != http.StatusConflict {
		t.Fatalf("stale lease got %d", code)
	}
	c.b.db.Close()
	if code := post(c.b, j.Lease); code != http.StatusServiceUnavailable {
		t.Fatalf("database outage is reported as %d, indistinguishable from a lost lease", code)
	}
	if code := post(c.a, j.Lease); code != http.StatusOK {
		t.Fatalf("healthy replica renewal got %d", code)
	}
}

// HA-AC06: concurrent retries through A and B create one new run in the same
// family; reconcile needs evidence and records who decided.
func TestHACommandRace(t *testing.T) {
	c := haSetup(t)
	id := c.enqueue(t, "retry")
	ctx := context.Background()
	j, err := c.a.backend.Claim(ctx, c.runners[0].Fingerprint, claim)
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
	if err := c.a.backend.Complete(ctx, c.runners[0].Fingerprint, j.Lease, plugintransport.Report{Failure: "prepare_failed", Result: pluginrunner.Result{Execution: "failed"}}); err != nil {
		t.Fatal(err)
	}
	run := c.call("GET", c.fixture.b+"runs/"+id, nil, 200)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i, r := range []*haReplica{c.a, c.b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", c.fixture.b+"runs/"+id+"/retry", strings.NewReader(`{"reason":"ha","expectedRevision":`+itoa(int64(number(run["revision"])))+`}`))
			req.Header.Set("Authorization", "Bearer plugin-test-only")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "retry-"+r.name)
			w := httptest.NewRecorder()
			r.api.ServeHTTP(w, req)
			codes[i] = w.Code
		}()
	}
	wg.Wait()
	var family int
	c.db.Pool().QueryRow(ctx, `SELECT count(*) FROM plugin_jobs WHERE family=$1`, j.Plan.FamilyID).Scan(&family)
	ok := 0
	for _, code := range codes {
		if code < 300 {
			ok++
		}
	}
	if ok != 1 || family != 2 {
		t.Fatalf("codes %v family %d", codes, family)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// HA-AC09: a draining replica hands out no new plans; renewals still work.
func TestHAReplicaDrainStopsClaims(t *testing.T) {
	c := haSetup(t)
	c.enqueue(t, "drain")
	ctx := context.Background()
	draining := c.b.backend
	draining.Draining = func() bool { return true }
	if j, err := draining.Claim(ctx, c.runners[0].Fingerprint, claim); err != nil || j != nil {
		t.Fatalf("draining replica claimed %v %v", j, err)
	}
	j, err := c.a.backend.Claim(ctx, c.runners[0].Fingerprint, claim)
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
	if _, err := draining.Heartbeat(ctx, c.runners[0].Fingerprint, j.Lease); err != nil {
		t.Fatalf("draining replica refused renewal: %v", err)
	}
}

// HA-AC02: observers on both replicas see the same trusted evidence many times
// at once. Each legitimate stage event yields exactly one plan; a second target
// and a source retry are separate events; shadow events are never backfilled.
func TestHAConcurrentObservers(t *testing.T) {
	c := haSetup(t)
	ctx := context.Background()
	at := c.eventTime()
	event := func(target, attempt string) pluginsource.Event {
		e := pluginsource.Event{BoardID: c.board, LineID: "default", StageID: "sit", Kind: "deployment.succeeded", At: at, SourceRunID: "run-1", TargetID: target, AttemptID: attempt}
		e.Key = strings.Join([]string{e.Kind, e.BoardID, e.SourceRunID, e.TargetID, e.AttemptID}, "/")
		return e
	}
	events := []pluginsource.Event{event("sit-a", "attempt-1"), event("sit-b", "attempt-1"), event("sit-a", "attempt-2")}
	var wg sync.WaitGroup
	errs := make(chan error, 48)
	for i := range 16 {
		for _, e := range events {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := c.a
				if i%2 == 1 {
					r = c.b
				}
				if err := r.backend.observe(ctx, e); err != nil {
					errs <- err
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var jobs, queued int
	c.db.Pool().QueryRow(ctx, `SELECT count(*) FROM plugin_jobs`).Scan(&jobs)
	c.db.Pool().QueryRow(ctx, `SELECT count(*) FROM plugin_events WHERE outcome='queued' AND run_id IS NOT NULL`).Scan(&queued)
	if jobs != 3 || queued != 3 {
		t.Fatalf("jobs=%d queued events=%d, want 3 each", jobs, queued)
	}

	// Observation mode records a shadow; enabling automation later must not
	// turn that shadow into a run.
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "false")
	shadow := event("sit-a", "attempt-3")
	if err := c.b.backend.observe(ctx, shadow); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "true")
	if err := c.a.backend.observe(ctx, shadow); err != nil {
		t.Fatal(err)
	}
	var outcome string
	c.db.Pool().QueryRow(ctx, `SELECT outcome FROM plugin_events WHERE event_key=$1`, shadow.Key).Scan(&outcome)
	c.db.Pool().QueryRow(ctx, `SELECT count(*) FROM plugin_jobs`).Scan(&jobs)
	if outcome != "shadow" || jobs != 3 {
		t.Fatalf("shadow backfilled: outcome=%s jobs=%d", outcome, jobs)
	}
}

// HA-AC06: deliveries keep one receipt per family step and action. A failed
// (never dispatched) delivery may be sent again only by a later attempt in the
// family; pending or unknown receipts are never resent. Unknown runs cannot be
// retried, only confirmed with evidence or abandoned by a named reason, and the
// old generation's late report is refused.
func TestHADeliveryReceiptsAndUnknown(t *testing.T) {
	c := haSetup(t)
	ctx := context.Background()
	const url = "https://notify.example.com/approved"
	t.Setenv("HUSKY_PLUGINS_OUTBOUND", "true")
	t.Setenv("HUSKY_PLUGINS_DESTINATIONS", url)
	t.Setenv("HUSKY_PLUGINS_OUTBOUND_REFS", "env:PL_TEST")
	t.Setenv("PL_TEST", uid())
	id := c.enqueue(t, "deliver")
	node := c.runners[0].Fingerprint
	job, err := c.a.backend.Claim(ctx, node, claim)
	if err != nil || job == nil {
		t.Fatal(job, err)
	}
	ver := job.Plan.Groups[0][0].VersionID
	c.call("POST", c.w+"credentials", object{"alias": "mail", "versionIds": []string{ver}, "actions": []string{"notify"}, "destinations": []string{url}, "secretRef": "env:PL_TEST", "expectedRevision": 0}, 201)
	if err := c.a.backend.Started(ctx, node, job.Lease); err != nil {
		t.Fatal(err)
	}
	delivery := func(attempt string) pluginrunner.Delivery {
		return pluginrunner.Delivery{WorkspaceID: job.Plan.WorkspaceID, FamilyID: job.Plan.FamilyID, AttemptID: attempt, StepID: "scan", VersionID: ver, Connection: pluginrunner.Connection{Alias: "mail", Action: "notify"}}
	}
	history := func() string {
		var h string
		c.db.Pool().QueryRow(ctx, `SELECT string_agg(status, ',' ORDER BY id) FROM plugin_receipt_events`).Scan(&h)
		return h
	}
	// The approved IP list is empty, so the send is refused before dispatch.
	for range 2 {
		r, err := c.b.backend.Deliver(ctx, node, job.Lease, delivery(id))
		if err != nil || r.Status != "failed" {
			t.Fatalf("delivery %+v %v", r, err)
		}
	}
	if h := history(); h != "pending,failed,reused" {
		t.Fatalf("history %s", h)
	}
	zero := 0
	steps := []pluginrunner.StepResult{{ID: "scan", Execution: "failed", Reason: "delivery_failed", ExitCode: &zero}, {ID: "lint", Execution: "succeeded", ExitCode: &zero}, {ID: "report", Execution: "succeeded", ExitCode: &zero}}
	if err := c.a.backend.Complete(ctx, node, job.Lease, plugintransport.Report{Result: pluginrunner.Result{Execution: "failed", Steps: steps}}); err != nil {
		t.Fatal(err)
	}
	run := c.call("GET", c.fixture.b+"runs/"+id, nil, 200)
	retry := c.call("POST", c.fixture.b+"runs/"+id+"/retry", object{"reason": "notify again", "expectedRevision": run["revision"]}, 202)
	second := text(retry["id"])
	if text(retry["parentRunId"]) != id {
		t.Fatalf("retry lost its source: %v", retry)
	}
	job2, err := c.b.backend.Claim(ctx, node, claim)
	if err != nil || job2 == nil || job2.AttemptID != second || job2.Plan.FamilyID != job.Plan.FamilyID {
		t.Fatalf("retry claim %v %v", job2, err)
	}
	if err := c.b.backend.Started(ctx, node, job2.Lease); err != nil {
		t.Fatal(err)
	}
	if r, _ := c.a.backend.Deliver(ctx, node, job2.Lease, delivery(second)); r.Status != "failed" {
		t.Fatalf("retry could not reclaim a failed receipt: %+v", r)
	}
	// The response of a dispatched send was lost: unknown stays final.
	c.db.Pool().Exec(ctx, `UPDATE plugin_receipts SET status='unknown'`)
	if r, _ := c.a.backend.Deliver(ctx, node, job2.Lease, delivery(second)); r.Status != "unknown" {
		t.Fatalf("unknown receipt resent: %+v", r)
	}
	if h := history(); h != "pending,failed,reused,pending,failed,reused" {
		t.Fatalf("history %s", h)
	}

	// Cancel the running retry: unknown, not retryable, reconciled by a person.
	run = c.call("GET", c.fixture.b+"runs/"+second, nil, 200)
	run = c.call("POST", c.fixture.b+"runs/"+second+"/cancel", object{"reason": "host lost", "expectedRevision": run["revision"]}, 201)
	if run["execution"] != "unknown" {
		t.Fatalf("cancel running: %v", run["execution"])
	}
	c.call("POST", c.fixture.b+"runs/"+second+"/retry", object{"reason": "again", "expectedRevision": run["revision"]}, 409)
	c.call("POST", c.fixture.b+"runs/"+second+"/reconcile", object{"reason": "checked", "decision": "confirm", "expectedRevision": run["revision"]}, 422)
	run = c.call("POST", c.fixture.b+"runs/"+second+"/reconcile", object{"reason": "receiver has no record", "decision": "abandon", "expectedRevision": run["revision"]}, 201)
	if run["execution"] != "canceled" || text(run["resolvedBy"]) == "" || text(run["reason"]) != "receiver has no record" {
		t.Fatalf("abandon not auditable: %v", run)
	}
	late := plugintransport.Report{Result: pluginrunner.Result{Execution: "succeeded", Steps: []pluginrunner.StepResult{{ID: "scan", Execution: "succeeded", ExitCode: &zero}, {ID: "lint", Execution: "succeeded", ExitCode: &zero}, {ID: "report", Execution: "succeeded", ExitCode: &zero}}}}
	if err := c.b.backend.Complete(ctx, node, job2.Lease, late); err == nil {
		t.Fatal("late report from the old generation accepted")
	}
	if s, _ := c.state(t, second); s != "canceled" {
		t.Fatalf("late report changed state to %s", s)
	}
}
