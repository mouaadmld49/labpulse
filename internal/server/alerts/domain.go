// Package alerts decides when a computer needs attention.
package alerts

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Rule is a reason to open an alert.
type Rule string

// Rules.
const (
	DiskFull        Rule = "disk_full"
	RAMHigh         Rule = "ram_high"
	TempHigh        Rule = "temp_high"
	TempAbnormal    Rule = "temp_abnormal"
	DiskForecast    Rule = "disk_forecast"
	SmartFailing    Rule = "smart_failing"
	HardwareChanged Rule = "hardware_changed"
	Unreachable     Rule = "unreachable"
)

// Severity of an alert.
type Severity string

// Severities (decision D6). A room incident is always critical.
const (
	Critical Severity = "critical"
	Medium   Severity = "medium"
)

func (r Rule) severity() Severity {
	if r == SmartFailing || r == TempHigh {
		return Critical
	}
	return Medium
}

// Errors.
var (
	ErrNotFound        = errors.New("alert not found")
	ErrInvalidSettings = errors.New("invalid alert settings")
)

// Setting holds the thresholds of one rule in one room. Nil means that the rule
// has no such threshold.
type Setting struct {
	Rule    Rule
	Enabled bool
	OpenAt  *float64
	CloseAt *float64
	Minutes *int
}

func number(v float64) *float64 { return &v }
func minutes(v int) *int        { return &v }

// defaults follows 7.2 to 7.6, in the order shown to people.
var defaults = []Setting{
	{DiskFull, true, number(95), number(90), nil},
	{DiskForecast, true, number(14), number(21), nil}, // days
	{SmartFailing, true, nil, nil, nil},
	{RAMHigh, true, number(95), number(85), minutes(10)},
	{TempHigh, true, number(90), number(80), minutes(5)},
	{TempAbnormal, true, number(70), number(65), minutes(15)},
	{Unreachable, true, nil, nil, minutes(2)},
	{HardwareChanged, true, nil, nil, nil},
}

// Settings gives the thresholds of a room.
type Settings map[Rule]Setting

func defaultSettings() Settings {
	s := make(Settings, len(defaults))
	for _, d := range defaults {
		s[d.Rule] = d
	}
	return s
}

var standard = defaultSettings()

// valid checks a setting against the shape and the limits of its rule.
func (s Setting) valid() bool {
	var model *Setting
	for i := range defaults {
		if defaults[i].Rule == s.Rule {
			model = &defaults[i]
		}
	}
	if model == nil || (model.OpenAt == nil) != (s.OpenAt == nil) || (model.CloseAt == nil) != (s.CloseAt == nil) ||
		(model.Minutes == nil) != (s.Minutes == nil) {
		return false
	}
	if s.Minutes != nil && (*s.Minutes < 1 || *s.Minutes > 60) {
		return false
	}
	switch {
	case s.Rule == Unreachable:
		// Below two minutes, alerts would leave before a room incident is recognised.
		return *s.Minutes >= int(groupWindow.Minutes())
	case s.Rule == DiskForecast:
		return *s.OpenAt >= 1 && *s.OpenAt < *s.CloseAt && *s.CloseAt <= 90
	case s.OpenAt != nil:
		return *s.CloseAt >= 1 && *s.CloseAt < *s.OpenAt && *s.OpenAt <= 110 && (s.Rule == TempHigh || s.Rule == TempAbnormal || *s.OpenAt <= 100)
	default:
		return true
	}
}

// Part is a piece of hardware named in an alert.
type Part struct {
	Kind  string `json:"kind"`
	Model string `json:"model"`
}

// Details explains an alert. Only the fields of its rule are filled in.
type Details struct {
	Value   *float64 `json:"value,omitempty"`
	Usual   *float64 `json:"usual,omitempty"`
	Volume  string   `json:"volume,omitempty"`
	Days    *int     `json:"days,omitempty"`
	Disk    string   `json:"disk,omitempty"`
	Removed []Part   `json:"removed,omitempty"`
	Added   []Part   `json:"added,omitempty"`
}

// Alert is one alert on one computer.
type Alert struct {
	ID             uuid.UUID
	Device         uuid.UUID
	Rule           Rule
	Severity       Severity
	Details        Details
	Label          string
	Room           *uuid.UUID
	OpenedAt       time.Time
	ResolvedAt     *time.Time
	AcknowledgedAt *time.Time
	AcknowledgedBy string
}

// Incident is a room where most computers disappeared together.
type Incident struct {
	ID             uuid.UUID
	Room           uuid.UUID
	OpenedAt       time.Time
	ResolvedAt     *time.Time
	AcknowledgedAt *time.Time
	AcknowledgedBy string
	Devices        int
	recoveringAt   *time.Time
}

// Events written to the outbox.
const (
	EventOpened   = "AlertOpened"
	EventResolved = "AlertResolved"
)
