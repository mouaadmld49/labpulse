package alerts

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

var now = time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)

// series ends one minute before now. NaN is a missing minute.
func series(values ...float64) []sample {
	var out []sample
	for i, v := range values {
		if !math.IsNaN(v) {
			out = append(out, sample{now.Add(-time.Duration(len(values)-i) * time.Minute), v})
		}
	}
	return out
}

func repeat(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestThreshold(t *testing.T) {
	gap := math.NaN()
	tests := []struct {
		name   string
		isOpen bool
		values []float64
		want   decision
	}{
		{"nothing measured", false, nil, keep},
		{"long enough", false, repeat(95, 10), open},
		{"exactly the threshold counts", false, append([]float64{10}, repeat(95, 10)...), open},
		{"one minute too short", false, append(repeat(50, 5), repeat(99, 9)...), keep},
		{"just started: nine minutes in all", false, repeat(99, 9), keep},
		{"one lower minute", false, append(append(repeat(99, 5), 94), repeat(99, 4)...), keep},
		{"two missing minutes are tolerated", false, append(append(repeat(99, 4), gap, gap), repeat(99, 4)...), open},
		{"three missing minutes are not", false, append(append(repeat(99, 4), gap, gap, gap), repeat(99, 3)...), keep},
		{"old measures say nothing", false, append(repeat(99, 10), gap, gap, gap), keep},
		{"stays open between the two thresholds", true, repeat(86, 10), keep},
		{"stays open at the lower threshold", true, []float64{85}, keep},
		{"closes below it", true, []float64{84.9}, closeIt},
		{"computer switched off: no news, no change", true, append(repeat(10, 3), gap, gap, gap), keep},
	}
	for _, tt := range tests {
		if got := threshold(tt.isOpen, series(tt.values...), now, 95, 85, 10*time.Minute); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Whatever the measures, an alert opens only after a sustained excess, closes
// only below the lower threshold, and so cannot blink.
func TestThresholdNeverBlinks(t *testing.T) {
	const openAt, closeAt, period = 95.0, 85.0, 10
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 7))
		var values []float64
		v, isOpen, openedAt := 80.0, false, -period
		for i := range 400 {
			v = min(max(v+(r.Float64()*2-0.9)*6, 0), 100)
			values = append(values, v)
			switch threshold(isOpen, series(values[max(0, i-20):]...), now, openAt, closeAt, period*time.Minute) {
			case open:
				if isOpen {
					t.Fatal("opened twice")
				}
				for _, x := range values[max(0, i-period+1):] {
					if x < openAt {
						t.Fatalf("seed %d: opened with a value of %.1f in the period", seed, x)
					}
				}
				if i-openedAt < period {
					t.Fatalf("seed %d: opened again after %d minutes", seed, i-openedAt)
				}
				isOpen, openedAt = true, i
			case closeIt:
				if !isOpen || v >= closeAt {
					t.Fatalf("seed %d: closed at %.1f", seed, v)
				}
				isOpen = false
			case keep:
				if isOpen && v < closeAt {
					t.Fatal("should have closed")
				}
			}
		}
	}
}

func hours(n int, value func(int) float64) []sample {
	var out []sample
	for i := range n {
		out = append(out, sample{now.Add(-time.Duration(n-i) * time.Hour), value(i)})
	}
	return out
}

func TestLearn(t *testing.T) {
	week := 7 * 24
	h, ok := learn(hours(week, func(i int) float64 { return 45 + float64(i%11) }), now)
	if !ok || h.median != 50 || h.mad != 3 {
		t.Errorf("got %+v, %v", h, ok)
	}
	if h, _ := learn(hours(week, func(int) float64 { return 50 }), now); h.mad != minMAD {
		t.Errorf("a constant temperature must not give a MAD of %v", h.mad)
	}
	// A few absurd values must not change the habit.
	spiked, _ := learn(hours(week, func(i int) float64 {
		if i%20 == 0 {
			return 120
		}
		return 45 + float64(i%11)
	}), now)
	if math.Abs(spiked.median-50) > 1 || math.Abs(spiked.mad-3) > 1 {
		t.Errorf("got %+v", spiked)
	}
	if _, ok := learn(hours(week-1, func(int) float64 { return 50 }), now); ok {
		t.Error("less than 7 days")
	}
	if _, ok := learn(hours(400, func(int) float64 { return 50 })[:10], now); ok {
		t.Error("ten hours in two weeks are not a habit")
	}
}

func TestAbnormal(t *testing.T) {
	cool, warm := habit{45, 3}, habit{72, 3} // z > 3.5 above 60.6 and 87.6
	run := func(isOpen bool, h habit, v ...float64) decision {
		return abnormal(isOpen, series(v...), now, h, 70, 65, 15*time.Minute)
	}
	if run(false, cool, repeat(75, 15)...) != open {
		t.Error("30 °C more than usual")
	}
	if run(false, cool, repeat(68, 15)...) != keep {
		t.Error("unusual, but not hot")
	}
	if run(false, warm, repeat(78, 15)...) != keep {
		t.Error("hot, but usual for this computer")
	}
	if run(false, cool, repeat(75, 11)...) != keep {
		t.Error("too short")
	}
	if run(true, cool, 66) != keep || run(true, cool, 64) != closeIt || run(true, warm, 80) != closeIt {
		t.Error("closing")
	}
}

func days(n int, value func(int) float64) []dayValue {
	var out []dayValue
	for i := range n {
		out = append(out, dayValue{now.AddDate(0, 0, i-n+1).Truncate(24 * time.Hour), value(i)})
	}
	return out
}

func TestDaysUntilFull(t *testing.T) {
	check := func(name string, d []dayValue, want float64) {
		t.Helper()
		if got, ok := daysUntilFull(d, now); !ok || math.Abs(got-want) > 0.01 && got != want {
			t.Errorf("%s: got %v, %v; want %v", name, got, ok, want)
		}
	}
	check("one point a day, at 90", days(20, func(i int) float64 { return 71 + float64(i) }), 10)
	check("a big file for two days", days(20, func(i int) float64 {
		if i == 5 || i == 6 {
			return 99
		}
		return 71 + float64(i)
	}), 10)
	check("stable", days(20, func(int) float64 { return 94 }), math.Inf(1))
	check("emptying", days(20, func(i int) float64 { return 90 - float64(i) }), math.Inf(1))
	check("already full", days(20, func(i int) float64 { return 81 + float64(i) }), 0)
	check("only the last 30 days count", append(
		days(60, func(int) float64 { return 90 })[:30], days(30, func(i int) float64 { return 10 + float64(i) })...), 61)
	if _, ok := daysUntilFull(days(9, func(i int) float64 { return 80 + float64(i) }), now); ok {
		t.Error("nine days are not enough")
	}
	// School closed: 10 measured days spread over the month still count.
	sparse := days(28, func(i int) float64 { return 62 + float64(i) })
	kept := []dayValue{}
	for i, d := range sparse {
		if i%3 == 0 {
			kept = append(kept, d)
		}
	}
	check("missing days", kept, 11)
}

func TestForecastHysteresis(t *testing.T) {
	for _, tt := range []struct {
		isOpen bool
		days   float64
		want   decision
	}{{false, 13.9, open}, {false, 14, keep}, {true, 20, keep}, {true, 21.1, closeIt}, {true, math.Inf(1), closeIt}, {false, math.Inf(1), keep}} {
		if got := forecast(tt.isOpen, tt.days, 14, 21); got != tt.want {
			t.Errorf("%+v: got %v", tt, got)
		}
	}
}

func TestRoomOutage(t *testing.T) {
	at := func(seconds ...int) []time.Time {
		var out []time.Time
		for _, s := range seconds {
			out = append(out, now.Add(time.Duration(s)*time.Second))
		}
		return out
	}
	tests := []struct {
		name   string
		lost   []time.Time
		online int
		want   int
	}{
		{"nothing", nil, 20, 0},
		{"whole room", at(0, 1, 2, 3, 4, 5, 6, 7, 8, 9), 0, 10},
		{"exactly 5 and 60 %", at(0, 10, 20, 30, 120), 3, 5},
		{"only four", at(0, 1, 2, 3), 0, 0},
		{"five of twenty", at(0, 1, 2, 3, 4), 15, 0},
		{"too slow", at(0, 60, 121, 180, 241), 0, 0},
		{"in disorder", at(40, 0, 30, 10, 20), 0, 5},
		// One computer failed ten minutes before: it is not part of it.
		{"after an older failure", at(-600, 0, 1, 2, 3, 4), 3, 5},
	}
	for _, tt := range tests {
		if got := roomOutage(tt.lost, tt.online); len(got) != tt.want {
			t.Errorf("%s: got %v, want %d", tt.name, got, tt.want)
		}
	}
	if got := roomOutage(at(-600, 0, 1, 2, 3, 4), 3); got[0] != 1 {
		t.Errorf("wrong members: %v", got)
	}
}

func TestOutageOver(t *testing.T) {
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	for _, tt := range []struct {
		name             string
		missing          int
		since            *time.Time
		over, recovering bool
	}{
		{"all back", 0, nil, true, true},
		{"none back", 25, nil, false, false},
		{"most back, just now", 5, nil, false, true},
		{"most back for four minutes", 5, ago(4 * time.Minute), false, true},
		{"most back for five minutes", 5, ago(5 * time.Minute), true, true},
		{"cut again", 20, ago(10 * time.Minute), false, false},
	} {
		if over, rec := outageOver(tt.missing, 25, tt.since, now); over != tt.over || rec != tt.recovering {
			t.Errorf("%s: got %v, %v", tt.name, over, rec)
		}
	}
}

func TestScore(t *testing.T) {
	year := func(y int) *int { return &y }
	for _, tt := range []struct {
		rules []Rule
		year  *int
		want  int
	}{
		{nil, nil, 100},
		{nil, year(2021), 100}, // six years: not yet more than six
		{nil, year(2020), 90},
		{[]Rule{SmartFailing}, nil, 50}, // not also counted as critical
		{[]Rule{TempHigh, RAMHigh}, nil, 55},
		{[]Rule{SmartFailing, TempHigh, RAMHigh, DiskFull}, year(2010), 0},
	} {
		got, reasons := Score(tt.rules, tt.year, 2, now)
		lost := 0
		for _, r := range reasons {
			lost += r.Points
		}
		if got != tt.want || got != max(0, 100-lost) {
			t.Errorf("%v: got %d, reasons %v", tt.rules, got, reasons)
		}
	}
}

func TestScoreCountsRepeatedBreakdowns(t *testing.T) {
	if got, reasons := Score(nil, nil, 3, now); got != 85 || reasons[0].Rule != ReasonRepairs {
		t.Errorf("got %d, %v", got, reasons)
	}
}

func TestSettings(t *testing.T) {
	for _, d := range defaults {
		if !d.valid() {
			t.Errorf("default for %s is not valid", d.Rule)
		}
	}
	for name, bad := range map[string]Setting{
		"unknown rule":          {"spy", true, nil, nil, nil},
		"closing above opening": {DiskFull, true, number(90), number(95), nil},
		"equal thresholds":      {DiskFull, true, number(90), number(90), nil},
		"above 100 %":           {RAMHigh, true, number(101), number(90), minutes(5)},
		"missing threshold":     {RAMHigh, true, number(95), nil, minutes(5)},
		"useless threshold":     {SmartFailing, true, number(1), nil, nil},
		"too fast for a room":   {Unreachable, true, nil, nil, minutes(1)},
		"zero minutes":          {TempHigh, true, number(90), number(80), minutes(0)},
	} {
		if bad.valid() {
			t.Errorf("%s must be refused", name)
		}
	}
}
