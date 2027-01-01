package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (d *dialog) text() string { return d.out.(*bytes.Buffer).String() }

const lsblk = `{"blockdevices":[
 {"path":"/dev/sda","size":"500G","fstype":null,"label":null,"mountpoints":[null]},
 {"path":"/dev/sda2","size":"499G","fstype":"ext4","label":null,"mountpoints":["/"]},
 {"path":"/dev/sda1","size":"1G","fstype":"vfat","label":null,"mountpoints":["/boot/efi"]},
 {"path":"/dev/sda3","size":"8G","fstype":"swap","label":null,"mountpoints":["[SWAP]"]},
 {"path":"/dev/sdb1","size":"32G","fstype":"exfat","label":"KIT","mountpoints":["KITMOUNT"]},
 {"path":"/dev/sdc1","size":"1T","fstype":"ext4","label":"SAUVEGARDE","mountpoints":[null]}]}`

func newServer(t *testing.T, d *dialog) (*serverSetup, *recorder) {
	t.Helper()
	mount := t.TempDir()
	kit, home := filepath.Join(mount, "labpulse"), t.TempDir()
	write(t, filepath.Join(kit, "install.sh"), "")
	write(t, filepath.Join(kit, "VERSION"), "0.8.0\n")
	r := &recorder{}
	r.answer = func(command string) (string, error) {
		switch {
		case strings.HasPrefix(command, "sh "):
			words := strings.Fields(command)
			write(t, filepath.Join(home, ".env"), "LABPULSE_HOST="+words[len(words)-1]+"\nLABPULSE_VERSION=0.8.0\n")
			write(t, filepath.Join(home, "recovery-code"), "aaaa-bbbb-c1d2\n")
		case strings.HasPrefix(command, "lsblk"):
			return strings.Replace(lsblk, "KITMOUNT", filepath.ToSlash(mount), 1), nil
		case strings.HasPrefix(command, "labpulse key"):
			return "Clé valable 24 heures\n\nLP1.abc-_1.DEF\n\ninstall -key LP1.abc-_1.DEF\n", nil
		}
		return "", nil
	}
	return &serverSetup{dialog: d, serverSystem: linuxSystem(kit, home), kit: kit, start: r.run, now: func() time.Time { return noon }, ip: func() string { return "10.0.0.5" }}, r
}

func TestNewServer(t *testing.T) {
	d := answers(
		"",                          // the clock is right
		"192.168.1", "192.168.1.10", // an incomplete address, then a good one
		"zzzz", "C1D2", // recovery code
		"o", "salma", "salma@ecole.ma", "Salma", "court", "mot de passe long", "autre mot de passe", "mot de passe long", "mot de passe long",
		"", "1", // only the external disk is offered
		"", "s2", "Salle 2",
		"o", "25",
	)
	s, r := newServer(t, d)
	if err := s.run(); err != nil {
		t.Fatalf("%v\n%s", err, d.text())
	}
	want := []string{
		"sh " + filepath.Join(s.kit, "install.sh") + " 192.168.1.10",
		"labpulse admin salma@ecole.ma Salma",
		"lsblk --json --list --output PATH,SIZE,FSTYPE,LABEL,MOUNTPOINTS",
		"labpulse backup-disk /dev/sdc1",
		"labpulse room S2 Salle 2",
		"labpulse key 25",
	}
	if got := strings.Join(r.calls, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if len(r.inputs) != 1 || r.inputs[0] != "mot de passe long\n" {
		t.Errorf("password given: %q", r.inputs)
	}
	if strings.Contains(d.text(), "mot de passe long") {
		t.Error("the password is on the screen")
	}
	x := loadSettings(s.kit)
	if x.Server != "https://192.168.1.10" || x.Key != "LP1.abc-_1.DEF" || x.nextCode() != "S2-PC01" || !x.usable(noon.Add(23*time.Hour)) || x.usable(noon.Add(25*time.Hour)) {
		t.Errorf("settings: %+v", x)
	}
}

func TestServerAgain(t *testing.T) {
	d := answers("n", "2027-01-15", "2027-01-15 09:30", "n", "plus tard", "n", "n")
	s, r := newServer(t, d)
	write(t, filepath.Join(filepath.Dir(s.recovery), ".env"), "LABPULSE_HOST=10.0.0.5\nLABPULSE_VERSION=0.8.0\n")
	if err := s.run(); err != nil {
		t.Fatalf("%v\n%s", err, d.text())
	}
	want := "timedatectl set-ntp false\ntimedatectl set-time 2027-01-15 09:30:00\nlabpulse start"
	if got := strings.Join(r.calls, "\n"); got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestServerUpdateKeepsTheAddress(t *testing.T) {
	d := answers("", "n", "plus tard", "n", "n")
	s, r := newServer(t, d)
	write(t, filepath.Join(filepath.Dir(s.recovery), ".env"), "LABPULSE_HOST=10.0.0.5\nLABPULSE_VERSION=0.7.0\n")
	if err := s.run(); err != nil {
		t.Fatalf("%v\n%s", err, d.text())
	}
	if len(r.calls) != 1 || r.calls[0] != "sh "+filepath.Join(s.kit, "install.sh") {
		t.Errorf("got %v", r.calls)
	}
}

func TestInterruptedInstallationIsAnError(t *testing.T) {
	d := &dialog{in: strings.NewReader("o\n192.168.1.10\n"), out: &bytes.Buffer{}, fd: -1}
	s, _ := newServer(t, d)
	if err := s.run(); err == nil {
		t.Error("no more answers: the assistant must stop")
	}
}
