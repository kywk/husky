package gitlab

import (
	"encoding/json"
	"strings"
	"time"

	"husky/internal/domain"
)

// Optional router data is independent of the validated GitLab deployment proof.
func (a deploymentArtifact) routingObservation(start, finish time.Time) *domain.RoutingObservation {
	var observation struct {
		Controller   string    `json:"controller"`
		ReceiptID    string    `json:"receipt_id"`
		Environment  string    `json:"environment"`
		CandidateSHA string    `json:"candidate_sha"`
		WeightBPS    *int      `json:"weight_bps"`
		ObservedAt   time.Time `json:"observed_at"`
	}
	if len(a.Routing) == 0 || json.Unmarshal(a.Routing, &observation) != nil {
		return nil
	}
	if strings.TrimSpace(observation.Controller) == "" || strings.TrimSpace(observation.ReceiptID) == "" ||
		observation.Environment != a.Environment || !strings.EqualFold(observation.CandidateSHA, a.CandidateSHA) ||
		observation.WeightBPS == nil || *observation.WeightBPS < 0 || *observation.WeightBPS > 10000 ||
		start.IsZero() || observation.ObservedAt.Before(start) || observation.ObservedAt.After(finish) {
		return nil
	}
	return &domain.RoutingObservation{
		Controller: observation.Controller, ReceiptID: observation.ReceiptID,
		WeightBPS: *observation.WeightBPS, ObservedAt: observation.ObservedAt,
	}
}
