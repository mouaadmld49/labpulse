// Package signing makes the key of the agents, and signs them. It is only used on
// the developer's computer: the private key must never be copied to a server, nor
// to the repository.
package signing

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"labpulse/internal/protocol"
)

// NewKey never replaces an existing key: agents already installed only trust the
// one they were built with.
func NewKey(privatePath, publicPath string) error {
	if privatePath == "" || publicPath == "" {
		return errors.New("two files are needed")
	}
	old, err := os.ReadFile(publicPath) //nolint:gosec // chosen by the developer.
	if err == nil && strings.TrimSpace(string(old)) != "" {
		return errors.New("a signing key already exists for these agents")
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(privatePath), 0o700); err != nil { //nolint:gosec // chosen by the developer.
		return err
	}
	f, err := os.OpenFile(privatePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // chosen by the developer.
	if err != nil {
		return err
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(private.Seed()) + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	text := base64.StdEncoding.EncodeToString(public) + "\n"
	return os.WriteFile(publicPath, []byte(text), 0o644) //nolint:gosec // public by nature.
}

// Sign writes the signed agent, for the folder "updates" of a server.
func Sign(keyPath, publicPath, system, version, in, out string) error {
	if _, ok := protocol.ParseVersion(version); !ok {
		return errors.New("the version must look like 1.2.3")
	}
	if system != "windows" && system != "linux" {
		return errors.New("the system must be windows or linux")
	}
	text, err := os.ReadFile(keyPath) //nolint:gosec // chosen by the developer.
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("unreadable private key")
	}
	private := ed25519.NewKeyFromSeed(seed)
	// Otherwise every agent would refuse the result.
	trusted, err := os.ReadFile(publicPath) //nolint:gosec // chosen by the developer.
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(trusted)) != base64.StdEncoding.EncodeToString(private.Public().(ed25519.PublicKey)) {
		return errors.New("the agents are built with the public half of another key")
	}
	program, err := os.ReadFile(in) //nolint:gosec // chosen by the developer.
	if err != nil {
		return err
	}
	if len(program) == 0 || len(program) > protocol.MaxProgramBytes {
		return errors.New("impossible size for an agent")
	}
	sum := sha256.Sum256(program)
	signed, err := protocol.SignManifest(protocol.Manifest{
		Version: version, System: system, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(program)),
	}, private)
	if err != nil {
		return err
	}
	data, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	dir := filepath.Join(out, system)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // read by the server.
		return err
	}
	return errors.Join(
		os.WriteFile(filepath.Join(dir, "program"), program, 0o644),    //nolint:gosec // same
		os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o644), //nolint:gosec // same
	)
}
