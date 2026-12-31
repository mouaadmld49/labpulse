package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"labpulse/internal/agent/buffer"
	"labpulse/internal/agent/transport"
	"labpulse/internal/protocol"
)

// Identity links this computer to one server. It is kept in the state folder,
// which only administrators can read.
type Identity struct {
	Server    string `json:"server"`
	CA        string `json:"ca,omitempty"`
	Secret    string `json:"secret"`
	ShortCode string `json:"shortCode"`
	Code      string `json:"code,omitempty"`
}

// ErrNotInstalled is returned when the computer has no identity. Messages shown
// to technicians are in French.
var ErrNotInstalled = errors.New("ce poste n'est relié à aucun serveur : utilise d'abord install")

const identityFile = "identity.json"

// Enroll exchanges an enrolment key for an identity.
func Enroll(ctx context.Context, server, key, code string) (Identity, error) {
	parsed, ok := protocol.ParseEnrollmentKey(key)
	if !ok {
		return Identity{}, errors.New("ce n'est pas une clé d'installation : elle commence par LP1")
	}
	id := Identity{Server: server}
	if parsed.CAFingerprint != "" {
		ca, err := transport.FetchCA(ctx, server, parsed.CAFingerprint)
		if err != nil {
			return Identity{}, err
		}
		id.CA = string(ca)
	}
	client, err := id.Client()
	if err != nil {
		return Identity{}, err
	}
	defer client.Close()
	system := "linux"
	if runtime.GOOS == "windows" {
		system = "windows"
	}
	var answer protocol.EnrollResponse
	err = client.Post(ctx, protocol.PathEnroll, protocol.EnrollRequest{Token: parsed.Token, OS: system, AgentVersion: Version, Code: code}, &answer)
	if err != nil {
		return Identity{}, err
	}
	id.Secret, id.ShortCode = answer.Secret, answer.ShortCode
	if answer.CodeAccepted {
		id.Code = code
	}
	return id, nil
}

// Client returns a connection to the server of this identity.
func (id Identity) Client() (*transport.Client, error) {
	return transport.NewClient(id.Server, id.Secret, []byte(id.CA))
}

// LoadIdentity reads the identity from the state folder.
func LoadIdentity(dir string) (Identity, error) {
	var id Identity
	data, err := os.ReadFile(filepath.Join(dir, identityFile)) //nolint:gosec // folder chosen by the program.
	if errors.Is(err, os.ErrNotExist) {
		return id, ErrNotInstalled
	}
	if err != nil {
		return id, err
	}
	return id, json.Unmarshal(data, &id)
}

// Save writes the identity.
func (id Identity) Save(dir string) error {
	data, err := json.Marshal(id) //nolint:gosec // written to the protected folder only.
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, identityFile), data, 0o600)
}

// OpenQueue opens the queue of the state folder.
func OpenQueue(dir string) (*buffer.Queue, error) {
	return buffer.Open(filepath.Join(dir, "queue.jsonl"), buffer.Capacity)
}
