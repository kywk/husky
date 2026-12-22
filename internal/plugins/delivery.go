package plugins

import (
	"context"
	"husky/internal/pluginrunner"
	"husky/internal/plugintransport"
)

func (b Backend) Deliver(ctx context.Context, runner string, l plugintransport.Lease, d pluginrunner.Delivery) (pluginrunner.Receipt, error) {
	return pluginrunner.Receipt{}, conflict("delivery_disabled")
}
