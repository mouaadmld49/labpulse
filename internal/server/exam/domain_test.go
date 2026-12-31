package exam

import (
	"slices"
	"testing"
	"time"
)

func TestReady(t *testing.T) {
	v := func(f float64) *float64 { return &f }
	good := Computer{On: true, RAM: v(60), Disk: v(70), RAMLimit: 95, DiskLimit: 95}
	with := func(change func(*Computer)) Computer { c := good; change(&c); return c }
	tests := []struct {
		name string
		c    Computer
		want []Problem
	}{
		{"everything is fine", good, nil},
		{"nothing measured yet", with(func(c *Computer) { c.RAM, c.Disk = nil, nil }), nil},
		{"switched off", with(func(c *Computer) { c.On = false }), []Problem{Off}},
		{"missing", with(func(c *Computer) { c.On, c.Missing = false, true }), []Problem{Unreachable}},
		{"being repaired", with(func(c *Computer) { c.Maintenance = true }), []Problem{Maintenance}},
		{"exactly the limit", with(func(c *Computer) { c.Disk, c.RAM = v(95), v(95) }), []Problem{DiskFull, RAMHigh}},
		{"off: its last RAM says nothing", with(func(c *Computer) { c.On, c.RAM = false, v(99) }), []Problem{Off}},
		{"critical alert and ticket", with(func(c *Computer) { c.CriticalAlert, c.UrgentTicket = true, true }), []Problem{Critical, OpenTicket}},
	}
	for _, tt := range tests {
		if got := tt.c.problems(); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
	results, ready := evaluate([]Computer{good, tests[2].c, good})
	if ready != 2 || len(results) != 3 {
		t.Errorf("%d ready of %d", ready, len(results))
	}
}

func TestNear(t *testing.T) {
	now := time.Date(2027, 6, 1, 8, 0, 0, 0, time.UTC)
	at := func(start, length time.Duration) Session {
		return Session{StartsAt: now.Add(start), EndsAt: now.Add(start + length)}
	}
	for name, tt := range map[string]struct {
		s    Session
		want bool
	}{
		"in 48 hours":    {at(48*time.Hour, time.Hour), true},
		"a second later": {at(48*time.Hour+time.Second, time.Hour), false},
		"in progress":    {at(-time.Hour, 2*time.Hour), true},
		"over":           {at(-2*time.Hour, time.Hour), false},
		"just ended":     {at(-time.Hour, time.Hour), false},
	} {
		if got := tt.s.near(now); got != tt.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
