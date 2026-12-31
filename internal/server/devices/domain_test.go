package devices

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConnection(t *testing.T) {
	now := time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	longAgo := now.Add(-time.Hour)
	tests := []struct {
		name                  string
		started, lastListened time.Time
		seen                  *time.Time
		goodbye               bool
		want                  State
	}{
		{"never seen", longAgo, longAgo, nil, false, StateUnreachable},
		{"just seen", longAgo, longAgo, ago(5 * time.Second), false, StateOnline},
		{"almost 30 s", longAgo, longAgo, ago(30*time.Second - 1), false, StateOnline},
		{"30 s of silence", longAgo, longAgo, ago(30 * time.Second), false, StateUnreachable},
		{"said goodbye", longAgo, longAgo, ago(time.Second), true, StateOff},
		{"said goodbye yesterday", longAgo, longAgo, ago(24 * time.Hour), true, StateOff},
		// The server was stopped for an hour and started a minute ago.
		{"was on before the stop", now.Add(-time.Minute), now.Add(-time.Hour), ago(time.Hour + 5*time.Second), false, StateOnline},
		{"was already missing", now.Add(-time.Minute), now.Add(-time.Hour), ago(2 * time.Hour), false, StateUnreachable},
		{"did not come back", now.Add(-2 * time.Minute), now.Add(-time.Hour), ago(time.Hour + 5*time.Second), false, StateUnreachable},
		{"came back, then vanished", now.Add(-time.Minute), now.Add(-time.Hour), ago(40 * time.Second), false, StateUnreachable},
	}
	for _, tt := range tests {
		if got := connection(now, tt.started, tt.lastListened, tt.seen, tt.goodbye); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
	if shown(StateUnreachable, true, true) != StateMaintenance || shown(StateUnreachable, false, true) != StateUnreachable ||
		shown(StateOff, false, true) != StateAlert || shown(StateOff, false, false) != StateOff {
		t.Error("order of priority")
	}
}

func TestFreeSeat(t *testing.T) {
	taken := map[Seat]bool{}
	for _, want := range []Seat{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		got := freeSeat(2, 2, taken)
		if got == nil || *got != want {
			t.Fatalf("got %v, want %v", got, want)
		}
		taken[*got] = true
	}
	if freeSeat(2, 2, taken) != nil {
		t.Error("the room is full")
	}
}

func TestCompare(t *testing.T) {
	v := func(f float32) *float32 { return &f }
	room := Room{ID: uuid.New(), Code: "S1", Columns: 2, Rows: 2}
	a := Device{ID: uuid.New(), Code: "S1-PC1", State: StateOnline, CPU: v(10.1), Room: &room.ID, Seat: &Seat{0, 0}}
	b := Device{ID: uuid.New(), State: StateOff}
	w := &watcher{}
	step := func(name string, structure bool, changed int, rooms []Room, devices ...Device) {
		t.Helper()
		u := w.compare(rooms, devices)
		if u.Structure != structure || len(u.Devices) != changed {
			t.Errorf("%s: structure %v, %d devices", name, u.Structure, len(u.Devices))
		}
	}
	rooms := []Room{room}
	step("first look is not a change", false, 0, rooms, a, b)
	a.CPU = v(10.4)
	step("too small to be seen", false, 0, rooms, a, b)
	a.CPU = v(12)
	step("reading", false, 1, rooms, a, b)
	a.State = StateUnreachable
	step("state", false, 1, rooms, a, b)
	a.Seat = &Seat{1, 0}
	step("seat", true, 0, rooms, a, b)
	step("removed", true, 0, rooms, a)
	step("added", true, 1, rooms, a, b)
	room.Name = "x"
	step("room", true, 0, []Room{room}, a, b)
}

func TestSlowReaderIsDisconnected(t *testing.T) {
	s := &Service{live: newHub()}
	slow, cancel := s.Subscribe()
	defer cancel()
	for range 20 {
		s.live.publish(Update{Structure: true})
	}
	n := 0
	for range slow {
		n++
	}
	if n != 8 {
		t.Errorf("%d updates before the end", n)
	}
	s.CloseStreams()
	if c, _ := s.Subscribe(); c != nil {
		if _, open := <-c; open {
			t.Error("a stopping server accepts no reader")
		}
	}
}
