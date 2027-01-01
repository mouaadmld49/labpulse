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

	"labpulse/internal/protocol"
)

// TestAssistantOnWindows runs the real assistant with the real agent, on a
// disposable Windows (CI). Not at the same time as the test of cmd/agent.
func TestAssistantOnWindows(t *testing.T) {
	if os.Getenv("LABPULSE_SERVICE_TEST") == "" {
		t.Skip("changes the computer: set LABPULSE_SERVICE_TEST=1")
	}
	heartbeat := make(chan bool, 1)
	codes := make(chan string, 1)
	var ca []byte
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case protocol.PathCA:
			_, _ = w.Write(ca)
		case protocol.PathEnroll:
			var in protocol.EnrollRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			codes <- in.Code
			_ = json.NewEncoder(w).Encode(protocol.EnrollResponse{Secret: "s", ShortCode: "ABCDE", CodeAccepted: true})
		case protocol.PathHeartbeat:
			_ = json.NewEncoder(w).Encode(protocol.HeartbeatResponse{ServerTime: time.Now(), Config: protocol.DefaultConfig()})
			select {
			case heartbeat <- true:
			default:
			}
		case protocol.PathMetrics:
			_ = json.NewEncoder(w).Encode(protocol.MetricsResponse{})
		}
	}))
	srv.StartTLS()
	defer srv.Close()
	der := srv.Certificate().Raw
	ca = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	sum := sha256.Sum256(der)
	key := protocol.EnrollmentKey{Token: "t", CAFingerprint: base64.RawURLEncoding.EncodeToString(sum[:])}

	kit := filepath.Join(t.TempDir(), "clé USB") // a space and an accent
	build := func(to, from string) {
		t.Helper()
		if out, err := exec.Command("go", "build", "-o", to, from).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	assistant := filepath.Join(kit, "Installer-LabPulse.exe")
	build(assistant, ".")
	build(filepath.Join(kit, "agents", "windows", "labpulse-agent.exe"), "../agent")
	if err := (settings{Server: srv.URL, Key: key.String(), Room: "S1", Next: 7, Expires: time.Now().Add(time.Hour)}).save(kit); err != nil {
		t.Fatal(err)
	}
	play := func(answers string) string {
		t.Helper()
		c := exec.Command(assistant)
		c.Stdin = strings.NewReader(answers)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	t.Log(play("\n\n"))
	if code := <-codes; code != "S1-PC07" {
		t.Errorf("installed as %q", code)
	}
	select {
	case <-heartbeat:
	case <-time.After(40 * time.Second):
		t.Error("the agent does not report")
	}
	if n := loadSettings(kit).Next; n != 8 {
		t.Errorf("next computer: %d", n)
	}
	if out := play("\n1\n"); !strings.Contains(out, "S1-PC07") {
		t.Errorf("status: %s", out)
	}
	play("\n3\no\n")
	if _, err := os.Stat(installedAgent()); err == nil {
		t.Error("the agent is still there")
	}
}
