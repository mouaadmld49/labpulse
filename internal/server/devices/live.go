package devices

import (
	"context"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// watchPeriod is how often states are computed again. With 30 s of allowed
// silence, a computer that disappears is shown in less than 45 s.
const watchPeriod = 2 * time.Second

// Update is what changed since the previous one.
type Update struct {
	Devices []Device
	// Structure is true when rooms, codes or seats changed: read everything again.
	Structure bool
	// Alerts is true when an alert or an incident was opened, closed or seen.
	Alerts bool
	// Tickets is true when a ticket changed.
	Tickets bool
	// Exams is true when an exam or a check changed.
	Exams bool
}

// AnnounceExams tells the browsers to read the exams again.
func (s *Service) AnnounceExams() { s.live.publish(Update{Exams: true}) }

// AnnounceTickets tells the browsers to read the tickets again.
func (s *Service) AnnounceTickets() { s.live.publish(Update{Tickets: true}) }

// AnnounceAlerts tells the browsers to read the alerts again.
func (s *Service) AnnounceAlerts() { s.live.publish(Update{Alerts: true}) }

type hub struct {
	mu          sync.Mutex
	subscribers map[chan Update]bool
	closed      bool
}

func newHub() *hub { return &hub{subscribers: map[chan Update]bool{}} }

// Subscribe returns a channel of updates, closed when the reader is too slow or
// when the server stops. The reader must then start again from a full read.
func (s *Service) Subscribe() (updates <-chan Update, cancel func()) {
	h := s.live
	c := make(chan Update, 8)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(c)
		return c, func() {}
	}
	h.subscribers[c] = true
	return c, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.remove(c)
	}
}

func (h *hub) remove(c chan Update) {
	if h.subscribers[c] {
		delete(h.subscribers, c)
		close(c)
	}
}

func (h *hub) publish(u Update) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subscribers {
		select {
		case c <- u:
		default:
			h.remove(c)
		}
	}
}

// CloseStreams ends every live connection, so that the HTTP server can stop.
func (s *Service) CloseStreams() {
	h := s.live
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.subscribers {
		h.remove(c)
	}
}

// Watch compares the situation with the previous one until ctx ends.
func (s *Service) Watch(ctx context.Context) {
	w := &watcher{}
	ticker := time.NewTicker(watchPeriod)
	defer ticker.Stop()
	for {
		if update, err := s.observe(ctx, w); err != nil {
			if ctx.Err() == nil {
				slog.Error("live states", "error", err)
			}
		} else if update.Structure || len(update.Devices) > 0 {
			s.live.publish(update)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type watcher struct {
	ready   bool
	rooms   []Room
	devices map[uuid.UUID]Device
}

func (s *Service) observe(ctx context.Context, w *watcher) (Update, error) {
	rooms, err := s.repo.rooms(ctx)
	if err != nil {
		return Update{}, err
	}
	devices, err := s.List(ctx)
	if err != nil {
		return Update{}, err
	}
	return w.compare(rooms, devices), nil
}

// compare returns the differences and remembers the new situation.
func (w *watcher) compare(rooms []Room, devices []Device) Update {
	first := !w.ready
	u := Update{Structure: !slices.EqualFunc(rooms, w.rooms, samePlan) || len(devices) != len(w.devices)}
	next := make(map[uuid.UUID]Device, len(devices))
	for _, d := range devices {
		next[d.ID] = d
		old, known := w.devices[d.ID]
		if !known || old.Code != d.Code || !equal(old.Room, d.Room) || !equal(old.Seat, d.Seat) {
			u.Structure = true
		}
		if !known || old.State != d.State || !same(old.CPU, d.CPU) || !same(old.RAM, d.RAM) || !same(old.Temperature, d.Temperature) {
			u.Devices = append(u.Devices, d)
		}
	}
	w.ready, w.rooms, w.devices = true, rooms, next
	if first {
		return Update{}
	}
	return u
}

// samePlan ignores the opening hours, which are not displayed on the map.
func samePlan(a, b Room) bool {
	a.Hours, b.Hours = OpeningHours{}, OpeningHours{}
	return a == b
}

func equal[T comparable](a, b *T) bool { return a == b || (a != nil && b != nil && *a == *b) }

// same ignores changes too small to be displayed.
func same(a, b *float32) bool {
	return a == b || (a != nil && b != nil && math.Round(float64(*a)) == math.Round(float64(*b)))
}
