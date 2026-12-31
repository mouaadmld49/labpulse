package server

import (
	"context"
	"slices"
	"strings"
	"time"

	"labpulse/internal/server/ingest"
)

// Trial sums up the last days, to judge a real installation: see docs/ESSAI.md.
type Trial struct {
	Computers []TrialComputer
	Silences  []Silence
	// Unreachable counts the alerts about a missing computer; Short are those that
	// ended within 10 minutes, probably a power button or a cable.
	Unreachable, Short int
}

// TrialComputer is one line of the table.
type TrialComputer struct {
	Label          string
	Received, Late int
	// Waiting counts the minutes that a computer in contact has not delivered yet.
	// After a cut, an agent may wait up to 5 minutes between two attempts.
	Waiting int
}

// Silence is a time without measures. Computers silent from the same moment are
// together: it is then a power cut, the network or LabPulse itself.
type Silence struct {
	ingest.Gap
	Labels []string
}

// longSilence hides the nights: the computers are switched off.
const longSilence = 6 * time.Hour

const shortAbsence = 10 * time.Minute

// Trial reads the last days, at most the seven that are kept minute by minute.
func (a *App) Trial(ctx context.Context, since, until time.Time) (Trial, error) {
	var t Trial
	list, err := a.Devices.List(ctx)
	if err != nil {
		return t, err
	}
	continuity, err := a.Ingest.Continuity(ctx, since)
	if err != nil {
		return t, err
	}
	for _, d := range list {
		label := d.Code
		if label == "" {
			label = d.ShortCode
		}
		c := continuity[d.ID]
		line := TrialComputer{Label: label, Received: c.Received, Late: c.Late}
		if d.LastSeenAt != nil && !c.Last.IsZero() {
			// The current minute and the one being sent are normal.
			line.Waiting = max(0, int(d.LastSeenAt.Sub(c.Last)/time.Minute)-2)
		}
		t.Computers = append(t.Computers, line)
		for _, g := range c.Gaps {
			if g.To.Sub(g.From) < longSilence {
				t.Silences = append(t.Silences, Silence{g, []string{label}})
			}
		}
	}
	slices.SortFunc(t.Computers, func(x, y TrialComputer) int { return strings.Compare(x.Label, y.Label) })
	t.Silences = together(t.Silences)
	opened, err := a.Alerts.During(ctx, since, until)
	for _, x := range opened {
		if x.Rule != "unreachable" {
			continue
		}
		t.Unreachable++
		if x.ResolvedAt != nil && x.ResolvedAt.Sub(x.OpenedAt) < shortAbsence {
			t.Short++
		}
	}
	return t, err
}

// together merges the silences that start and end at the same time, give or take
// two minutes.
func together(silences []Silence) []Silence {
	slices.SortStableFunc(silences, func(x, y Silence) int { return x.From.Compare(y.From) })
	var out []Silence
next:
	for _, s := range silences {
		for i := len(out) - 1; i >= 0 && s.From.Sub(out[i].From) <= 2*time.Minute; i-- {
			if s.To.Sub(out[i].To).Abs() <= 2*time.Minute {
				out[i].Labels = append(out[i].Labels, s.Labels...)
				continue next
			}
		}
		out = append(out, s)
	}
	return out
}
