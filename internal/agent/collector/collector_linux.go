package collector

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"labpulse/internal/protocol"
)

func readCPUTimes() (cpuTimes, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuTimes{}, err
	}
	return parseProcStat(data)
}

func parseProcStat(data []byte) (cpuTimes, error) {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	f := strings.Fields(string(line))
	if len(f) < 9 || f[0] != "cpu" {
		return cpuTimes{}, errors.New("unexpected /proc/stat")
	}
	var t cpuTimes
	for i, s := range f[1:9] { // guest time is already in user time
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return cpuTimes{}, err
		}
		t.total += v
		if i == 3 || i == 4 { // idle, iowait
			t.idle += v
		}
	}
	return t, nil
}

func readRAM() (used, total uint64) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	return parseMeminfo(data)
}

func parseMeminfo(data []byte) (used, total uint64) {
	values := map[string]uint64{}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		if f := strings.Fields(lines.Text()); len(f) >= 2 {
			values[f[0]], _ = strconv.ParseUint(f[1], 10, 64)
		}
	}
	total, available := values["MemTotal:"], values["MemAvailable:"]
	if available == 0 || available > total {
		return 0, 0
	}
	return total - available, total
}

type temperatureSensor struct{}

// read returns the hottest sensor of the processor.
func (temperatureSensor) read() (float64, bool) {
	return hottest("/sys/class/hwmon")
}

func hottest(root string) (celsius float64, ok bool) {
	chips, _ := filepath.Glob(filepath.Join(root, "hwmon*"))
	for _, chip := range chips {
		switch readText(filepath.Join(chip, "name")) {
		case "coretemp", "k10temp", "zenpower", "cpu_thermal":
		default:
			continue // disk, graphics card, unknown sensor
		}
		inputs, _ := filepath.Glob(filepath.Join(chip, "temp*_input"))
		for _, input := range inputs {
			if v, err := strconv.ParseFloat(readText(input), 64); err == nil && (!ok || v/1000 > celsius) {
				celsius, ok = v/1000, true
			}
		}
	}
	return celsius, ok
}

// usualMounts are the only mount points reported: another name could contain the
// name of a person.
var usualMounts = map[string]bool{"/": true, "/home": true, "/var": true, "/usr": true, "/opt": true, "/srv": true, "/data": true}

func readVolumes() []protocol.Volume {
	data, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return nil
	}
	var out []protocol.Volume
	for _, mount := range parseMounts(data) {
		var s syscall.Statfs_t
		if syscall.Statfs(mount, &s) != nil || s.Blocks == 0 {
			continue
		}
		// Like df: the blocks kept for root count neither as used nor as free.
		size := uint64(s.Bsize) //nolint:gosec // a block size is positive.
		used := (s.Blocks - s.Bfree) * size
		out = append(out, protocol.Volume{Name: mount, TotalBytes: int64(used + s.Bavail*size), UsedBytes: int64(used)}) //nolint:gosec // disks are below 8 EB.
	}
	return out
}

func parseMounts(data []byte) []string {
	var out []string
	seen := map[string]bool{}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		f := strings.Fields(lines.Text())
		if len(f) < 3 || !usualMounts[f[1]] || seen[f[1]] {
			continue
		}
		switch f[2] {
		case "ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs", "zfs", "overlay":
			seen[f[1]] = true
			out = append(out, f[1])
		}
	}
	return out
}

func readSMBIOS() []byte {
	data, _ := os.ReadFile("/sys/firmware/dmi/tables/DMI")
	return data
}

func fallbackCPU() []protocol.Component {
	data, _ := os.ReadFile("/proc/cpuinfo")
	for line := range strings.Lines(string(data)) {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) == "model name" {
			return []protocol.Component{component("cpu", value, "", 0)}
		}
	}
	return nil
}

func readDisks() []disk { return disksIn("/sys/block") }

func disksIn(root string) []disk {
	entries, _ := os.ReadDir(root)
	var out []disk
	for _, e := range entries {
		name, dir := e.Name(), filepath.Join(root, e.Name())
		target, err := filepath.EvalSymlinks(dir)
		// Only disks behind a real device; USB disks come and go.
		if err != nil || strings.Contains(target, "/usb") || strings.Contains(target, "/virtual/") || readText(filepath.Join(dir, "removable")) == "1" {
			continue
		}
		model := readText(filepath.Join(dir, "device/model"))
		sectors, _ := strconv.ParseInt(readText(filepath.Join(dir, "size")), 10, 64)
		if model == "" || sectors <= 0 {
			continue
		}
		serial := readText(filepath.Join(dir, "device/serial"))
		if serial == "" {
			if page, err := os.ReadFile(filepath.Join(dir, "device/vpd_pg80")); err == nil && len(page) > 4 { //nolint:gosec // system path.
				serial = string(page[4:])
			}
		}
		out = append(out, disk{path: "/dev/" + name, model: model, serial: serial, bytes: sectors * 512})
	}
	return out
}

func readGPUs() []protocol.Component {
	devices, _ := filepath.Glob("/sys/bus/pci/devices/*")
	var out []protocol.Component
	for _, d := range devices {
		if strings.HasPrefix(readText(filepath.Join(d, "class")), "0x03") {
			id := strings.TrimPrefix(readText(filepath.Join(d, "vendor")), "0x") + ":" + strings.TrimPrefix(readText(filepath.Join(d, "device")), "0x")
			out = append(out, component("gpu", "PCI "+id, "", 0))
		}
	}
	return out
}

func findSmartctl() string {
	for _, p := range []string{"/usr/sbin/smartctl", "/usr/local/sbin/smartctl"} {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	return ""
}

func readText(path string) string {
	data, _ := os.ReadFile(path) //nolint:gosec // system paths only.
	return strings.TrimSpace(string(data))
}
