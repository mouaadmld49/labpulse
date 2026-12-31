package agent

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"labpulse/internal/agent/buffer"
	"labpulse/internal/agent/collector"
	"labpulse/internal/agent/transport"
	"labpulse/internal/protocol"
)

func ptr(v float64) *float64 { return &v }

func TestAggregator(t *testing.T) {
	var a aggregator
	at := time.Date(2027, 1, 11, 9, 0, 5, 0, time.UTC)
	if a.add(at, collector.Reading{CPU: ptr(10)}) != nil || a.add(at.Add(10*time.Second), collector.Reading{CPU: ptr(30), RAM: ptr(50)}) != nil {
		t.Fatal("the minute is not over")
	}
	m := a.add(at.Add(time.Minute), collector.Reading{})
	if m == nil || m.Samples != 2 || *m.CPU != (protocol.Stat{Min: 10, Avg: 20, Max: 30}) || *m.RAM != (protocol.Stat{Min: 50, Avg: 50, Max: 50}) {
		t.Fatalf("got %+v", m)
	}
	if m.Temperature != nil {
		t.Error("a missing sensor must stay missing, not become 0")
	}
	if m = a.add(at, collector.Reading{}); m == nil || m.CPU != nil {
		t.Errorf("a clock going back closes the minute: %+v", m)
	}
}

func TestServerClockGivesDistinctStableMinutes(t *testing.T) {
	local := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	server := time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)
	for _, shift := range []time.Duration{0, 29900 * time.Millisecond, 30 * time.Second, 45 * time.Second} {
		var c serverClock
		var previous time.Time
		for i := range 200 {
			elapsed := time.Duration(i) * time.Minute
			noise := time.Duration(i%7-3) * 200 * time.Millisecond // network
			c.update(server.Add(shift+elapsed+noise), local.Add(elapsed), local.Add(elapsed))
			got := c.name(local.Add(elapsed))
			if i > 0 && got.Sub(previous) != time.Minute {
				t.Fatalf("shift %v, minute %d: step of %v", shift, i, got.Sub(previous))
			}
			previous = got
		}
	}
	var c serverClock
	c.update(server, local, local)
	c.update(server.Add(time.Hour), local, local) // the local clock was corrected
	if c.offset != server.Add(time.Hour).Sub(local) {
		t.Error("a real change must be followed")
	}
}

// fakeServer answers like the real one and remembers what it received.
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	status   int // 0: normal
	now      time.Time
	messages []string
	updates  map[string]string
	minutes  []protocol.Minute
}

func newFakeServer(t *testing.T) (*fakeServer, *transport.Client) {
	t.Helper()
	f := &fakeServer{now: time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		f.messages = append(f.messages, r.URL.Path)
		switch r.URL.Path {
		case protocol.PathHeartbeat:
			_ = json.NewEncoder(w).Encode(protocol.HeartbeatResponse{ServerTime: f.now, Config: protocol.DefaultConfig(), Updates: f.updates})
		case protocol.PathMetrics:
			var in protocol.MetricsRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			f.minutes = append(f.minutes, in.Minutes...)
			_ = json.NewEncoder(w).Encode(protocol.MetricsResponse{})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(f.Close)
	ca := pemOf(f.Certificate().Raw)
	client, err := transport.NewClient(f.URL, "secret", ca)
	if err != nil {
		t.Fatal(err)
	}
	return f, client
}

func (f *fakeServer) set(status int) { f.mu.Lock(); f.status = status; f.mu.Unlock() }

func newTestAgent(t *testing.T, client *transport.Client, now func() time.Time) *Agent {
	t.Helper()
	q, err := buffer.Open(filepath.Join(t.TempDir(), "queue"), buffer.Capacity)
	if err != nil {
		t.Fatal(err)
	}
	return New(client, nil, q, now, slog.New(slog.DiscardHandler))
}

func TestMinutesWaitForTheServerTime(t *testing.T) {
	f, client := newFakeServer(t)
	local := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC) // dead battery
	a := newTestAgent(t, client, func() time.Time { return local })
	a.finish(&protocol.Minute{Start: local.Add(-2 * time.Minute), Samples: 6}, nil)
	if a.queue.Len() != 0 {
		t.Fatal("a minute with a wrong date was queued")
	}
	a.heartbeat(t.Context(), collector.Reading{})
	a.finish(&protocol.Minute{Start: local.Add(-time.Minute), Samples: 6}, nil)
	if _, err := a.deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.minutes) != 2 || !f.minutes[0].Start.Equal(f.now.Add(-2*time.Minute)) || !f.minutes[1].Start.Equal(f.now.Add(-time.Minute)) {
		t.Errorf("got %+v", f.minutes)
	}
}

func TestNothingIsLostWhileTheServerIsDown(t *testing.T) {
	f, client := newFakeServer(t)
	a := newTestAgent(t, client, func() time.Time { return f.now })
	a.heartbeat(t.Context(), collector.Reading{})
	f.set(http.StatusBadGateway)
	for i := range 130 {
		a.finish(&protocol.Minute{Start: f.now.Add(time.Duration(i) * time.Minute), Samples: 6}, nil)
	}
	if _, err := a.deliver(t.Context()); err == nil || a.queue.Len() != 130 {
		t.Fatalf("%v, %d waiting", err, a.queue.Len())
	}
	f.set(0)
	a.retry(t.Context(), "test", a.deliver)
	if len(f.minutes) != 130 || a.queue.Len() != 0 {
		t.Errorf("%d received, %d waiting", len(f.minutes), a.queue.Len())
	}
	// A message that the server can never accept must not block the next ones.
	f.set(http.StatusUnprocessableEntity)
	a.finish(&protocol.Minute{Start: f.now, Samples: 6}, nil)
	if _, err := a.deliver(t.Context()); err != nil || a.queue.Len() != 0 {
		t.Errorf("%v, %d waiting", err, a.queue.Len())
	}
	// A refused agent keeps its data.
	f.set(http.StatusUnauthorized)
	a.finish(&protocol.Minute{Start: f.now, Samples: 6}, nil)
	if _, err := a.deliver(t.Context()); err == nil || a.queue.Len() != 1 {
		t.Errorf("%v, %d waiting", err, a.queue.Len())
	}
}

func TestSuspendIsAnnouncedAndNothingFollows(t *testing.T) {
	f, client := newFakeServer(t)
	a := newTestAgent(t, client, func() time.Time { return f.now })
	a.heartbeat(t.Context(), collector.Reading{})
	a.onPower(t.Context(), Suspend)
	a.heartbeat(t.Context(), collector.Reading{}) // a reading taken just before
	if n := len(f.messages); n != 2 || f.messages[1] != protocol.PathGoodbye {
		t.Fatalf("got %v", f.messages)
	}
	a.onPower(t.Context(), Resume)
	a.heartbeat(t.Context(), collector.Reading{})
	if len(f.messages) != 3 {
		t.Errorf("got %v", f.messages)
	}
	select {
	case <-a.inventory:
	default:
		t.Error("the inventory must be done again after a wake-up")
	}
}

func TestRefusedAgentSlowsDown(t *testing.T) {
	f, client := newFakeServer(t)
	a := newTestAgent(t, client, func() time.Time { return f.now })
	f.set(http.StatusUnauthorized)
	a.heartbeat(t.Context(), collector.Reading{})
	f.set(0)
	a.heartbeat(t.Context(), collector.Reading{})
	if len(f.messages) != 0 {
		t.Error("a refused agent must wait before trying again")
	}
}

type idleSource struct{}

func (idleSource) Read(bool) collector.Reading                      { return collector.Reading{} }
func (idleSource) Volumes() []protocol.Volume                       { return nil }
func (idleSource) Components() []protocol.Component                 { return nil }
func (idleSource) DiskHealth(context.Context) []protocol.DiskHealth { return nil }

func TestStopSaysGoodbyeButAPowerCutDoesNot(t *testing.T) {
	for reason, want := range map[string]int{protocol.GoodbyeStop: 1, "": 0} {
		f, client := newFakeServer(t)
		a := newTestAgent(t, client, func() time.Time { return f.now })
		a.source = idleSource{}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		a.Run(ctx, nil, func() string { return reason })
		if len(f.messages) != want {
			t.Errorf("reason %q: got %v", reason, f.messages)
		}
	}
}

func pemOf(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
