package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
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

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o750), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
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
