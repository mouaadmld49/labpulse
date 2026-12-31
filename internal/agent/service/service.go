// Package service runs the agent under the control of the operating system.
package service

import (
	"context"

	"labpulse/internal/agent"
)

// Name of the service on every system.
const Name = "labpulse-agent"

// Main is the work of the service. reason tells why it stops.
type Main func(ctx context.Context, power <-chan agent.PowerEvent, reason func() string)
