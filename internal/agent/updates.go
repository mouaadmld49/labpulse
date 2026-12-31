package agent

import (
	"context"
	"math/rand/v2"
	"time"

	"labpulse/internal/protocol"
)

// Updater replaces the program of the agent. Implemented by update.Updater.
type Updater interface {
	Install(ctx context.Context, offered string) (bool, error)
	Confirm() error
}

const (
	// updateSpread stops a whole room from downloading at the same moment.
	updateSpread = 2 * time.Minute
	// updateRetry is long: a refused file will not become a good one by itself.
	updateRetry = time.Hour
)

// UpdateWith lets the agent replace itself. system is windows or linux.
func (a *Agent) UpdateWith(u Updater, system string) { a.updater, a.system = u, system }

// reached is called after each successful heartbeat.
func (a *Agent) reached(answer protocol.HeartbeatResponse) {
	if a.updater == nil {
		return
	}
	a.confirmed.Do(func() {
		if err := a.updater.Confirm(); err != nil {
			a.log.Error("cannot confirm this version", "error", err)
		}
	})
	if offered := answer.Updates[a.system]; protocol.Newer(offered, Version) {
		select {
		case a.offers <- offered:
		default: // already busy with one
		}
	}
}

// updates installs what the server offers, then calls restart.
func (a *Agent) updates(ctx context.Context, restart func()) {
	for {
		var offered string
		select {
		case <-ctx.Done():
			return
		case offered = <-a.offers:
		}
		if !pause(ctx, time.Duration(rand.Int64N(int64(a.spread)+1)), nil, nil) { //nolint:gosec // spreading load needs no secrecy.
			return
		}
		done, err := a.updater.Install(ctx, offered)
		if err != nil {
			a.log.Error("update refused", "offered", offered, "error", err)
		}
		if done {
			a.log.Info("program replaced, starting again", "version", offered)
			restart()
			return
		}
		if !pause(ctx, updateRetry, nil, nil) {
			return
		}
	}
}
