package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case protocol.PathCA:
			_, _ = w.Write(ca)
			return
		case protocol.PathEnroll:
			_ = json.NewEncoder(w).Encode(protocol.EnrollResponse{Secret: "s", ShortCode: "ABCDE", CodeAccepted: true})
			return
		case protocol.PathHeartbeat:
			c := protocol.DefaultConfig()
			c.HeartbeatSeconds = 5
			_ = json.NewEncoder(w).Encode(protocol.HeartbeatResponse{ServerTime: time.Now(), Config: c})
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
		limit := time.After(40 * time.Second)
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
	command("go", "build", "-o", exe, ".")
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
