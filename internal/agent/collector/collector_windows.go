package collector

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"labpulse/internal/protocol"
)

var (
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	getSystemTimes         = kernel32.NewProc("GetSystemTimes")
	globalMemoryStatusEx   = kernel32.NewProc("GlobalMemoryStatusEx")
	getSystemFirmwareTable = kernel32.NewProc("GetSystemFirmwareTable")

	pdh                     = windows.NewLazySystemDLL("pdh.dll")
	pdhOpenQuery            = pdh.NewProc("PdhOpenQueryW")
	pdhAddEnglishCounter    = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollectQueryData     = pdh.NewProc("PdhCollectQueryData")
	pdhGetFormattedArray    = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pdhCloseQuery           = pdh.NewProc("PdhCloseQuery")
	pdhFormatDouble         = uintptr(0x200)
	displayClass            = windows.GUID{Data1: 0x4d36e968, Data2: 0xe325, Data3: 0x11ce, Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18}}
	storageQueryProperty    = uint32(0x002D1400)
	diskGetLength           = uint32(0x0007405C)
	busUSB, busVirtual      = uint32(7), uint32(14)
	busSD, busFile          = uint32(12), uint32(15)
	rawSMBIOSProvider       = uintptr(0x52534D42) // "RSMB"
	thermalZoneCounterPath  = `\Thermal Zone Information(*)\High Precision Temperature`
	storageDescriptorLength = 36
)

func readCPUTimes() (cpuTimes, error) {
	var idle, kernel, user windows.Filetime
	ok, _, err := getSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return cpuTimes{}, err
	}
	n := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	return cpuTimes{idle: n(idle), total: n(kernel) + n(user)}, nil // kernel time includes idle time
}

func readRAM() (used, total uint64) {
	var m struct {
		length, load                                                                                         uint32
		totalPhys, availPhys, totalPageFile, availPageFile, totalVirtual, availVirtual, availExtendedVirtual uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	if ok, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 || m.availPhys > m.totalPhys {
		return 0, 0
	}
	return m.totalPhys - m.availPhys, m.totalPhys
}

// temperatureSensor reads the thermal zone that the firmware may offer, without
// any driver. Many computers have none, or one that never changes: a value is
// believed only once it has been seen moving.
type temperatureSensor struct {
	started, moving bool
	query, counter  uintptr
	first           float64
}

func (s *temperatureSensor) read() (float64, bool) {
	if !s.started {
		s.started = true
		s.open()
	}
	if s.counter == 0 {
		return 0, false
	}
	if r, _, _ := pdhCollectQueryData.Call(s.query); r != 0 {
		return 0, false
	}
	// One item per thermal zone; the text of the names is at the end of the buffer.
	var items [256]struct {
		name   uintptr
		status uint32
		_      uint32
		tenths float64 // of a kelvin
	}
	size, count := uint32(unsafe.Sizeof(items)), uint32(0)
	r, _, _ := pdhGetFormattedArray.Call(s.counter, pdhFormatDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&items[0])))
	if r != 0 || count == 0 || int(count) > len(items) {
		return 0, false
	}
	celsius := -273.15
	for _, item := range items[:count] {
		if item.status <= 1 { // valid data
			celsius = max(celsius, item.tenths/10-273.15)
		}
	}
	if s.first == 0 {
		s.first = celsius
	}
	s.moving = s.moving || celsius != s.first
	return celsius, s.moving
}

func (s *temperatureSensor) open() {
	if pdh.Load() != nil {
		return
	}
	if r, _, _ := pdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&s.query))); r != 0 {
		return
	}
	path, err := windows.UTF16PtrFromString(thermalZoneCounterPath)
	if err != nil {
		return
	}
	if r, _, _ := pdhAddEnglishCounter.Call(s.query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&s.counter))); r != 0 {
		_, _, _ = pdhCloseQuery.Call(s.query)
		s.counter = 0
	}
}

// readVolumes reports letters only, never the name given to a disk.
func readVolumes() []protocol.Volume {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []protocol.Volume
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		name := string(rune('A'+i)) + ":"
		root, err := windows.UTF16PtrFromString(name + `\`)
		if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED || isUSBVolume(name) {
			continue
		}
		var free, total, allFree uint64
		if windows.GetDiskFreeSpaceEx(root, &free, &total, &allFree) == nil && total > 0 && allFree <= total {
			out = append(out, protocol.Volume{Name: name, TotalBytes: int64(total), UsedBytes: int64(total - allFree)})
		}
	}
	return out
}

// USB disks are often declared as fixed.
func isUSBVolume(letter string) bool {
	d, bus, err := queryDisk(`\\.\` + letter)
	return err == nil && d.model != "" && bus == busUSB
}

func readDisks() []disk {
	var out []disk
	for i := range 32 {
		path := fmt.Sprintf(`\\.\PhysicalDrive%d`, i)
		d, bus, err := queryDisk(path)
		if err != nil || bus == busUSB || bus == busVirtual || bus == busFile || bus == busSD {
			continue
		}
		d.path = fmt.Sprintf("/dev/pd%d", i) // smartctl's name for this disk
		out = append(out, d)
	}
	return out
}

func queryDisk(path string) (disk, uint32, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return disk{}, 0, err
	}
	// No access right is needed to ask for the description.
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return disk{}, 0, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	query := make([]byte, 12) // StorageDeviceProperty, PropertyStandardQuery
	buf := make([]byte, 1024)
	var n uint32
	if err := windows.DeviceIoControl(h, storageQueryProperty, &query[0], uint32(len(query)), &buf[0], uint32(len(buf)), &n, nil); err != nil {
		return disk{}, 0, err
	}
	d, bus, err := parseStorageDescriptor(buf[:n])
	if err != nil {
		return disk{}, 0, err
	}
	// The size does need a right, which the service has.
	if r, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0); err == nil {
		_ = windows.DeviceIoControl(r, diskGetLength, nil, 0, (*byte)(unsafe.Pointer(&d.bytes)), 8, &n, nil)
		_ = windows.CloseHandle(r)
	}
	return d, bus, nil
}

// parseStorageDescriptor reads STORAGE_DEVICE_DESCRIPTOR.
func parseStorageDescriptor(b []byte) (disk, uint32, error) {
	if len(b) < storageDescriptorLength {
		return disk{}, 0, errors.New("short descriptor")
	}
	u32 := func(at int) uint32 { return *(*uint32)(unsafe.Pointer(&b[at])) }
	text := func(at int) string {
		offset := u32(at)
		if offset == 0 || int(offset) >= len(b) {
			return ""
		}
		s, _, _ := strings.Cut(string(b[offset:]), "\x00")
		return strings.TrimSpace(s)
	}
	return disk{model: strings.TrimSpace(text(12) + " " + text(16)), serial: text(24)}, u32(28), nil
}

func readSMBIOS() []byte {
	n, _, _ := getSystemFirmwareTable.Call(rawSMBIOSProvider, 0, 0, 0)
	if n < 8 || n > 1<<20 {
		return nil
	}
	buf := make([]byte, n)
	got, _, _ := getSystemFirmwareTable.Call(rawSMBIOSProvider, 0, uintptr(unsafe.Pointer(&buf[0])), n)
	if got != n {
		return nil
	}
	return buf[8:] // after the RawSMBIOSData header
}

func fallbackCPU() []protocol.Component {
	if id := os.Getenv("PROCESSOR_IDENTIFIER"); id != "" {
		return []protocol.Component{component("cpu", id, "", 0)}
	}
	return nil
}

// readGPUs lists the graphics cards present now, ignoring virtual screens.
func readGPUs() []protocol.Component {
	set, err := windows.SetupDiGetClassDevsEx(&displayClass, "", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return nil
	}
	defer func() { _ = set.Close() }()
	var out []protocol.Component
	for i := range 16 {
		dev, err := set.EnumDeviceInfo(i)
		if err != nil {
			break
		}
		ids, _ := set.DeviceRegistryProperty(dev, windows.SPDRP_HARDWAREID)
		list, _ := ids.([]string)
		if len(list) == 0 || !strings.HasPrefix(strings.ToUpper(list[0]), `PCI\`) {
			continue
		}
		name, _ := set.DeviceRegistryProperty(dev, windows.SPDRP_DEVICEDESC)
		text, _ := name.(string)
		out = append(out, component("gpu", text, list[0], 0))
	}
	return out
}

func findSmartctl() string {
	for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		p := filepath.Join(dir, "smartmontools", "bin", "smartctl.exe")
		if _, err := os.Stat(p); dir != "" && err == nil {
			return p
		}
	}
	return ""
}
