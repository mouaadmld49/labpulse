package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"

	"labpulse/internal/protocol"
)

func TestUpdatesAreOffered(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir)
	system := "linux"
	r := chi.NewRouter()
	s.Routes(r, func(h http.Handler) http.Handler { return h }, func(context.Context) (string, error) { return system, nil })
	ask := func(method, path string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, protocol.PathUpdate+path, nil))
		body, _ := io.ReadAll(w.Body)
		return w.Code, string(body)
	}
	if err := s.Refresh(t.Context()); err != nil || len(s.Available()) != 0 {
		t.Errorf("empty folder: %v, %v", s.Available(), err)
	}
	if code, _ := ask("POST", "/manifest"); code != 404 {
		t.Errorf("nothing to offer: %d", code)
	}

	_, private, _ := ed25519.GenerateKey(nil)
	signed, _ := protocol.SignManifest(protocol.Manifest{Version: "0.8.0", System: "linux"}, private)
	data, _ := json.Marshal(signed)
	if err := os.MkdirAll(filepath.Join(dir, "linux"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "linux", "manifest.json"), data, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "linux", "program"), []byte("program"), 0o600)
	if err := s.Refresh(t.Context()); err != nil || s.Available()["linux"] != "0.8.0" {
		t.Errorf("got %v, %v", s.Available(), err)
	}
	if code, body := ask("POST", "/program"); code != 200 || body != "program" {
		t.Errorf("program: %d %s", code, body)
	}
	var got protocol.SignedManifest
	if _, body := ask("POST", "/manifest"); json.Unmarshal([]byte(body), &got) != nil || string(got.Signature) != string(signed.Signature) {
		t.Error("the manifest was changed on the way")
	}
	system = "windows"
	if code, _ := ask("POST", "/program"); code != 404 {
		t.Errorf("Windows agent with only a Linux update: %d", code)
	}

	// A broken file must not stop the other system.
	_ = os.MkdirAll(filepath.Join(dir, "windows"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "windows", "manifest.json"), []byte("{"), 0o600)
	if err := s.Refresh(t.Context()); err == nil || s.Available()["linux"] != "0.8.0" || s.Available()["windows"] != "" {
		t.Errorf("got %v, %v", s.Available(), err)
	}
}
