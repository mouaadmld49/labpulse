package server_test

import (
	"slices"
	"testing"
	"time"

	"labpulse/internal/protocol"
)

func TestTrial(t *testing.T) {
	s := newSchool(t, 3)
	start := s.clock.Now().Truncate(time.Minute)
	send := func(pc, from, to int) { // minutes after start, to excluded
		for i := from; i < to; i++ {
			s.pcs[pc].send(protocol.Minute{Start: start.Add(time.Duration(i) * time.Minute), Samples: 6})
		}
	}
	// PC1 never stops. PC2 and PC3 lose power together, one minute apart. PC3 is
	// alone the second time, then off for a night.
	s.clock.Advance(20 * time.Minute)
	send(0, 0, 20)
	send(1, 0, 5)
	send(1, 10, 20)
	send(2, 0, 6)
	send(2, 10, 12)
	send(2, 15, 18)
	s.clock.Advance(10 * time.Hour)
	send(2, 610, 612)
	s.pcs[0].heartbeat() // back in contact, but its minutes have not followed

	got, err := s.app.Trial(t.Context(), start, s.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Computers) != 3 || got.Computers[0].Label != "S1-PC01" || got.Computers[0].Received != 20 || got.Computers[0].Late != 15 {
		t.Errorf("computers: %+v", got.Computers)
	}
	if w := []int{got.Computers[0].Waiting, got.Computers[1].Waiting, got.Computers[2].Waiting}; w[0] < 590 || w[1] != 0 || w[2] != 0 {
		t.Errorf("waiting: %v", w)
	}
	if len(got.Silences) != 2 {
		t.Fatalf("silences: %+v", got.Silences)
	}
	first, second := got.Silences[0], got.Silences[1]
	if !first.From.Equal(start.Add(5*time.Minute)) || !first.To.Equal(start.Add(10*time.Minute)) || !slices.Equal(first.Labels, []string{"S1-PC02", "S1-PC03"}) {
		t.Errorf("together: %+v", first)
	}
	if !second.From.Equal(start.Add(12*time.Minute)) || !slices.Equal(second.Labels, []string{"S1-PC03"}) {
		t.Errorf("alone: %+v", second)
	}
}

func TestTrialCountsAbsences(t *testing.T) {
	s := newSchool(t, 2)
	s.play(2, nil)
	s.play(6, nil, 0) // computer 0 disappears, then comes back
	s.play(2, nil)
	s.play(6, nil, 1) // computer 1 stays away
	got, err := s.app.Trial(t.Context(), s.clock.Now().Add(-time.Hour), s.clock.Now().Add(time.Second))
	if err != nil || got.Unreachable != 2 || got.Short != 1 {
		t.Errorf("got %d alerts, %d short, %v", got.Unreachable, got.Short, err)
	}
}
