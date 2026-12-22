package plugins

import (
	"context"
	"husky/internal/pluginsource"
	"strings"
	"testing"
	"time"
)

func TestEvents(t *testing.T) {
	f := setup(t)
	d := f.flow()
	e := pluginsource.Event{BoardID: strings.Split(f.b, "/")[4], LineID: "default", StageID: "sit", Kind: "deployment.succeeded", At: f.eventTime(), Key: "first"}
	b := NewBackend(f.db)
	observe := func(key string) {
		t.Helper()
		e.Key = key
		if err := b.observe(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "false")
	observe("shadow")
	d["expectedRevision"] = 1
	d["enabled"] = false
	f.call("PUT", f.b+"flows/default/sit", d, 200)
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "true")
	observe("shadow")
	observe("first")
	observe("first")
	e.At = f.eventTime()
	observe("later")
	items := array(f.call("GET", f.b+"runs", nil, 200)["items"])
	if len(items) != 1 || number(obj(items[0])["flowRevision"]) != 1 {
		t.Fatalf("wrong runs: %d", len(items))
	}
}

// Use the same clock as plugin_documents.recorded_at, even when the database
// is in a separate VM.
func (f fixture) eventTime() time.Time {
	f.t.Helper()
	var at time.Time
	if err := f.db.Pool().QueryRow(context.Background(), "SELECT clock_timestamp()").Scan(&at); err != nil {
		f.t.Fatal(err)
	}
	return at
}
