package gitlab

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRoutingObservationRequiresMatchingReceipt(t *testing.T) {
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		valid  bool
	}{
		{"zero weight", func(map[string]any) {}, true},
		{"missing weight", func(r map[string]any) { delete(r, "weight_bps") }, false},
		{"negative", func(r map[string]any) { r["weight_bps"] = -1 }, false},
		{"another slot", func(r map[string]any) { r["environment"] = "slot-b" }, false},
		{"another version", func(r map[string]any) { r["candidate_sha"] = "different" }, false},
		{"old observation", func(r map[string]any) { r["observed_at"] = start.Add(-time.Hour) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := map[string]any{"controller": "gateway", "receipt_id": "r7", "environment": "slot-a", "candidate_sha": "abc", "weight_bps": 0, "observed_at": start}
			tc.change(r)
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			a := deploymentArtifact{Environment: "slot-a", CandidateSHA: "abc", Routing: raw}
			if got := a.routingObservation(start, start.Add(time.Minute)); (got != nil) != tc.valid {
				t.Fatalf("observation = %+v", got)
			}
		})
	}
}
