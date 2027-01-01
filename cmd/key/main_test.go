package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"labpulse/internal/protocol"
)

func play(t *testing.T, a assistant, answers ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	a.in, a.out = bufio.NewReader(strings.NewReader(strings.Join(answers, "\n")+"\n")), &out
	err := a.run()
	return out.String(), err
}

func TestFromTheKeyToASignedFolder(t *testing.T) {
	a := assistant{home: filepath.Join(t.TempDir(), ".labpulse"), kit: t.TempDir()}
	if _, err := play(t, a, "n"); err == nil {
		t.Error("no key was wanted")
	}
	stick := t.TempDir()
	out, err := play(t, a, "o", filepath.Join(stick, "absent"), a.kit, stick)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	private, _ := os.ReadFile(a.private())
	public, _ := os.ReadFile(a.public())
	if strings.Contains(out, strings.TrimSpace(string(private))) || !strings.Contains(out, strings.TrimSpace(string(public))) {
		t.Error("only the public half may be shown")
	}
	if copied, _ := os.ReadFile(filepath.Join(stick, "LabPulse cle de signature", "signing.key")); !bytes.Equal(copied, private) {
		t.Error("no copy on the stick")
	}
	if files, _ := os.ReadDir(a.kit); len(files) != 0 {
		t.Error("the installation folder must not receive the key")
	}
	if _, err := play(t, a); err != nil { // again: the same key
		t.Error(err)
	}
	if again, _ := os.ReadFile(a.private()); !bytes.Equal(again, private) {
		t.Error("the key was replaced")
	}

	// A folder whose agents know the key.
	if err := os.MkdirAll(filepath.Join(a.kit, "agents", "windows"), 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(a.kit, "VERSION"), []byte("0.8.0\r\n"), 0o600)
	_ = os.WriteFile(filepath.Join(a.kit, "agents", "windows", "labpulse-agent.exe"), []byte("agent"), 0o600)
	a.trusted, _ = base64.StdEncoding.DecodeString(strings.TrimSpace(string(public)))
	if out, err := play(t, a); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(a.kit, "updates", "windows", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var signed protocol.SignedManifest
	if err := json.Unmarshal(data, &signed); err != nil {
		t.Fatal(err)
	}
	if m, err := signed.Open(a.trusted); err != nil || m.Version != "0.8.0" || m.System != "windows" {
		t.Errorf("got %+v, %v", m, err)
	}

	// Another computer, without the key.
	lost := a
	lost.home = t.TempDir()
	if _, err := play(t, lost, "o"); err == nil {
		t.Error("a second key must never be made for these agents")
	}
	// Agents made with somebody else's key.
	a.trusted = bytes.Repeat([]byte{1}, 32)
	if _, err := play(t, a); err == nil {
		t.Error("another key")
	}
}
