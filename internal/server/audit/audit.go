// Package audit records administration actions.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"labpulse/internal/server/audit/auditdb"
	"labpulse/internal/server/platform"
)

// Entry describes one action. Details must never contain a secret.
type Entry struct {
	Actor      *uuid.UUID
	Action     string
	TargetType string
	TargetID   string
	Details    map[string]any
}

// Log writes to the append-only audit_log table.
type Log struct {
	db    *platform.DB
	clock platform.Clock
}

// New builds a Log.
func New(db *platform.DB, clock platform.Clock) *Log { return &Log{db: db, clock: clock} }

// Record stores e in the transaction carried by ctx, so that an action and its
// trace are saved together or not at all.
func (l *Log) Record(ctx context.Context, e Entry) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	details, err := json.Marshal(e.Details)
	if err != nil {
		return err
	}
	err = auditdb.New(l.db.Conn(ctx)).InsertEntry(ctx, auditdb.InsertEntryParams{
		ID: id, At: l.clock.Now(), ActorID: e.Actor, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, Details: details,
	})
	if err != nil {
		return fmt.Errorf("audit %s: %w", e.Action, err)
	}
	return nil
}
