// Package ingest stores the measures sent by the agents and summarises them.
package ingest

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"labpulse/internal/protocol"
)

const (
	// maxAge covers the 24 hours an agent can hold back, with a margin.
	maxAge = 48 * time.Hour
	// maxAhead tolerates the granularity of clock correction.
	maxAhead = 2 * time.Minute
	// minuteDays and hourMonths are the retention periods.
	minuteDays = 7
	hourMonths = 13
	// settle leaves time for the last minutes of an hour to arrive.
	settle = 2 * time.Minute
)

// acceptable tells whether a minute can be stored. Volumes and disks that make
// no sense are removed by cleaned, without losing the rest of the minute.
func acceptable(m protocol.Minute, now time.Time) bool {
	return m.Start.Equal(m.Start.Truncate(time.Minute)) &&
		!m.Start.After(now.Add(maxAhead)) && m.Start.After(now.Add(-maxAge)) &&
		m.Samples >= 1 && m.Samples <= 60 &&
		m.CPU.Valid(0, 100) && m.RAM.Valid(0, 100) && m.Temperature.Valid(-40, 150)
}

func cleaned(m protocol.Minute) protocol.Minute {
	var volumes []protocol.Volume
	for _, v := range m.Volumes {
		if validName(v.Name, 32) && v.TotalBytes > 0 && v.UsedBytes >= 0 && v.UsedBytes <= v.TotalBytes && len(volumes) < 30 {
			volumes = append(volumes, v)
		}
	}
	var disks []protocol.DiskHealth
	for _, d := range m.Disks {
		if validName(d.Fingerprint, 64) && validName(d.Model, 200) && len(disks) < 30 {
			disks = append(disks, d)
		}
	}
	m.Volumes, m.Disks = volumes, disks
	return m
}

func validName(s string, maxRunes int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxRunes && !strings.ContainsRune(s, 0)
}

// partition is one time slice of a table.
type partition struct {
	table    string
	from, to time.Time
}

func (p partition) name() string {
	if p.table == "metrics_hour" {
		return p.table + p.from.Format("_2006_01")
	}
	return p.table + p.from.Format("_2006_01_02")
}

// wantedPartitions covers every moment that acceptable lets in, and a few days
// ahead in case maintenance is late.
func wantedPartitions(now time.Time) []partition {
	var out []partition
	today := now.UTC().Truncate(24 * time.Hour)
	for d := -3; d <= 3; d++ {
		from := today.AddDate(0, 0, d)
		for _, table := range []string{"metrics_minute", "volume_metrics"} {
			out = append(out, partition{table, from, from.AddDate(0, 0, 1)})
		}
	}
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	for m := -1; m <= 1; m++ {
		from := month.AddDate(0, m, 0)
		out = append(out, partition{"metrics_hour", from, from.AddDate(0, 1, 0)})
	}
	return out
}

// expired tells whether a partition holds only data past its retention period.
func expired(name string, now time.Time) bool {
	for table, rule := range map[string]struct {
		layout string
		limit  time.Time
		size   func(time.Time) time.Time
	}{
		"metrics_minute": {"_2006_01_02", now.AddDate(0, 0, -minuteDays), func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }},
		"volume_metrics": {"_2006_01_02", now.AddDate(0, 0, -minuteDays), func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }},
		"metrics_hour":   {"_2006_01", now.AddDate(0, -hourMonths, 0), func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }},
	} {
		if from, err := time.Parse(table+rule.layout, name); err == nil {
			return !rule.size(from).After(rule.limit)
		}
	}
	return false
}

func (p partition) createSQL() string {
	const layout = "2006-01-02 15:04:05+00"
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')`,
		p.name(), p.table, p.from.Format(layout), p.to.Format(layout))
}

func realStat(s *protocol.Stat) (low, avg, high *float32) {
	if s == nil {
		return nil, nil, nil
	}
	f := func(v float64) *float32 { r := float32(math.Round(v*100) / 100); return &r }
	return f(s.Min), f(s.Avg), f(s.Max)
}
