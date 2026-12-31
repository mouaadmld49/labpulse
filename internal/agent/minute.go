package agent

import (
	"math"
	"time"

	"labpulse/internal/agent/collector"
	"labpulse/internal/protocol"
)

// summary builds the min, average and max of the values seen in a minute.
type summary struct {
	low, high, sum float64
	n              int
}

func (s *summary) add(v *float64) {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return
	}
	if s.n == 0 {
		s.low, s.high = *v, *v
	}
	s.low, s.high = min(s.low, *v), max(s.high, *v)
	s.sum += *v
	s.n++
}

func (s *summary) stat() *protocol.Stat {
	if s.n == 0 {
		return nil
	}
	// The clamp removes the rounding error of the sum.
	return &protocol.Stat{Min: s.low, Avg: min(max(s.sum/float64(s.n), s.low), s.high), Max: s.high}
}

// aggregator groups readings by minute of the local clock.
type aggregator struct {
	start          time.Time
	samples        int
	cpu, ram, temp summary
}

// add returns the previous minute when now belongs to another one. Going back in
// time also closes the minute: the clock was corrected.
func (a *aggregator) add(now time.Time, r collector.Reading) *protocol.Minute {
	var closed *protocol.Minute
	if start := now.UTC().Round(0).Truncate(time.Minute); !start.Equal(a.start) {
		closed = a.close()
		a.start = start
	}
	a.samples++
	a.cpu.add(r.CPU)
	a.ram.add(r.RAM)
	a.temp.add(r.Temperature)
	return closed
}

// close returns the minute in progress, or nil when it is empty.
func (a *aggregator) close() *protocol.Minute {
	if a.samples == 0 {
		return nil
	}
	m := &protocol.Minute{
		Start: a.start, Samples: min(a.samples, 60),
		CPU: a.cpu.stat(), RAM: a.ram.stat(), Temperature: a.temp.stat(),
	}
	*a = aggregator{}
	return m
}

// serverClock estimates the server's time from its answers.
type serverClock struct {
	offset time.Duration // server minus local
	known  bool
}

// update uses one exchange. Small variations come from the network and are
// ignored: a stable offset gives each minute a single, distinct name.
func (c *serverClock) update(server, sent, received time.Time) {
	middle := sent.Add(received.Sub(sent) / 2)
	offset := server.Sub(middle.Round(0))
	if !c.known || (offset-c.offset).Abs() > 2*time.Second {
		c.offset, c.known = offset, true
	}
}

// name gives the server's minute for a minute of the local clock.
func (c *serverClock) name(local time.Time) time.Time {
	return local.Add(c.offset).Round(time.Minute).UTC()
}
