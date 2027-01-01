package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"labpulse/internal/agent/service"
)

func elevate(string) (again bool, err error) {
	if os.Geteuid() != 0 {
		return false, errors.New("lance cette commande avec sudo")
	}
	return false, nil
}

func installedAgent() string { return service.ProgramPath() }

func thisSystem(kit string) serverSystem { return linuxSystem(kit, "/opt/labpulse") }

func linuxSystem(kit, home string) serverSystem {
	script := filepath.Join(kit, "install.sh")
	return serverSystem{
		needed: script, tool: filepath.Join(home, "labpulse"), recovery: filepath.Join(home, "recovery-code"),
		install: func(host string) []string {
			if host == "" {
				return []string{"sh", script}
			}
			return []string{"sh", script, host}
		},
		installed: func() (string, string) {
			return envValue(home, "LABPULSE_VERSION"), envValue(home, "LABPULSE_HOST")
		},
		prepare: clock, disk: linuxDisk,
	}
}

func clock(s *serverSetup) error {
	s.title("l'heure du serveur")
	good, err := s.yes("Il est " + s.now().Format("15:04, le 02/01/2006") + " (heure " + s.now().Format("MST") + "). Est-ce juste ?")
	if err != nil || good {
		return err
	}
	at, err := s.ask("Date et heure justes, comme 2027-01-15 09:30", "", func(x string) error {
		if _, err := time.Parse("2006-01-02 15:04", x); err != nil {
			return errors.New("écris l'année, le mois, le jour, puis l'heure : 2027-01-15 09:30")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.start(nil, s.out, "timedatectl", "set-ntp", "false"); err != nil {
		return err
	}
	return s.start(nil, s.out, "timedatectl", "set-time", at+":00")
}

// disk is one line of lsblk.
type disk struct {
	Path        string   `json:"path"`
	Size        string   `json:"size"`
	FSType      string   `json:"fstype"`
	Label       string   `json:"label"`
	Mountpoints []string `json:"mountpoints"`
}

const backupMount = "/mnt/labpulse-sauvegarde"

// candidates removes the system's own partitions and the installation stick.
func candidates(lsblk []byte, kit string) ([]disk, error) {
	var list struct {
		BlockDevices []disk `json:"blockdevices"`
	}
	if err := json.Unmarshal(lsblk, &list); err != nil {
		return nil, err
	}
	var out []disk
next:
	for _, d := range list.BlockDevices {
		switch d.FSType {
		case "ext4", "ext3", "xfs", "btrfs", "vfat", "exfat", "ntfs":
		default:
			continue // not formatted, or part of something else
		}
		for _, m := range d.Mountpoints {
			system := m == "/" || m == "[SWAP]"
			for _, p := range []string{"/boot", "/usr", "/var", "/home", "/opt"} {
				system = system || m == p || strings.HasPrefix(m, p+"/")
			}
			if m != "" && (system || kit == m || strings.HasPrefix(kit, strings.TrimSuffix(m, "/")+"/")) {
				continue next
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func linuxDisk(s *serverSetup) error {
	var raw bytes.Buffer
	if err := s.start(nil, &raw, "lsblk", "--json", "--list", "--output", "PATH,SIZE,FSTYPE,LABEL,MOUNTPOINTS"); err != nil {
		return err
	}
	disks, err := candidates(raw.Bytes(), s.kit)
	if err != nil {
		return err
	}
	var names, lines []string
	for _, d := range disks {
		line := d.Path + "  " + d.Size + "  " + d.Label
		if len(d.Mountpoints) > 0 && d.Mountpoints[0] == backupMount {
			line += " (déjà choisi)"
		}
		names, lines = append(names, d.Path), append(lines, line)
	}
	return s.chooseDisk(names, lines)
}

func envValue(home, name string) string {
	data, err := os.ReadFile(filepath.Join(home, ".env")) //nolint:gosec // our own folder.
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
