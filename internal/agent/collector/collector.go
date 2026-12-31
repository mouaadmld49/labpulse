// Package collector reads the state of the computer. It never reads the name of
// the user or of the computer, programs, windows or files.
package collector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"labpulse/internal/protocol"
)

// Reading is one instant. Nil means that the hardware does not give the value.
type Reading struct {
	CPU         *float64
	RAM         *float64
	Temperature *float64
}

// Source gives the measures of a computer. The simulator has its own.
type Source interface {
	Read(temperature bool) Reading
	Volumes() []protocol.Volume
	Components() []protocol.Component
	DiskHealth(ctx context.Context) []protocol.DiskHealth
}

// disk is an internal disk seen by the system.
type disk struct {
	path, model, serial string
	bytes               int64
}

// cpuTimes are counters since the computer started.
type cpuTimes struct{ idle, total uint64 }

// System reads the real computer.
type System struct {
	previous cpuTimes
	temp     temperatureSensor
}

// NewSystem prepares the counters.
func NewSystem() *System {
	s := &System{}
	s.previous, _ = readCPUTimes()
	return s
}

// Read implements Source. CPU is the average since the previous call.
func (s *System) Read(temperature bool) Reading {
	var r Reading
	if now, err := readCPUTimes(); err == nil {
		r.CPU = cpuPercent(s.previous, now)
		s.previous = now
	}
	r.RAM = percent(readRAM())
	if temperature {
		r.Temperature = plausible(s.temp.read())
	}
	return r
}

// Volumes implements Source.
func (s *System) Volumes() []protocol.Volume { return readVolumes() }

// Components implements Source.
func (s *System) Components() []protocol.Component {
	parts := parseSMBIOS(readSMBIOS())
	if !hasKind(parts, "cpu") {
		parts = append(parts, fallbackCPU()...)
	}
	for _, d := range readDisks() {
		if known(d.model) == "" && known(d.serial) == "" && d.bytes == 0 {
			continue // nothing to recognise it by
		}
		parts = append(parts, component("disk", d.model, d.serial, d.bytes))
	}
	return append(parts, readGPUs()...)
}

// DiskHealth implements Source, with smartctl when it is installed.
func (s *System) DiskHealth(ctx context.Context) []protocol.DiskHealth {
	tool := findSmartctl()
	if tool == "" {
		return nil
	}
	var out []protocol.DiskHealth
	for _, d := range readDisks() {
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		// smartctl uses its exit status for warnings: the output decides.
		data, _ := exec.CommandContext(runCtx, tool, "--json", "--health", "--nocheck=standby", d.path).Output() //nolint:gosec // fixed program, path built by the system.
		cancel()
		if passed, err := parseSmartHealth(data); err == nil {
			out = append(out, protocol.DiskHealth{
				Fingerprint: component("disk", d.model, d.serial, d.bytes).Fingerprint, Model: known(d.model), Passed: passed,
			})
		}
	}
	return out
}

func parseSmartHealth(data []byte) (passed bool, err error) {
	var report struct {
		Status *struct {
			Passed *bool `json:"passed"`
		} `json:"smart_status"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return false, err
	}
	if report.Status == nil || report.Status.Passed == nil {
		return false, errors.New("no verdict")
	}
	return *report.Status.Passed, nil
}

func cpuPercent(before, after cpuTimes) *float64 {
	if after.total <= before.total || after.idle < before.idle {
		return nil
	}
	total := float64(after.total - before.total)
	busy := total - float64(after.idle-before.idle)
	return clamp(100 * busy / total)
}

func percent(used, total uint64) *float64 {
	if total == 0 || used > total {
		return nil
	}
	return clamp(100 * float64(used) / float64(total))
}

func clamp(v float64) *float64 {
	v = min(max(v, 0), 100)
	return &v
}

// plausible removes the values that sensors give when they do not work.
func plausible(celsius float64, ok bool) *float64 {
	if !ok || celsius < 5 || celsius > 125 {
		return nil
	}
	return &celsius
}

// meaningless are texts left by manufacturers who did not fill in the field.
var meaningless = []string{
	"to be filled by o.e.m.", "to be filled by oem", "default string", "system manufacturer", "system product name",
	"system serial number", "base board serial number", "not specified", "not applicable", "unknown", "none", "n/a",
	"o.e.m.", "oem", "empty", "no dimm", "undefined", "123456789", "0123456789", "invalid",
}

// known cleans a hardware text and returns "" when it says nothing.
func known(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == 0xfffd {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, " "))), " ")
	lower := strings.ToLower(s)
	for _, m := range meaningless {
		if lower == m {
			return ""
		}
	}
	if strings.Trim(lower, "0f.- ") == "" { // 00000000, FFFFFFFF, ...
		return ""
	}
	if r := []rune(s); len(r) > 200 {
		return string(r[:200])
	}
	return s
}

// component builds one inventory line. The serial number only goes into the
// fingerprint and never leaves the computer.
func component(kind, model, serial string, bytes int64) protocol.Component {
	model = known(model)
	sum := sha256.Sum256([]byte(strings.ToLower(fmt.Sprintf("%s|%s|%s|%d", kind, model, known(serial), bytes))))
	return protocol.Component{Kind: kind, Model: model, Bytes: bytes, Fingerprint: hex.EncodeToString(sum[:])}
}

func hasKind(parts []protocol.Component, kind string) bool {
	for _, p := range parts {
		if p.Kind == kind {
			return true
		}
	}
	return false
}
