// Package update replaces the agent by a newer one, only when it is signed by its
// maker. The server that offers the update is not trusted.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed" // the public key
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"labpulse/internal/protocol"
)

// The public half of the signing key, written by "release keygen". When it is
// empty, the agent refuses every update.
//
//go:embed public.key
var publicKey string

// Key returns the key that signs the updates, or nil.
func Key() ed25519.PublicKey {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(data) != ed25519.PublicKeySize {
		return nil
	}
	return data
}

// Source gives the files offered by the server. Implemented by transport.Client.
type Source interface {
	Post(ctx context.Context, path string, in, out any) error
	Download(ctx context.Context, path string, to io.Writer, maxBytes int64) error
}

// Updater replaces one program.
type Updater struct {
	Source  Source
	Key     ed25519.PublicKey
	Current string // running version
	System  string // windows or linux
	Program string // path of the installed program
	State   string // path of the file that follows an update until it is confirmed
}

const (
	oldSuffix = ".old"
	// maxStarts is how many times a new version may start without ever reaching
	// the server, before the former one comes back.
	maxStarts = 5
)

// Install downloads, checks and puts in place the offered version. It returns true
// when the program was replaced: the agent must then stop, and the system starts
// the new one.
func (u Updater) Install(ctx context.Context, offered string) (bool, error) {
	if len(u.Key) == 0 || !protocol.Newer(offered, u.Current) || u.refused(offered) {
		return false, nil
	}
	var signed protocol.SignedManifest
	if err := u.Source.Post(ctx, protocol.PathUpdate+"/manifest", struct{}{}, &signed); err != nil {
		return false, err
	}
	m, err := signed.Open(u.Key)
	if err != nil {
		return false, err
	}
	// The signed version decides, never the one announced beside it.
	if m.System != u.System || !protocol.Newer(m.Version, u.Current) || u.refused(m.Version) {
		return false, fmt.Errorf("version %s for %s is not an update of %s", m.Version, m.System, u.Current)
	}
	if m.Bytes <= 0 || m.Bytes > protocol.MaxProgramBytes {
		return false, errors.New("impossible size")
	}
	fresh := u.fresh()
	defer func() { _ = os.Remove(fresh) }()
	if err := u.download(ctx, m, fresh); err != nil {
		return false, err
	}
	if err := u.tryOut(ctx, fresh, m.Version); err != nil {
		return false, err
	}
	if err := u.save(state{From: u.Current, To: m.Version}); err != nil {
		return false, err
	}
	if err := swap(u.Program, fresh, u.Program+oldSuffix); err != nil {
		return false, err
	}
	return true, nil
}

// fresh is where a new program waits. Windows only runs files that end in .exe.
func (u Updater) fresh() string {
	if name, ok := strings.CutSuffix(u.Program, ".exe"); ok {
		return name + "-new.exe"
	}
	return u.Program + ".new"
}

// rename tries for some seconds: on Windows, a program that has just run, or that
// an antivirus is reading, cannot be moved at once.
func rename(from, to string) error {
	var err error
	for range 20 {
		if err = os.Rename(from, to); err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}

func (u Updater) download(ctx context.Context, m protocol.Manifest, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) //nolint:gosec // a program must be executable.
	if err != nil {
		return err
	}
	sum := sha256.New()
	err = u.Source.Download(ctx, protocol.PathUpdate+"/program", io.MultiWriter(f, sum), m.Bytes)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != m.SHA256 {
		return errors.New("the program received is not the signed one")
	}
	return nil
}

// tryOut runs the new program once: a file made for another processor, or blocked
// by an antivirus, must not replace an agent that works.
func (u Updater) tryOut(ctx context.Context, path, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output() //nolint:gosec // signed and checked just before.
	if err != nil {
		return fmt.Errorf("the new version does not run: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("the new version says %q instead of %q", got, version)
	}
	return nil
}

// swap works on a running program, on Windows too: it can be renamed, not written.
func swap(program, fresh, old string) error {
	_ = os.Remove(old)
	if err := rename(program, old); err != nil {
		return err
	}
	if err := rename(fresh, program); err != nil {
		return errors.Join(err, rename(old, program))
	}
	return nil
}

// state follows an update that is not confirmed yet, and remembers a bad one.
type state struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Starts int    `json:"starts"`
	Failed string `json:"failed"`
}

func (u Updater) load() state {
	var s state
	if data, err := os.ReadFile(u.State); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func (u Updater) save(s state) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := u.State + ".tmp"
	return errors.Join(os.WriteFile(tmp, data, 0o600), os.Rename(tmp, u.State))
}

func (u Updater) refused(version string) bool { return u.load().Failed == version }

// Started must be called when the agent starts. It returns true when the new
// version never managed to reach the server and the former one was put back: the
// agent must then stop.
func (u Updater) Started() (bool, error) {
	s := u.load()
	if s.To == "" || s.To != u.Current {
		return false, nil
	}
	if s.Starts++; s.Starts <= maxStarts {
		return false, u.save(s)
	}
	// This version will not be tried again.
	if err := u.save(state{Failed: s.To}); err != nil {
		return false, err
	}
	bad := u.fresh()
	_ = os.Remove(bad)
	if err := rename(u.Program, bad); err != nil {
		return false, err
	}
	if err := rename(u.Program+oldSuffix, u.Program); err != nil {
		return false, errors.Join(err, rename(bad, u.Program))
	}
	return true, nil
}

// Confirm must be called when the agent has reached the server: the new version
// works, and the former one is not needed any more.
func (u Updater) Confirm() error {
	s := u.load()
	if s.To == "" || s.To != u.Current {
		return nil
	}
	_ = os.Remove(u.Program + oldSuffix)
	return u.save(state{Failed: s.Failed})
}
