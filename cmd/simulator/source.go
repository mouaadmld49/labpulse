package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"time"

	"labpulse/internal/agent/collector"
	"labpulse/internal/protocol"
)

// fakeSource invents plausible measures: slow random walks.
type fakeSource struct {
	r              *rand.Rand
	cpu, ram, disk float64
	number         uint64
	hasSensor      bool
	// heating and filling are degrees and percent added per minute.
	heating, filling float64
	heat             float64
	smartFails       bool
	fullRAM, newDisk bool
	last             time.Time
	lastVolumes      time.Time
}

func newFakeSource(n uint64) *fakeSource {
	r := rand.New(rand.NewPCG(n, 42)) //nolint:gosec // invented data.
	// One computer in five has no temperature sensor.
	return &fakeSource{r: r, number: n, cpu: 5 + 20*r.Float64(), ram: 30 + 30*r.Float64(), disk: 30 + 40*r.Float64(), hasSensor: n%5 != 4}
}

func applyScenario(c *computer, name string) error {
	first := c.room == 1 && c.index == 1
	is := func(s string) bool { return name == s || name == "all" }
	switch name {
	case "normal", "overheat", "memory", "disk-full", "smart-failure", "hardware-change", "room-outage", "wrong-clock", "all":
	default:
		return fmt.Errorf("unknown scenario %q: %s", name, scenarios)
	}
	if first && is("overheat") {
		c.fake.hasSensor, c.fake.heating = true, 15
	}
	if first && is("disk-full") {
		c.fake.disk, c.fake.filling = 93, 1
	}
	if first && is("smart-failure") {
		c.fake.smartFails = true
	}
	if is("memory") && c.room == 1 && c.index == 2 {
		c.fake.fullRAM = true
	}
	// Only a change for a computer that already ran with another scenario: the
	// first inventory of a computer is considered normal.
	if is("hardware-change") && c.room == 1 && c.index == 3 {
		c.fake.newDisk = true
	}
	if is("wrong-clock") && c.index == 1 {
		switch c.room {
		case 2: // dead battery
			c.now = shifted(-3 * 365 * 24 * time.Hour)
		case 3: // former Moroccan time
			c.now = shifted(time.Hour)
		}
	}
	return nil
}

func shifted(d time.Duration) func() time.Time {
	return func() time.Time { return time.Now().Add(d) }
}

func (f *fakeSource) walk(v, step, low, high float64) float64 {
	return min(max(v+step*(f.r.Float64()*2-1), low), high)
}

func (f *fakeSource) Read(temperature bool) collector.Reading {
	now := time.Now()
	if !f.last.IsZero() {
		f.heat = min(f.heat+f.heating*now.Sub(f.last).Minutes(), 60)
	}
	f.last = now
	f.cpu, f.ram = f.walk(f.cpu, 8, 1, 100), f.walk(f.ram, 2, 20, 90)
	cpu, ram := f.cpu, f.ram
	if f.fullRAM {
		ram = 97 + f.r.Float64()
	}
	r := collector.Reading{CPU: &cpu, RAM: &ram}
	if temperature && f.hasSensor {
		t := 40 + f.cpu*0.25 + f.heat + f.r.Float64()
		r.Temperature = &t
	}
	return r
}

func (f *fakeSource) Volumes() []protocol.Volume {
	now := time.Now()
	if !f.lastVolumes.IsZero() {
		f.disk = min(f.disk+f.filling*now.Sub(f.lastVolumes).Minutes(), 99.5)
	}
	f.lastVolumes = now
	const total = 480_000_000_000
	return []protocol.Volume{{Name: "C:", TotalBytes: total, UsedBytes: int64(total * f.disk / 100)}}
}

func (f *fakeSource) part(kind, model string, bytes int64) protocol.Component {
	sum := sha256.Sum256(fmt.Appendf(nil, "simulator|%d|%s|%s", f.number, kind, model))
	return protocol.Component{Kind: kind, Model: model, Bytes: bytes, Fingerprint: hex.EncodeToString(sum[:])}
}

func (f *fakeSource) Components() []protocol.Component {
	disk := "Simulated SSD"
	if f.newDisk {
		disk = "Another simulated SSD"
	}
	return []protocol.Component{
		f.part("board", "Simulated board", 0), f.part("cpu", "Simulated processor", 0),
		f.part("memory", "Simulated memory", 8<<30), f.part("disk", disk, 480_000_000_000),
	}
}

func (f *fakeSource) DiskHealth(context.Context) []protocol.DiskHealth {
	d := f.part("disk", "Simulated SSD", 0)
	return []protocol.DiskHealth{{Fingerprint: d.Fingerprint, Model: d.Model, Passed: !f.smartFails}}
}
