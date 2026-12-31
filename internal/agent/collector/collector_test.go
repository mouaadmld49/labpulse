package collector

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestKnownRemovesMeaninglessTexts(t *testing.T) {
	for in, want := range map[string]string{
		"To be filled by O.E.M.":  "",
		"  Default   string ":     "",
		"00000000":                "",
		"FFFFFFFF":                "",
		"":                        "",
		"Samsung\x00SSD  860 EVO": "Samsung SSD 860 EVO",
		"H110M-K\xff":             "H110M-K",
		strings.Repeat("é", 300):  strings.Repeat("é", 200),
	} {
		if got := known(in); got != want {
			t.Errorf("known(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFingerprint(t *testing.T) {
	a := component("disk", "SSD 860", "S1", 500)
	if a.Fingerprint != component("disk", " ssd 860 ", "s1", 500).Fingerprint {
		t.Error("spaces and case must not look like a new disk")
	}
	if a.Fingerprint == component("disk", "SSD 860", "S2", 500).Fingerprint {
		t.Error("another serial number is another disk")
	}
	if component("board", "X", "To be filled by O.E.M.", 0) != component("board", "X", "", 0) {
		t.Error("a meaningless serial number must be ignored")
	}
}

func TestPercentages(t *testing.T) {
	if v := cpuPercent(cpuTimes{100, 200}, cpuTimes{175, 300}); v == nil || *v != 25 {
		t.Errorf("got %v", v)
	}
	if cpuPercent(cpuTimes{100, 200}, cpuTimes{100, 200}) != nil || cpuPercent(cpuTimes{}, cpuTimes{}) != nil {
		t.Error("no elapsed time: not available, not 0")
	}
	if cpuPercent(cpuTimes{100, 200}, cpuTimes{50, 300}) != nil {
		t.Error("counters going back: not available")
	}
	if percent(0, 0) != nil || *percent(1, 4) != 25 {
		t.Error("percent")
	}
	for _, bad := range []float64{0, -273.15, 4, 200} {
		if plausible(bad, true) != nil {
			t.Errorf("%v °C must be ignored", bad)
		}
	}
	if plausible(45, false) != nil || *plausible(45, true) != 45 {
		t.Error("plausible")
	}
}

func TestParseSmartHealth(t *testing.T) {
	if ok, err := parseSmartHealth([]byte(`{"smart_status":{"passed":false}}`)); ok || err != nil {
		t.Errorf("failing disk: %v, %v", ok, err)
	}
	if ok, err := parseSmartHealth([]byte(`{"smart_status":{"passed":true}}`)); !ok || err != nil {
		t.Errorf("good disk: %v, %v", ok, err)
	}
	for _, unknown := range []string{``, `{}`, `{"smart_status":{}}`, `smartctl: not found`} {
		if _, err := parseSmartHealth([]byte(unknown)); err == nil {
			t.Errorf("%q must not give a verdict", unknown)
		}
	}
}

// structure builds one SMBIOS entry of the given length.
func structure(kind byte, length int, set map[int]byte, texts ...string) []byte {
	b := make([]byte, length)
	b[0], b[1] = kind, byte(length)
	for at, v := range set {
		b[at] = v
	}
	if len(texts) == 0 {
		return append(b, 0, 0)
	}
	return append(b, strings.Join(texts, "\x00")+"\x00\x00"...)
}

func smbiosTable() []byte {
	return bytes.Join([][]byte{
		structure(0, 0x18, nil, "BIOS vendor"),
		structure(2, 0x0f, map[int]byte{4: 1, 5: 2, 7: 3}, "ASUSTeK", "H110M-K", "Default string"),
		structure(4, 0x30, map[int]byte{0x10: 1, 0x18: 0x41}, "Intel(R) Core(TM) i5-7400"),
		structure(4, 0x30, map[int]byte{0x18: 0}), // empty socket
		structure(17, 0x28, map[int]byte{0x0c: 0, 0x0d: 0x20, 0x17: 1, 0x18: 2, 0x1a: 3}, "Kingston", "1A2B3C4D", "KVR24N17S8/8"),
		structure(17, 0x28, nil), // empty slot
		structure(17, 0x28, map[int]byte{0x0c: 0xff, 0x0d: 0x7f, 0x1e: 1}), // 64 GB, in the extended field
		structure(127, 4, nil),
		structure(2, 0x0f, map[int]byte{5: 1}, "after the end"),
	}, nil)
}

func TestParseSMBIOS(t *testing.T) {
	got := parseSMBIOS(smbiosTable())
	want := []struct {
		kind, model string
		bytes       int64
	}{
		{"board", "ASUSTeK H110M-K", 0},
		{"cpu", "Intel(R) Core(TM) i5-7400", 0},
		{"memory", "Kingston KVR24N17S8/8", 8 << 30},
		{"memory", "", 64 << 30},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Model != w.model || got[i].Bytes != w.bytes {
			t.Errorf("%d: got %+v, want %+v", i, got[i], w)
		}
		if strings.Contains(got[i].Model, "1A2B3C4D") {
			t.Error("a serial number must not leave the computer")
		}
	}
}

// Firmware tables are often wrong: they must never stop the agent.
func TestParseSMBIOSNeverPanics(_ *testing.T) {
	table := smbiosTable()
	for n := range table {
		parseSMBIOS(table[:n])
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		broken := bytes.Clone(table)
		for range 1 + r.IntN(6) {
			broken[r.IntN(len(broken))] = byte(r.Uint32())
		}
		parseSMBIOS(broken)
	}
}
