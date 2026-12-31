package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"labpulse/internal/protocol"
)

// server offers a manifest and a program, possibly bad ones.
type server struct {
	manifest protocol.SignedManifest
	program  []byte
}

func (s server) Post(_ context.Context, _ string, _, out any) error {
	*out.(*protocol.SignedManifest) = s.manifest
	return nil
}

func (s server) Download(_ context.Context, _ string, to io.Writer, maxBytes int64) error {
	if int64(len(s.program)) > maxBytes {
		return errors.New("too large")
	}
	_, err := to.Write(s.program)
	return err
}

// script is a tiny program that prints a version.
func script(version string) []byte { return []byte("#!/bin/sh\necho " + version + "\n") }

type fixture struct {
	t       *testing.T
	private ed25519.PrivateKey
	Updater
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts; Windows is covered by the test of the real service")
	}
	public, private, _ := ed25519.GenerateKey(nil)
	dir := t.TempDir()
	f := &fixture{t, private, Updater{
		Key: public, Current: "0.7.0", System: "linux", Program: filepath.Join(dir, "agent"), State: filepath.Join(dir, "update.json"),
	}}
	if err := os.WriteFile(f.Program, script("0.7.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) offer(version, system string, program []byte) server {
	f.t.Helper()
	sum := sha256.Sum256(program)
	m, err := protocol.SignManifest(protocol.Manifest{Version: version, System: system, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(program))}, f.private)
	if err != nil {
		f.t.Fatal(err)
	}
	return server{m, program}
}

func (f *fixture) installed() string {
	f.t.Helper()
	data, err := os.ReadFile(f.Program)
	if err != nil {
		f.t.Fatal(err)
	}
	return strings.TrimSpace(strings.TrimPrefix(string(data), "#!/bin/sh\necho "))
}

func TestGoodUpdate(t *testing.T) {
	f := newFixture(t)
	f.Source = f.offer("0.8.0", "linux", script("0.8.0"))
	done, err := f.Install(t.Context(), "0.8.0")
	if !done || err != nil || f.installed() != "0.8.0" {
		t.Fatalf("done %v, %v, installed %s", done, err, f.installed())
	}
	f.Current = "0.8.0" // the new version starts
	if back, err := f.Started(); back || err != nil {
		t.Errorf("came back: %v, %v", back, err)
	}
	if err := f.Confirm(); err != nil {
		t.Fatal(err)
	}
	for range 10 { // ordinary starts, much later
		if back, _ := f.Started(); back {
			t.Fatal("a confirmed version was removed")
		}
	}
	if files, _ := filepath.Glob(f.Program + "*"); len(files) != 1 {
		t.Errorf("files left behind: %v", files)
	}
}

func TestBadUpdatesChangeNothing(t *testing.T) {
	stranger, strangerKey, _ := ed25519.GenerateKey(nil)
	_ = stranger
	cases := map[string]func(*fixture) (server, string){
		"signed by somebody else": func(f *fixture) (server, string) {
			f.private = strangerKey
			return f.offer("0.8.0", "linux", script("0.8.0")), "0.8.0"
		},
		"program changed after signing": func(f *fixture) (server, string) {
			s := f.offer("0.8.0", "linux", script("0.8.0"))
			s.program = bytes.Replace(s.program, []byte("echo"), []byte("ecHo"), 1)
			return s, "0.8.0"
		},
		"larger than announced": func(f *fixture) (server, string) {
			s := f.offer("0.8.0", "linux", script("0.8.0"))
			s.program = append(s.program, "rm -rf /\n"...)
			return s, "0.8.0"
		},
		"old version, well signed, announced as new": func(f *fixture) (server, string) {
			return f.offer("0.6.0", "linux", script("0.6.0")), "0.9.0"
		},
		"same version":  func(f *fixture) (server, string) { return f.offer("0.7.0", "linux", script("0.7.0")), "0.9.0" },
		"other system":  func(f *fixture) (server, string) { return f.offer("0.8.0", "windows", script("0.8.0")), "0.8.0" },
		"does not run":  func(f *fixture) (server, string) { return f.offer("0.8.0", "linux", []byte("not a program")), "0.8.0" },
		"wrong version": func(f *fixture) (server, string) { return f.offer("0.8.0", "linux", script("0.9.0")), "0.8.0" },
		"no key in the agent": func(f *fixture) (server, string) {
			f.Key = nil
			return f.offer("0.8.0", "linux", script("0.8.0")), "0.8.0"
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			var offered string
			f.Source, offered = prepare(f)
			done, err := f.Install(t.Context(), offered)
			if done || f.installed() != "0.7.0" {
				t.Errorf("done %v, %v, installed %s", done, err, f.installed())
			}
			if err == nil && name != "no key in the agent" {
				t.Error("the reason must be known")
			}
			if files, _ := filepath.Glob(f.Program + "*"); len(files) != 1 {
				t.Errorf("files left behind: %v", files)
			}
		})
	}
}

func TestFailedReplacementKeepsTheAgent(t *testing.T) {
	f := newFixture(t)
	if err := swap(f.Program, f.fresh(), f.Program+oldSuffix); err == nil { // nothing to put in place
		t.Error("the failure must be known")
	}
	if f.installed() != "0.7.0" {
		t.Error("the agent is gone")
	}
}

func TestVersionThatNeverConnectsIsRemoved(t *testing.T) {
	f := newFixture(t)
	f.Source = f.offer("0.8.0", "linux", script("0.8.0"))
	if done, err := f.Install(t.Context(), "0.8.0"); !done {
		t.Fatal(err)
	}
	f.Current = "0.8.0"
	for i := range maxStarts {
		if back, err := f.Started(); back || err != nil {
			t.Fatalf("start %d: back %v, %v", i, back, err)
		}
	}
	if back, err := f.Started(); !back || err != nil || f.installed() != "0.7.0" {
		t.Fatalf("back %v, %v, installed %s", back, err, f.installed())
	}
	f.Current = "0.7.0"
	if back, _ := f.Started(); back {
		t.Error("the former version must stay")
	}
	if done, _ := f.Install(t.Context(), "0.8.0"); done {
		t.Error("the bad version was installed again")
	}
	f.Source = f.offer("0.8.1", "linux", script("0.8.1"))
	if done, err := f.Install(t.Context(), "0.8.1"); !done {
		t.Errorf("the repaired version must be installed: %v", err)
	}
}
