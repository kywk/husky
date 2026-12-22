package plugins

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"husky/internal/server"
)

func cleanupFixture(t *testing.T) (fixture, string) {
	t.Helper()
	f := setup(t)
	srv, err := server.New(f.db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "plugin-test-only"})
	if err != nil {
		t.Fatal(err)
	}
	f.srv = srv
	api{srv, f.db}.maintenance()
	t.Setenv("HUSKY_PLUGINS_QUOTA_BYTES", "")
	return f, strings.Split(f.w, "/")[4]
}

func seedCleanup(t *testing.T, f fixture, id string, sql string) {
	t.Helper()
	if _, err := f.db.Pool().Exec(t.Context(), sql, id); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupQuota(t *testing.T) {
	f, id := cleanupFixture(t)
	f.call("PUT", f.w+"retention", object{"expectedRevision": 0, "timeZone": "bad/zone"}, 422)
	f.call("PUT", f.w+"retention", object{"expectedRevision": 0, "quotaBytes": 100}, 200)
	f.call("PUT", f.w+"retention", object{"expectedRevision": 0, "quotaBytes": 120}, 409)
	seedCleanup(t, f, id, `INSERT INTO plugin_image_data VALUES($1,'one','12345'),($1,'two','12345')`)
	seedCleanup(t, f, id, `INSERT INTO plugin_jobs(id,workspace_id,board_scope,family,state,manifest,evidence,reserved_bytes) VALUES('task',$1,'','f','queued','{}','{}',75)`)
	usage := f.call("GET", f.w+"usage", nil, 200)
	if number(usage["usedBytes"]) != 5 || usage["status"] != "warning" {
		t.Fatal(usage)
	}
	check := func(n int64, ok bool) {
		err := pgx.BeginFunc(t.Context(), f.db.Pool(), func(tx pgx.Tx) error {
			s := scope{ctx: t.Context(), tx: tx, workspace: id}
			return s.reserve(n)
		})
		if ok && err != nil || !ok && err != (problem{429, "quota_exceeded"}) {
			t.Fatalf("reserve(%d): %v", n, err)
		}
	}
	check(20, true)
	check(21, false)
	seedCleanup(t, f, id, `UPDATE plugin_jobs SET reserved_bytes=90 WHERE workspace_id=$1`)
	check(0, false)
	f.call("GET", "/api/v1/platform/plugins/usage", nil, 200)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "")
	f.call("GET", f.w+"usage", nil, 403)
	f.call("GET", "/api/v1/platform/plugins/usage", nil, 403)
	f.call("POST", f.w+"cleanup/preview", object{}, 403)
}

func TestCleanupRecheck(t *testing.T) {
	f, id := cleanupFixture(t)
	seedCleanup(t, f, id, `INSERT INTO plugin_jobs(id,workspace_id,board_scope,family,state,manifest,evidence,updated_at)
 VALUES('job',$1,'b','f','succeeded','{}','{}',now()-interval '120 days'),
 ('busy',$1,'b','g','unknown','{}','{}',now()-interval '120 days')`)
	seedCleanup(t, f, id, `INSERT INTO plugin_outputs(id,workspace_id,run_id,step_id,name,digest,content,created_at)
 VALUES('artifact',$1,'job','s','out','d','out',now()-interval '120 days'),
 ('active',$1,'busy','s','other','d','other',now()-interval '120 days')`)
	seedCleanup(t, f, id, `INSERT INTO plugin_documents VALUES($1,'b','log','job',1,'{"message":"test"}',now()-interval '120 days'),
 ($1,'b','run','job',1,'{}',now()-interval '120 days')`)
	seedCleanup(t, f, id, `INSERT INTO plugin_documents
 SELECT $1,'','image','img-'||n,1,jsonb_build_object('id','img-'||n,'status','approved','name','demo','locked',false,'digest','hash-'||n),now()-(150-n)*interval '1 day' FROM generate_series(1,5) n`)
	seedCleanup(t, f, id, `INSERT INTO plugin_image_data SELECT $1,'img-'||n,convert_to('img-'||n,'UTF8') FROM generate_series(1,5) n`)
	preview := func() object { return f.call("POST", f.w+"cleanup/preview", object{"expectedRevision": 0}, 201) }
	execute := func(p object, status int) object {
		return f.call("POST", f.w+"cleanup/execute", object{"previewId": p["previewId"], "expectedRevision": 0}, status)
	}
	p := preview()
	if len(array(p["included"])) != 4 || len(array(p["excluded"])) != 4 {
		t.Fatal(p)
	}
	seedCleanup(t, f, id, `INSERT INTO plugin_documents VALUES($1,'','version','v',1,'{"imageId":"img-1"}',now())`)
	execute(p, 409)
	p = preview()
	seedCleanup(t, f, id, `UPDATE plugin_outputs SET locked=true WHERE workspace_id=$1 AND id='artifact'`)
	execute(p, 409)
	seedCleanup(t, f, id, `UPDATE plugin_outputs SET locked=false WHERE workspace_id=$1 AND id='artifact'`)
	p = preview()
	seedCleanup(t, f, id, `UPDATE plugin_jobs SET expires_at=now()+interval '1 hour' WHERE workspace_id=$1 AND id='job'`)
	execute(p, 409)
	seedCleanup(t, f, id, `UPDATE plugin_jobs SET expires_at=NULL WHERE workspace_id=$1 AND id='job'`)
	p = preview()
	res := execute(p, 201)
	if res["status"] != "completed" || res["reclaimedBytes"] != p["reclaimableBytes"] {
		t.Fatal(res)
	}
	execute(p, 409)
	f.call("GET", f.w+"cleanup/"+text(p["previewId"]), nil, 200)
	var ok bool
	err := f.db.Pool().QueryRow(t.Context(), `SELECT
 (SELECT array_agg(id ORDER BY id) FROM plugin_image_data WHERE workspace_id=$1)=ARRAY['img-1','img-3','img-4','img-5'] AND
 (SELECT content IS NULL AND digest='d' FROM plugin_outputs WHERE id='artifact') AND
 (SELECT content IS NOT NULL FROM plugin_outputs WHERE id='active') AND
 NOT EXISTS(SELECT FROM plugin_documents WHERE kind='log') AND EXISTS(SELECT FROM plugin_documents WHERE kind='run')`, id).Scan(&ok)
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
}

func TestCleanupDaily(t *testing.T) {
	f, id := cleanupFixture(t)
	p := f.call("POST", f.w+"cleanup/preview", object{"expectedRevision": 0}, 201)
	f.call("PUT", f.w+"retention", object{"expectedRevision": 0, "timeZone": "UTC"}, 200)
	f.call("POST", f.w+"cleanup/execute", object{"expectedRevision": 0, "previewId": p["previewId"]}, 409)
	ctx := context.Background()
	for _, hour := range []int{1, 2, 3} {
		err := pgx.BeginFunc(ctx, f.db.Pool(), func(tx pgx.Tx) error {
			s := scope{ctx: ctx, tx: tx, workspace: id, actor: "plugin-maintenance"}
			return s.daily(time.Date(2026, 12, 22, hour, 0, 0, 0, time.UTC))
		})
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM plugin_audit WHERE actor='plugin-maintenance'`).Scan(&n); err != nil || hour < 2 && n != 0 || hour >= 2 && n != 1 {
			t.Fatal(hour, n, err)
		}
	}
	if err := Maintenance(ctx, f.db); err != nil {
		t.Fatal(err)
	}
}
