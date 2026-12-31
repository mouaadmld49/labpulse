package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"labpulse/internal/protocol"
)

type fakeUpdater struct {
	err                  error
	installed, confirmed atomic.Int32
}

func (f *fakeUpdater) Install(context.Context, string) (bool, error) {
	f.installed.Add(1)
	return f.err == nil, f.err
}

func (f *fakeUpdater) Confirm() error { f.confirmed.Add(1); return nil }

func TestAgentStopsWithoutGoodbyeAfterAnUpdate(t *testing.T) {
	former := Version
	Version = "0.7.0"
	defer func() { Version = former }()
	for name, tt := range map[string]struct {
		offered string
		err     error
		stops   bool
		tries   int32
	}{
		"newer":                 {"0.8.0", nil, true, 1},
		"refused":               {"0.8.0", errors.New("bad signature"), false, 1},
		"same":                  {"0.7.0", nil, false, 0},
		"older":                 {"0.6.0", nil, false, 0},
		"nothing for this type": {"", nil, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, client := newFakeServer(t)
			f.updates = map[string]string{"linux": tt.offered, "windows": "9.9.9"}
			a := newTestAgent(t, client, time.Now)
			a.config.HeartbeatSeconds = 1
			a.spread = 0
			a.source = idleSource{}
			u := &fakeUpdater{err: tt.err}
			a.UpdateWith(u, "linux")
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			a.Run(ctx, nil, func() string { return protocol.GoodbyeStop })
			if stopped := ctx.Err() == nil; stopped != tt.stops {
				t.Errorf("stopped by itself: %v", stopped)
			}
			if u.installed.Load() != tt.tries || u.confirmed.Load() != 1 {
				t.Errorf("%d installations, %d confirmations", u.installed.Load(), u.confirmed.Load())
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			goodbye := false
			for _, m := range f.messages {
				goodbye = goodbye || m == protocol.PathGoodbye
			}
			if goodbye == tt.stops { // a restart of a few seconds is not a stop
				t.Errorf("goodbye sent: %v", goodbye)
			}
		})
	}
}
