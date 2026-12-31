package protocol

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// PathUpdate serves the signed agent for the system of the caller, followed by
// /manifest or /program.
const PathUpdate = "/api/agent/v1/update"

// MaxProgramBytes limits the size of an agent.
const MaxProgramBytes = 64 << 20

// Manifest describes one version of the agent for one system.
type Manifest struct {
	Version string `json:"version"`
	System  string `json:"system"` // windows or linux
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
}

// SignedManifest carries the exact bytes that were signed.
type SignedManifest struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
}

// signingContext stops a signature made for something else from being used here.
const signingContext = "labpulse agent manifest v1\n"

// SignManifest is used by cmd/release, on the developer's computer only.
func SignManifest(m Manifest, key ed25519.PrivateKey) (SignedManifest, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return SignedManifest{}, err
	}
	return SignedManifest{data, ed25519.Sign(key, append([]byte(signingContext), data...))}, nil
}

// Open checks the signature before reading anything.
func (s SignedManifest) Open(key ed25519.PublicKey) (Manifest, error) {
	var m Manifest
	if len(key) != ed25519.PublicKeySize {
		return m, errors.New("this agent has no key to check updates")
	}
	if !ed25519.Verify(key, append([]byte(signingContext), s.Manifest...), s.Signature) {
		return m, errors.New("the update is not signed by the maker of this agent")
	}
	return m, json.Unmarshal(s.Manifest, &m)
}

// ParseVersion reads "1.2.3". Anything else, such as "dev", is not a release.
func ParseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Newer tells whether candidate is a later release than current.
func Newer(candidate, current string) bool {
	a, ok1 := ParseVersion(candidate)
	b, ok2 := ParseVersion(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
