package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)

// recorder answers like the real programs, and remembers how they were called.
type recorder struct {
	calls  []string
	inputs []string
	answer func(command string) (string, error)
}

func (r *recorder) run(stdin io.Reader, stdout io.Writer, name string, args ...string) error {
	command := strings.Join(append([]string{filepath.Base(name)}, args...), " ")
	r.calls = append(r.calls, command)
	if stdin != nil {
		data, _ := io.ReadAll(stdin)
		r.inputs = append(r.inputs, string(data))
	}
	if r.answer == nil {
		return nil
	}
	text, err := r.answer(command)
	_, _ = io.WriteString(stdout, text)
	return err
}

func answers(lines ...string) *dialog {
	return &dialog{in: strings.NewReader(strings.Join(lines, "\n") + "\n"), out: &bytes.Buffer{}, fd: -1}
}

func (d *dialog) text() string { return d.out.(*bytes.Buffer).String() }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o750), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

const lsblk = `{"blockdevices":[
 {"path":"/dev/sda","size":"500G","fstype":null,"label":null,"mountpoints":[null]},
 {"path":"/dev/sda2","size":"499G","fstype":"ext4","label":null,"mountpoints":["/"]},
 {"path":"/dev/sda1","size":"1G","fstype":"vfat","label":null,"mountpoints":["/boot/efi"]},
 {"path":"/dev/sda3","size":"8G","fstype":"swap","label":null,"mountpoints":["[SWAP]"]},
 {"path":"/dev/sdb1","size":"32G","fstype":"exfat","label":"KIT","mountpoints":["KITMOUNT"]},
 {"path":"/dev/sdc1","size":"1T","fstype":"ext4","label":"SAUVEGARDE","mountpoints":[null]}]}`

func newServer(t *testing.T, d *dialog) (*serverSetup, *recorder) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the server is always on Linux")
	}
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
	return &serverSetup{dialog: d, kit: kit, home: home, start: r.run, now: func() time.Time { return noon }, ip: func() string { return "10.0.0.5" }}, r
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
	write(t, filepath.Join(s.home, ".env"), "LABPULSE_HOST=10.0.0.5\nLABPULSE_VERSION=0.8.0\n")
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
	write(t, filepath.Join(s.home, ".env"), "LABPULSE_HOST=10.0.0.5\nLABPULSE_VERSION=0.7.0\n")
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

func newComputer(t *testing.T, d *dialog, kit string) (*computerSetup, *recorder) {
	t.Helper()
	r := &recorder{}
	agent := filepath.Join(kit, "agents", "agent")
	write(t, agent, "")
	return &computerSetup{
		dialog: d, kit: kit, agent: agent, start: r.run, now: func() time.Time { return noon },
		reach: func(string) error { return nil }, hasOne: func() bool { return false },
	}, r
}

func TestComputersFollowEachOther(t *testing.T) {
	kit := t.TempDir()
	x := settings{Server: "https://192.168.1.10", Key: "LP1.k", Room: "S1", Next: 1, Expires: noon.Add(time.Hour)}
	if err := x.save(kit); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ answer, args string }{
		{"", " -code S1-PC01"},
		{"", " -code S1-PC02"},
		{"s1-pc09", " -code S1-PC09"},
		{"aucun", ""},
		{"", " -code S1-PC10"},
	} {
		c, r := newComputer(t, answers(tt.answer), kit)
		if err := c.run(); err != nil {
			t.Fatal(err)
		}
		if want := "agent install -server https://192.168.1.10 -key LP1.k" + tt.args; len(r.calls) != 1 || r.calls[0] != want {
			t.Errorf("got %v, want %s", r.calls, want)
		}
	}
}

func TestComputerWithoutUsableSettings(t *testing.T) {
	kit := t.TempDir()
	old := settings{Server: "https://192.168.1.10", Key: "LP1.old", Room: "S1", Next: 5, Expires: noon.Add(-time.Hour)}
	if err := old.save(kit); err != nil {
		t.Fatal(err)
	}
	c, r := newComputer(t, answers("", "wrong", "LP1.new", ""), kit)
	if err := c.run(); err != nil {
		t.Fatal(err)
	}
	if want := "agent install -server https://192.168.1.10 -key LP1.new -code S1-PC05"; len(r.calls) != 1 || r.calls[0] != want {
		t.Errorf("got %v", r.calls)
	}
}

func TestComputerProblems(t *testing.T) {
	kit := t.TempDir()
	x := settings{Server: "https://192.168.1.10", Key: "LP1.k", Room: "S1", Next: 1, Expires: noon.Add(time.Hour)}
	if err := x.save(kit); err != nil {
		t.Fatal(err)
	}
	c, r := newComputer(t, answers(""), kit)
	c.reach = func(string) error { return errors.New("unreachable") }
	if c.run() == nil || len(r.calls) != 0 {
		t.Error("nothing may be installed without the server")
	}
	c, r = newComputer(t, answers(""), kit)
	r.answer = func(string) (string, error) { return "", errors.New("exit 1") }
	if c.run() == nil || loadSettings(kit).Next != 1 {
		t.Error("a failed computer must keep its name for the next try")
	}
	c, r = newComputer(t, answers("3", "n"), kit)
	c.hasOne = func() bool { return true }
	if err := c.run(); err != nil || len(r.calls) != 0 {
		t.Errorf("removal was refused: %v, %v", r.calls, err)
	}
	c, r = newComputer(t, answers("1"), kit)
	c.hasOne = func() bool { return true }
	if err := c.run(); err != nil || len(r.calls) != 1 || r.calls[0] != "agent status" {
		t.Errorf("status: %v, %v", r.calls, err)
	}
}

func TestCheckHost(t *testing.T) {
	for host, good := range map[string]bool{
		"192.168.1.10": true, "labpulse.ecole.ma": true, "serveur": true,
		"192.168.1": false, "192.168.1.300": false, "localhost": false, "127.0.0.1": false, "": false,
		"https://a.ma": false, "a b": false, "a;reboot": false, "-a": false, "a..b": false,
	} {
		if err := checkHost(host); (err == nil) != good {
			t.Errorf("%q: %v", host, err)
		}
	}
}
