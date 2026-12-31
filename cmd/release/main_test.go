package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"labpulse/internal/protocol"
)

func TestKeygenAndSign(t *testing.T) {
	dir := t.TempDir()
	key, public, program := filepath.Join(dir, "keys", "private"), filepath.Join(dir, "public.key"), filepath.Join(dir, "agent")
	if err := os.WriteFile(program, []byte("a program"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"keygen", "-key", key, "-public", public}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(key)
	if run([]string{"keygen", "-key", key, "-public", public}) == nil {
		t.Error("an existing key must never be replaced")
	}
	if after, _ := os.ReadFile(key); string(after) != string(before) {
		t.Error("the key changed")
	}
	if info, _ := os.Stat(key); info.Mode().Perm() != 0o600 {
		t.Errorf("the private key is readable by others: %v", info.Mode())
	}
	if err := run([]string{"sign", "-key", key, "-system", "linux", "-version", "0.8.0", "-in", program, "-out", dir}); err != nil {
		t.Fatal(err)
	}
	var signed protocol.SignedManifest
	data, _ := os.ReadFile(filepath.Join(dir, "linux", "manifest.json"))
	if err := json.Unmarshal(data, &signed); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(public)
	trusted, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	m, err := signed.Open(trusted)
	if err != nil || m.Version != "0.8.0" || m.System != "linux" || m.Bytes != 9 {
		t.Errorf("got %+v, %v", m, err)
	}
	for _, bad := range [][]string{
		{"sign", "-key", key, "-system", "linux", "-version", "dev", "-in", program, "-out", dir},
		{"sign", "-key", key, "-system", "mac", "-version", "0.8.0", "-in", program, "-out", dir},
		{"sign", "-key", program, "-system", "linux", "-version", "0.8.0", "-in", program, "-out", dir},
	} {
		if run(bad) == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}
