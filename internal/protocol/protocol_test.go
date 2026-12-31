package protocol

import (
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// allowed is the complete list of what an agent may send. Changing it is a
// privacy decision: see docs/PRIVACY.md.
var allowed = map[string]string{
	"EnrollRequest":    "agentVersion code os token",
	"HeartbeatRequest": "agentVersion cpu instanceId ram sentAt temperature",
	"MetricsRequest": "minutes minutes.cpu minutes.cpu.avg minutes.cpu.max minutes.cpu.min minutes.disks " +
		"minutes.disks.fingerprint minutes.disks.model minutes.disks.passed minutes.ram minutes.ram.avg " +
		"minutes.ram.max minutes.ram.min minutes.samples minutes.start minutes.temperature minutes.temperature.avg " +
		"minutes.temperature.max minutes.temperature.min minutes.volumes minutes.volumes.name " +
		"minutes.volumes.totalBytes minutes.volumes.usedBytes",
	"InventoryRequest": "components components.bytes components.fingerprint components.kind components.model",
	"GoodbyeRequest":   "instanceId reason",
}

func fields(t *testing.T, typ reflect.Type, prefix string) []string {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		typ = typ.Elem()
	}
	if typ.Kind() == reflect.Map || typ.Kind() == reflect.Interface {
		t.Errorf("%s: free-form data is not allowed", prefix)
	}
	if typ.Kind() != reflect.Struct || typ == reflect.TypeFor[time.Time]() {
		return nil
	}
	var out []string
	for f := range typ.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" {
			t.Errorf("%s.%s has no json name", typ, f.Name)
		}
		out = append(append(out, prefix+name), fields(t, f.Type, prefix+name+".")...)
	}
	return out
}

func TestAgentSendsOnlyAllowedFields(t *testing.T) {
	for _, message := range []any{EnrollRequest{}, HeartbeatRequest{}, MetricsRequest{}, InventoryRequest{}, GoodbyeRequest{}} {
		typ := reflect.TypeOf(message)
		got, want := fields(t, typ, ""), strings.Fields(allowed[typ.Name()])
		sort.Strings(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: fields changed.\n got %v\nwant %v", typ.Name(), got, want)
		}
	}
}

func TestStatValid(t *testing.T) {
	tests := []struct {
		s    *Stat
		want bool
	}{
		{nil, true},
		{&Stat{0, 50, 100}, true},
		{&Stat{5, 5, 5}, true},
		{&Stat{-1, 5, 6}, false},
		{&Stat{1, 5, 101}, false},
		{&Stat{6, 5, 7}, false},
		{&Stat{1, 8, 7}, false},
		{&Stat{1, math.NaN(), 7}, false},
	}
	for _, tt := range tests {
		if got := tt.s.Valid(0, 100); got != tt.want {
			t.Errorf("%v: got %v", tt.s, got)
		}
	}
}

func TestConfigClamp(t *testing.T) {
	if DefaultConfig().Clamp() != DefaultConfig() {
		t.Error("the default settings must be in range")
	}
	if c := (Config{HeartbeatSeconds: 0, DiskSeconds: 1 << 30}).Clamp(); c.HeartbeatSeconds != 5 || c.DiskSeconds != 3600 || c.SmartHours != 1 {
		t.Errorf("got %+v", c)
	}
}

func TestEnrollmentKey(t *testing.T) {
	for _, k := range []EnrollmentKey{{"abc", "def"}, {"abc", ""}} {
		if got, ok := ParseEnrollmentKey(" " + k.String() + "\n"); !ok || got != k {
			t.Errorf("%v: got %v, %v", k, got, ok)
		}
	}
	for _, bad := range []string{"", "abc", "LP1.", "LP1..x", "LP1.abc", "LP2.abc.def"} {
		if _, ok := ParseEnrollmentKey(bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
}
