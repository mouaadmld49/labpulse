// Package protocol defines every message exchanged by the agent and the server.
//
// Privacy: a field may only be added here after it is added to the allowed list
// in protocol_test.go and explained in docs/PRIVACY.md.
package protocol

import (
	"math"
	"strings"
	"time"
)

// Paths of the agent API.
const (
	PathEnroll    = "/api/agent/v1/enroll"
	PathHeartbeat = "/api/agent/v1/heartbeat"
	PathMetrics   = "/api/agent/v1/metrics"
	PathInventory = "/api/agent/v1/inventory"
	PathGoodbye   = "/api/agent/v1/goodbye"
	// PathCA serves the server's own certificate authority.
	PathCA = "/ca.crt"
)

// MaxMinutes is the largest number of minutes in one MetricsRequest.
const MaxMinutes = 60

// EnrollRequest exchanges an enrolment token for a personal secret.
type EnrollRequest struct {
	Token        string `json:"token"`
	OS           string `json:"os"` // windows or linux
	AgentVersion string `json:"agentVersion"`
	// Code is the label chosen by the technician, such as S1-PC07. Optional.
	Code string `json:"code,omitempty"`
}

// EnrollResponse gives the agent its identity.
type EnrollResponse struct {
	Secret string `json:"secret"`
	// ShortCode helps to find the computer among those waiting for a place.
	ShortCode string `json:"shortCode"`
	// CodeAccepted is false when another computer already has the requested code.
	CodeAccepted bool `json:"codeAccepted"`
}

// HeartbeatRequest says that the computer is on, with its present load.
type HeartbeatRequest struct {
	// InstanceID is drawn at each start of the agent. Two computers sharing one
	// identity (disk cloning) are found because their instances alternate.
	InstanceID   string    `json:"instanceId"`
	AgentVersion string    `json:"agentVersion"`
	SentAt       time.Time `json:"sentAt"`
	CPU          *float64  `json:"cpu,omitempty"`         // percent
	RAM          *float64  `json:"ram,omitempty"`         // percent
	Temperature  *float64  `json:"temperature,omitempty"` // Celsius
}

// HeartbeatResponse gives the server's time and the agent's settings.
type HeartbeatResponse struct {
	ServerTime time.Time `json:"serverTime"`
	Config     Config    `json:"config"`
	// Updates gives the version offered for each system. It is only a hint: the
	// agent believes the signed manifest, never this.
	Updates map[string]string `json:"updates,omitempty"`
}

// Config is the closed list of what the server may change on an agent.
type Config struct {
	HeartbeatSeconds int  `json:"heartbeatSeconds"`
	DiskSeconds      int  `json:"diskSeconds"`
	SmartHours       int  `json:"smartHours"`
	InventoryHours   int  `json:"inventoryHours"`
	Temperature      bool `json:"temperature"`
	Smart            bool `json:"smart"`
}

// DefaultConfig follows section 6 of the specification.
func DefaultConfig() Config {
	return Config{HeartbeatSeconds: 10, DiskSeconds: 300, SmartHours: 6, InventoryHours: 24, Temperature: true, Smart: true}
}

// Clamp keeps every value in a safe range, whatever the server sent.
func (c Config) Clamp() Config {
	c.HeartbeatSeconds = min(max(c.HeartbeatSeconds, 5), 60)
	c.DiskSeconds = min(max(c.DiskSeconds, 60), 3600)
	c.SmartHours = min(max(c.SmartHours, 1), 168)
	c.InventoryHours = min(max(c.InventoryHours, 1), 168)
	return c
}

// Stat summarizes the samples of one minute.
type Stat struct {
	Min float64 `json:"min"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

// Volume is the space of one fixed volume.
type Volume struct {
	Name       string `json:"name"` // "C:" or a usual mount point such as "/"
	TotalBytes int64  `json:"totalBytes"`
	UsedBytes  int64  `json:"usedBytes"`
}

// DiskHealth is the SMART verdict of one disk.
type DiskHealth struct {
	Fingerprint string `json:"fingerprint"`
	Model       string `json:"model"`
	Passed      bool   `json:"passed"`
}

// Minute is one summary. A nil Stat means "not available", never zero.
type Minute struct {
	// Start is set once, in server time, so that a resend has the same key.
	Start       time.Time    `json:"start"`
	Samples     int          `json:"samples"`
	CPU         *Stat        `json:"cpu,omitempty"`
	RAM         *Stat        `json:"ram,omitempty"`
	Temperature *Stat        `json:"temperature,omitempty"`
	Volumes     []Volume     `json:"volumes,omitempty"`
	Disks       []DiskHealth `json:"disks,omitempty"`
}

// MetricsRequest carries one minute, or more after an interruption.
type MetricsRequest struct {
	Minutes []Minute `json:"minutes"`
}

// MetricsResponse tells how many minutes were refused because they make no sense.
// The agent must not send them again.
type MetricsResponse struct {
	Rejected int `json:"rejected"`
}

// Component is one piece of hardware.
type Component struct {
	Kind  string `json:"kind"` // cpu, board, memory, disk, gpu
	Model string `json:"model"`
	// Bytes is the size of a memory module or disk.
	Bytes int64 `json:"bytes,omitempty"`
	// Fingerprint is a SHA-256. It reveals a replacement without sending the
	// serial number.
	Fingerprint string `json:"fingerprint"`
}

// InventoryRequest lists the internal hardware, without USB devices.
type InventoryRequest struct {
	Components []Component `json:"components"`
}

// Goodbye reasons.
const (
	GoodbyeShutdown = "shutdown"
	GoodbyeSuspend  = "suspend"
	GoodbyeStop     = "stop"
)

// GoodbyeRequest announces that silence is expected.
type GoodbyeRequest struct {
	InstanceID string `json:"instanceId"`
	Reason     string `json:"reason"`
}

// Valid tells whether s can be stored: finite, ordered and within bounds.
func (s *Stat) Valid(low, high float64) bool {
	return s == nil || (!math.IsNaN(s.Min) && !math.IsNaN(s.Avg) && !math.IsNaN(s.Max) &&
		low <= s.Min && s.Min <= s.Avg && s.Avg <= s.Max && s.Max <= high)
}

// EnrollmentKey is what an administrator copies to a computer: the token and,
// when the server has its own certificate authority, that authority's SHA-256.
type EnrollmentKey struct{ Token, CAFingerprint string }

const keyPrefix = "LP1."

func (k EnrollmentKey) String() string { return keyPrefix + k.Token + "." + k.CAFingerprint }

// ParseEnrollmentKey reads the text made by String.
func ParseEnrollmentKey(s string) (EnrollmentKey, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(s), keyPrefix)
	token, ca, ok2 := strings.Cut(rest, ".")
	return EnrollmentKey{token, ca}, ok && ok2 && token != ""
}
