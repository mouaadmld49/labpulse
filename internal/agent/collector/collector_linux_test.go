package collector

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParseProc(t *testing.T) {
	c, err := parseProcStat([]byte("cpu  100 0 50 800 50 0 0 0 30 0\ncpu0 1 1 1\n"))
	if err != nil || c != (cpuTimes{idle: 850, total: 1000}) {
		t.Errorf("got %+v, %v", c, err)
	}
	if _, err := parseProcStat(nil); err == nil {
		t.Error("an empty file must be an error")
	}
	used, total := parseMeminfo([]byte("MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\n"))
	if used != 600 || total != 1000 {
		t.Errorf("got %d/%d", used, total)
	}
}

func TestHottestIgnoresOtherSensors(t *testing.T) {
	root := t.TempDir()
	if _, ok := hottest(root); ok {
		t.Error("no sensor: not available")
	}
	write(t, root, map[string]string{
		"hwmon0/name": "nvme\n", "hwmon0/temp1_input": "90000\n",
		"hwmon1/name": "coretemp\n", "hwmon1/temp1_input": "51000\n", "hwmon1/temp2_input": "57000\n", "hwmon1/temp3_input": "broken",
	})
	if v, ok := hottest(root); !ok || v != 57 {
		t.Errorf("got %v, %v", v, ok)
	}
}

func TestMountsNeverRevealAPersonName(t *testing.T) {
	got := parseMounts([]byte("/dev/sda1 / ext4 rw 0 0\n/dev/sda2 /home ext4 rw 0 0\n" +
		"/dev/sdb1 /home/karim ext4 rw 0 0\n/dev/sdc1 /media/karim/USB vfat rw 0 0\ntmpfs /var tmpfs rw 0 0\n/dev/sda1 / ext4 rw 0 0\n"))
	if want := []string{"/", "/home"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDisksIgnoreUSBAndVirtual(t *testing.T) {
	root := t.TempDir()
	for link, target := range map[string]string{
		"sda": "devices/pci0/ata1/block/sda", "sdb": "devices/pci0/usb1/block/sdb", "loop0": "devices/virtual/block/loop0",
	} {
		write(t, root, map[string]string{
			target + "/size": "1000", target + "/removable": "0", target + "/device/model": "Disk " + link, target + "/device/serial": "S-" + link,
		})
		if err := os.MkdirAll(filepath.Join(root, "block"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, "block", link)); err != nil {
			t.Fatal(err)
		}
	}
	got := disksIn(filepath.Join(root, "block"))
	want := []disk{{path: "/dev/sda", model: "Disk sda", serial: "S-sda", bytes: 512000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}
