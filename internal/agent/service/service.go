// Package service runs the agent under the control of the operating system.
package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"labpulse/internal/agent"
)

// Name of the service on every system.
const Name = "labpulse-agent"

// Main is the work of the service. reason tells why it stops.
type Main func(ctx context.Context, power <-chan agent.PowerEvent, reason func() string)

// InstalledVersion asks the installed program for its version, or returns "".
func InstalledVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, programPath(), "version").Output() //nolint:gosec // our own program.
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Log writes the result of a silent installation, which nobody watches. It
// returns err, for the exit status.
func Log(name string, err error) error {
	result := "ok"
	if err != nil {
		result = err.Error()
	}
	line := fmt.Sprintf("%s version %s: %s\n", time.Now().Format(time.RFC3339), agent.Version, result)
	_ = os.WriteFile(filepath.Join(StateDir, name), []byte(line), 0o600)
	return err
}
