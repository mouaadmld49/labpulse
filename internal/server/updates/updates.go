// Package updates offers signed agents to the computers. It cannot make one: the
// signing key is not on the server.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"labpulse/internal/protocol"
	"labpulse/internal/server/platform"
)

// Service reads the folder filled by "release sign".
type Service struct {
	dir string

	mu       sync.RWMutex
	versions map[string]string // by system
}

var systems = []string{"windows", "linux"}

// NewService builds the service. An empty dir means no updates.
func NewService(dir string) *Service { return &Service{dir: dir, versions: map[string]string{}} }

// Refresh looks for new files, so that an update needs no restart.
func (s *Service) Refresh(context.Context) error {
	found := map[string]string{}
	var problems error
	for _, system := range systems {
		if s.dir == "" {
			break
		}
		signed, err := s.manifest(system)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var m protocol.Manifest
		if err == nil {
			// Not verified here: only the agents have to trust it.
			err = json.Unmarshal(signed.Manifest, &m)
		}
		if err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		found[system] = m.Version
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.versions = found
	return problems
}

func (s *Service) manifest(system string) (protocol.SignedManifest, error) {
	var signed protocol.SignedManifest
	data, err := os.ReadFile(filepath.Join(s.dir, system, "manifest.json")) //nolint:gosec // system is one of systems.
	if err != nil {
		return signed, err
	}
	return signed, json.Unmarshal(data, &signed)
}

// Available returns the offered versions, by system.
func (s *Service) Available() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.versions // replaced, never changed
}

// Routes registers the agent routes. system finds the system of the caller.
func (s *Service) Routes(r chi.Router, agents func(http.Handler) http.Handler, system func(context.Context) (string, error)) {
	known := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		name, err := system(r.Context())
		if err != nil {
			platform.WriteInternalError(w, r, err)
			return "", false
		}
		if _, ok := s.Available()[name]; !ok {
			platform.WriteProblem(w, http.StatusNotFound, "no_update", "")
			return "", false
		}
		return name, true
	}
	r.With(agents).Post(protocol.PathUpdate+"/manifest", func(w http.ResponseWriter, r *http.Request) {
		name, ok := known(w, r)
		if !ok {
			return
		}
		signed, err := s.manifest(name)
		if err != nil {
			platform.WriteInternalError(w, r, err)
			return
		}
		platform.WriteJSON(w, http.StatusOK, signed)
	})
	r.With(agents).Post(protocol.PathUpdate+"/program", func(w http.ResponseWriter, r *http.Request) {
		name, ok := known(w, r)
		if !ok {
			return
		}
		// Several megabytes on a weak Wi-Fi.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, filepath.Join(s.dir, name, "program")) // name is one of systems
	})
}
