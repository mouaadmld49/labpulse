package devices

import (
	"testing"
	"time"
	_ "time/tzdata"

	"labpulse/internal/protocol"
)

func TestOpeningHoursFollowMorocco(t *testing.T) {
	location, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		t.Fatal(err)
	}
	day := &DayHours{"08:00", "18:00"}
	hours := OpeningHours{day, day, day, day, day, {"08:00", "13:00"}, nil}
	utc := func(s string) time.Time {
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	for at, want := range map[string]bool{
		"2027-01-11T07:59:59Z": false, // Monday
		"2027-01-11T08:00:00Z": true,
		"2027-01-11T17:59:59Z": true,
		"2027-01-11T18:00:00Z": false,
		"2027-01-09T12:59:00Z": true, // Saturday morning only
		"2027-01-09T13:00:00Z": false,
		"2027-01-10T10:00:00Z": false, // Sunday
		// Until September 2026 the legal time was one hour ahead.
		"2026-09-14T07:30:00Z": true,
		"2026-09-21T07:30:00Z": false,
		"2027-02-15T08:30:00Z": true, // Ramadan 2027: no change any more
	} {
		if got := hours.OpenAt(utc(at), location); got != want {
			t.Errorf("%s: got %v", at, got)
		}
	}
	if !(OpeningHours{{"00:00", "23:59"}}).OpenAt(utc("2027-01-11T23:59:30Z"), location) {
		t.Error("23:59 means until midnight")
	}
}

func TestOpeningHoursValid(t *testing.T) {
	if !(OpeningHours{{"08:00", "18:00"}, nil}).valid() {
		t.Error("a closed day is valid")
	}
	for _, bad := range []DayHours{{"18:00", "08:00"}, {"08:00", "08:00"}, {"8:00", "18:00"}, {"08:00", "24:00"}, {"", ""}} {
		if (OpeningHours{&bad}).valid() {
			t.Errorf("%v must be refused", bad)
		}
	}
}

func TestCompareHardware(t *testing.T) {
	part := func(kind, fingerprint string) protocol.Component {
		return protocol.Component{Kind: kind, Fingerprint: fingerprint}
	}
	ram, disk, other := part("memory", "r"), part("disk", "d"), part("disk", "x")
	check := func(name string, before, after []protocol.Component, removed, added int) {
		t.Helper()
		r, a := compareHardware(before, after)
		if len(r) != removed || len(a) != added {
			t.Errorf("%s: removed %v, added %v", name, r, a)
		}
	}
	check("other order", []protocol.Component{ram, disk}, []protocol.Component{disk, ram}, 0, 0)
	check("disk replaced", []protocol.Component{ram, disk}, []protocol.Component{ram, other}, 1, 1)
	check("one of two identical modules", []protocol.Component{ram, ram}, []protocol.Component{ram}, 1, 0)
	check("a second identical module", []protocol.Component{ram}, []protocol.Component{ram, ram}, 0, 1)
}
