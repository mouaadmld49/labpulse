package buffer

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"labpulse/internal/protocol"
)

func minute(i int) protocol.Minute {
	return protocol.Minute{Start: time.Unix(int64(i)*60, 0).UTC(), Samples: 1}
}

func TestQueueSurvivesRestartAndPowerCut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue")
	q, err := Open(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := q.Push(minute(i)); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"start":"2027-01-`) // half a line
	_ = f.Close()
	q, err = Open(path, 10)
	if err != nil || q.Len() != 3 {
		t.Fatalf("len %d, %v", q.Len(), err)
	}
	if err := q.Push(minute(3)); err != nil {
		t.Fatal(err)
	}
	if q, _ = Open(path, 10); q.Len() != 4 {
		t.Errorf("a minute written after a broken line is lost: %d", q.Len())
	}
}

// Whatever happens, the queue holds the newest unconfirmed minutes, in order,
// and never more than its capacity, before and after a restart.
func TestQueueProperties(t *testing.T) {
	for seed := range uint64(30) {
		r := rand.New(rand.NewPCG(seed, 1))
		path := filepath.Join(t.TempDir(), "queue")
		capacity := 1 + r.IntN(8)
		q, err := Open(path, capacity)
		if err != nil {
			t.Fatal(err)
		}
		var model []protocol.Minute
		next := 0
		for range 300 {
			switch op := r.IntN(10); {
			case op < 6:
				err = q.Push(minute(next))
				model = append(model, minute(next))
				model = model[max(0, len(model)-capacity):]
				next++
			case op < 9:
				sent := q.Peek(1 + r.IntN(4))
				// The queue may overflow while the request is in progress.
				for range r.IntN(3) {
					_ = q.Push(minute(next))
					model = append(model, minute(next))
					model = model[max(0, len(model)-capacity):]
					next++
				}
				err = q.Confirm(sent)
				for _, m := range sent {
					if len(model) > 0 && model[0].Start.Equal(m.Start) {
						model = model[1:]
					}
				}
			default:
				before := q.Peek(capacity)
				q, err = Open(path, capacity)
				if err == nil && len(before) > 0 {
					after := q.Peek(capacity)
					if !after[len(after)-1].Start.Equal(before[len(before)-1].Start) || len(after) < len(before) {
						t.Fatalf("seed %d: restart lost data", seed)
					}
					// A restart may bring back confirmed minutes: allowed.
					model = after
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			got := q.Peek(capacity + 1)
			if len(got) != len(model) || len(got) > capacity {
				t.Fatalf("seed %d: got %d minutes, want %d", seed, len(got), len(model))
			}
			for i := range got {
				if !got[i].Start.Equal(model[i].Start) {
					t.Fatalf("seed %d: wrong order", seed)
				}
			}
		}
	}
}
