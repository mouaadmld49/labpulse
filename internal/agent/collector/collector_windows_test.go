package collector

import (
	"encoding/binary"
	"testing"
	"time"
)

// Reads the real computer: these calls cannot be tested on Linux.
func TestSystemReadsThisComputer(t *testing.T) {
	s := NewSystem()
	time.Sleep(1200 * time.Millisecond)
	r := s.Read(true)
	if r.CPU == nil || r.RAM == nil || *r.RAM < 1 || *r.RAM > 99 {
		t.Errorf("cpu %v, ram %v", r.CPU, r.RAM)
	}
	if r.Temperature != nil {
		t.Logf("temperature %.1f", *r.Temperature)
	}
	volumes := s.Volumes()
	if len(volumes) == 0 || volumes[0].Name != "C:" {
		t.Errorf("volumes %+v", volumes)
	}
	kinds := map[string]int{}
	for _, c := range s.Components() {
		t.Logf("%-7s %q %d", c.Kind, c.Model, c.Bytes)
		kinds[c.Kind]++
	}
	if kinds["cpu"] == 0 || kinds["board"] == 0 || kinds["disk"] == 0 {
		t.Errorf("components %v", kinds)
	}
}

func TestParseStorageDescriptor(t *testing.T) {
	b := make([]byte, 80)
	put := func(at int, v uint32) { binary.LittleEndian.PutUint32(b[at:], v) }
	put(16, 40)
	put(24, 60)
	put(28, busUSB)
	copy(b[40:], "Samsung SSD\x00")
	copy(b[60:], " S123 \x00")
	d, bus, err := parseStorageDescriptor(b)
	if err != nil || bus != busUSB || d.model != "Samsung SSD" || d.serial != "S123" {
		t.Errorf("got %+v, %d, %v", d, bus, err)
	}
	put(24, 5000) // outside the answer
	if d, _, err := parseStorageDescriptor(b); err != nil || d.serial != "" {
		t.Errorf("got %+v, %v", d, err)
	}
	if _, _, err := parseStorageDescriptor(b[:20]); err == nil {
		t.Error("a short answer must be an error")
	}
}
