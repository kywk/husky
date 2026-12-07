package webhooks

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{"endpoint.Events": "deploy_failed", "endpoint.Format": "husky", "delivery.Type": "deploy_failed", "delivery.State": "pending"}
	contractsample.Check(t, "webhooks", map[string][]string{
		"webhookContracts": {"TargetWebhookEndpoints", "WebhookDelivery", "WebhookDeliveryPage", "WebhookEndpoint"},
	}, []contractsample.Sample{
		{Name: "endpoints", TSType: "TargetWebhookEndpoints", Value: contractsample.Of[endpointList](values)},
		{Name: "webhookEndpoint", TSType: "WebhookEndpoint", Value: contractsample.Of[endpoint](values)},
		{Name: "webhookDelivery", TSType: "WebhookDelivery", Value: contractsample.Of[delivery](values)},
		{Name: "deliveries", TSType: "WebhookDeliveryPage", Value: contractsample.Of[deliveryPage](values)},
	})
}
