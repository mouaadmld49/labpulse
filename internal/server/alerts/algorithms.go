package alerts

import (
	"math"
	"slices"
	"time"
)

// decision is what an algorithm asks for, given what is measured now.
type decision int

const (
	keep decision = iota
	open
	closeIt
)

// sample is one measured minute.
type sample struct {
	minute time.Time
	value  float64
}

const (
	// freshness is the age after which measures say nothing about the present.
	freshness = 3 * time.Minute
	// coverage is the part of a period that must have been measured.
	coverage = 0.8
)

// sustained tells whether test was true during the whole period before the
// latest sample. samples must be in order of time.
func sustained(samples []sample, now time.Time, period time.Duration, test func(float64) bool) bool {
	if len(samples) == 0 {
		return false
	}
	latest := samples[len(samples)-1].minute
	if now.Sub(latest) > freshness {
		return false
	}
	n, start := 0, latest
	for i := len(samples) - 1; i >= 0 && test(samples[i].value); i-- {
		if start = samples[i].minute; latest.Sub(start) < period {
			n++
		}
	}
	// A computer that has just started may be measured all the time, and still
	// not for long enough.
	return latest.Sub(start)+time.Minute >= period && float64(n) >= coverage*period.Minutes()
}

// latestFresh returns the newest value, if it is recent enough.
func latestFresh(samples []sample, now time.Time) (float64, bool) {
	if len(samples) == 0 || now.Sub(samples[len(samples)-1].minute) > freshness {
		return 0, false
	}
	return samples[len(samples)-1].value, true
}

// threshold is 7.3: opens after a minimum time above openAt, closes only below
// closeAt. Without recent measures, nothing changes.
func threshold(isOpen bool, samples []sample, now time.Time, openAt, closeAt float64, period time.Duration) decision {
	if !isOpen {
		if sustained(samples, now, period, func(v float64) bool { return v >= openAt }) {
			return open
		}
		return keep
	}
	if v, ok := latestFresh(samples, now); ok && v < closeAt {
		return closeIt
	}
	return keep
}

// median of the values, which it may reorder. NaN when there are none.
func median(values []float64) float64 {
	n := len(values)
	if n == 0 {
		return math.NaN()
	}
	slices.Sort(values)
	if n%2 == 1 {
		return values[n/2]
	}
	return (values[n/2-1] + values[n/2]) / 2
}

// habit is the usual temperature of one computer.
type habit struct{ median, mad float64 }

const (
	// minMAD avoids alerts for a computer whose temperature hardly ever moves,
	// and the division by zero when it never does (decision D4).
	minMAD = 2.0
	openZ  = 3.5
	closeZ = 2.5
	// A habit needs hours measured over at least a week.
	habitAge   = 7 * 24 * time.Hour
	habitHours = 24
)

// learn computes the habit from hourly averages, or returns false when there is
// not enough history.
func learn(hours []sample, now time.Time) (habit, bool) {
	if len(hours) < habitHours || now.Sub(hours[0].minute) < habitAge {
		return habit{}, false
	}
	values := make([]float64, len(hours))
	for i, h := range hours {
		values[i] = h.value
	}
	m := median(values)
	for i, h := range hours {
		values[i] = math.Abs(h.value - m)
	}
	return habit{m, max(median(values), minMAD)}, true
}

// z is the robust distance from the habit.
func (h habit) z(value float64) float64 { return 0.6745 * (value - h.median) / h.mad }

// abnormal is 7.4: unusual for this computer, and hot in absolute terms.
func abnormal(isOpen bool, samples []sample, now time.Time, h habit, floor, closeAt float64, period time.Duration) decision {
	if !isOpen {
		if sustained(samples, now, period, func(v float64) bool { return v > floor && h.z(v) > openZ }) {
			return open
		}
		return keep
	}
	if v, ok := latestFresh(samples, now); ok && (v < closeAt || h.z(v) < closeZ) {
		return closeIt
	}
	return keep
}

// dayValue is the use of a volume at the end of a day.
type dayValue struct {
	day     time.Time
	percent float64
}

const (
	forecastWindow = 30 * 24 * time.Hour
	forecastDays   = 10
)

// daysUntilFull is 7.5: the Theil-Sen slope, median of the slopes between every
// two days, resists isolated values. It returns +Inf when the volume is not
// filling, and false when there is not enough history.
func daysUntilFull(days []dayValue, now time.Time) (float64, bool) {
	days = slices.DeleteFunc(slices.Clone(days), func(d dayValue) bool { return now.Sub(d.day) > forecastWindow })
	if len(days) < forecastDays {
		return 0, false
	}
	var slopes []float64
	for i, a := range days {
		for _, b := range days[i+1:] {
			if gap := b.day.Sub(a.day).Hours() / 24; gap > 0 {
				slopes = append(slopes, (b.percent-a.percent)/gap)
			}
		}
	}
	slope := median(slopes)
	if math.IsNaN(slope) || slope <= 0 {
		return math.Inf(1), true
	}
	latest := days[0]
	for _, d := range days {
		if d.day.After(latest.day) {
			latest = d
		}
	}
	return max(0, (100-latest.percent)/slope), true
}

// forecast opens below openDays and closes above closeDays.
func forecast(isOpen bool, days, openDays, closeDays float64) decision {
	switch {
	case !isOpen && days < openDays:
		return open
	case isOpen && days > closeDays:
		return closeIt
	default:
		return keep
	}
}

const (
	groupWindow  = 2 * time.Minute
	groupMinimum = 5
	groupShare   = 0.6
	// recovery is the time left to the last computers after a power cut.
	recovery = 5 * time.Minute
)

// roomOutage is 7.7. lost holds the moment when each missing computer went
// silent, and online counts those still there. It returns the positions of the
// computers lost together, or nil. The share is computed on the computers that
// were on at the start of the window.
func roomOutage(lost []time.Time, online int) []int {
	order := make([]int, len(lost))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return lost[a].Compare(lost[b]) })
	var best []int
	for i := range order {
		start := lost[order[i]]
		var group []int
		for _, k := range order[i:] {
			if lost[k].Sub(start) <= groupWindow {
				group = append(group, k)
			}
		}
		present := online + len(order) - i // on at start: still on, or lost from then on
		if len(group) >= groupMinimum && float64(len(group)) >= groupShare*float64(present) && len(group) > len(best) {
			best = group
		}
	}
	return best
}

// outageOver decides the end of an incident from its members still missing.
func outageOver(missing, members int, recoveringSince *time.Time, now time.Time) (over, recovering bool) {
	if missing == 0 {
		return true, true
	}
	recovering = float64(missing) < groupShare*float64(members)
	return recovering && recoveringSince != nil && now.Sub(*recoveringSince) >= recovery, recovering
}

// Reason explains a part of the health score.
type Reason struct {
	Rule   Rule // empty for a reason that is not an alert
	Points int
}

// ReasonAge is the reason for an old computer.
const ReasonAge Rule = "age"

// ReasonRepairs is the reason for repeated breakdowns.
const ReasonRepairs Rule = "repairs"

const (
	oldAge      = 6
	manyRepairs = 3
)

// Score is 7.8. A failing disk counts 50 and not also as a critical alert.
// repairs counts the breakdowns confirmed in the last 90 days.
func Score(openRules []Rule, purchaseYear *int, repairs int, now time.Time) (int, []Reason) {
	score, reasons := 100, []Reason{}
	lose := func(rule Rule, points int) {
		score -= points
		reasons = append(reasons, Reason{rule, points})
	}
	for _, r := range openRules {
		switch {
		case r == SmartFailing:
			lose(r, 50)
		case r.severity() == Critical:
			lose(r, 30)
		default:
			lose(r, 15)
		}
	}
	if repairs >= manyRepairs {
		lose(ReasonRepairs, 15)
	}
	if purchaseYear != nil && now.Year()-*purchaseYear > oldAge {
		lose(ReasonAge, 10)
	}
	return max(score, 0), reasons
}
