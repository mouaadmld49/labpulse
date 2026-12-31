package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"labpulse/internal/agent/service"
	"labpulse/internal/protocol"
)

// TestServiceLifecycle installs the real service on this computer. It only runs
// when asked to, on a disposable Windows (CI).
func TestServiceLifecycle(t *testing.T) {
	if os.Getenv("LABPULSE_SERVICE_TEST") == "" {
		t.Skip("changes the computer: set LABPULSE_SERVICE_TEST=1")
	}
	received := make(chan string, 1000)
	var ca []byte
	var signed, offered atomic.Value
	offered.Store("")
	newer := filepath.Join(t.TempDir(), "newer.exe")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case protocol.PathCA:
			_, _ = w.Write(ca)
			return
		case protocol.PathEnroll:
			_ = json.NewEncoder(w).Encode(protocol.EnrollResponse{Secret: "s", ShortCode: "ABCDE", CodeAccepted: true})
			return
		case protocol.PathUpdate + "/manifest":
			_ = json.NewEncoder(w).Encode(signed.Load().(protocol.SignedManifest))
			return
		case protocol.PathUpdate + "/program":
			http.ServeFile(w, r, newer)
			return
		case protocol.PathHeartbeat:
			var h protocol.HeartbeatRequest
			_ = json.NewDecoder(r.Body).Decode(&h)
			received <- "version " + h.AgentVersion
			c := protocol.DefaultConfig()
			c.HeartbeatSeconds = 5
			_ = json.NewEncoder(w).Encode(protocol.HeartbeatResponse{ServerTime: time.Now(), Config: c, Updates: map[string]string{"windows": offered.Load().(string)}})
		case protocol.PathMetrics:
			_ = json.NewEncoder(w).Encode(protocol.MetricsResponse{})
		case protocol.PathGoodbye:
			var g protocol.GoodbyeRequest
			_ = json.NewDecoder(r.Body).Decode(&g)
			received <- r.URL.Path + " " + g.Reason
			return
		}
		received <- r.URL.Path
	}))
	srv.StartTLS()
	defer srv.Close()
	der := srv.Certificate().Raw
	ca = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	sum := sha256.Sum256(der)
	key := protocol.EnrollmentKey{Token: "t", CAFingerprint: base64.RawURLEncoding.EncodeToString(sum[:])}

	wait := func(want string) {
		t.Helper()
		limit := time.After(150 * time.Second) // an update waits up to 2 minutes
		for {
			select {
			case got := <-received:
				if got == want {
					return
				}
			case <-limit:
				log, _ := os.ReadFile(filepath.Join(service.StateDir, "agent.log"))
				t.Fatalf("no %q from the service. Its journal:\n%s", want, log)
			}
		}
	}
	command := func(name string, args ...string) string {
		t.Helper()
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}

	exe := filepath.Join(t.TempDir(), "labpulse-agent.exe")
	// The programs trust a key made for this test only.
	public, private, _ := ed25519.GenerateKey(nil)
	dir := t.TempDir()
	keyFile, overlay := filepath.Join(dir, "public.key"), filepath.Join(dir, "overlay.json")
	embedded, _ := filepath.Abs("../../internal/agent/update/public.key")
	replace, _ := json.Marshal(map[string]map[string]string{"Replace": {embedded: keyFile}})
	if err := errors.Join(os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(public)), 0o600), os.WriteFile(overlay, replace, 0o600)); err != nil {
		t.Fatal(err)
	}
	build := func(to, version string) {
		t.Helper()
		command("go", "build", "-overlay", overlay, "-ldflags", "-X labpulse/internal/agent.Version="+version, "-o", to, ".")
	}
	build(exe, "0.7.0")
	defer func() { _ = exec.Command(exe, "uninstall").Run() }()
	for range 2 { // installing again must work too
		out := command(exe, "install", "-server", srv.URL, "-key", key.String(), "-code", "S1-PC07")
		if !strings.Contains(out, "S1-PC07") || strings.Contains(out, "Attention") {
			t.Errorf("install printed: %s", out)
		}
		wait(protocol.PathHeartbeat)
	}
	t.Log(command(exe, "status"))
	t.Log(command("tasklist", "/FI", "IMAGENAME eq labpulse-agent.exe"))

	acl := command("icacls", service.StateDir)
	t.Log(acl)
	if strings.Contains(acl, "Users") || !strings.Contains(acl, "SYSTEM") {
		t.Error("other users can open the state folder")
	}

	command("taskkill", "/F", "/IM", "labpulse-agent.exe")
	for len(received) > 0 {
		<-received
	}
	wait(protocol.PathHeartbeat) // started again by Windows

	// The server offers a signed version: the service replaces itself.
	build(newer, "0.7.1")
	program, err := os.ReadFile(newer)
	if err != nil {
		t.Fatal(err)
	}
	programSum := sha256.Sum256(program)
	m, err := protocol.SignManifest(protocol.Manifest{Version: "0.7.1", System: "windows", SHA256: hex.EncodeToString(programSum[:]), Bytes: int64(len(program))}, private)
	if err != nil {
		t.Fatal(err)
	}
	signed.Store(m)
	offered.Store("0.7.1")
	wait("version 0.7.1")
	if out := command(service.ProgramPath(), "version"); strings.TrimSpace(out) != "0.7.1" {
		t.Errorf("installed program: %s", out)
	}

	command("sc", "stop", service.Name)
	wait(protocol.PathGoodbye + " " + protocol.GoodbyeStop)

	command(exe, "uninstall")
	if _, err := os.Stat(service.StateDir); !os.IsNotExist(err) {
		t.Error("the state folder is still there")
	}
	if exec.Command("sc", "query", service.Name).Run() == nil {
		t.Error("the service is still there")
	}
}
