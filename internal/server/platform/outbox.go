package platform

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// Event is something that happened and that other modules want to know.
type Event struct {
	Type    string
	Payload json.RawMessage
}

// Outbox delivers events at least once, even if the server stops just after the
// change that produced them. Handlers must accept to see an event twice.
type Outbox struct {
	db       *DB
	clock    Clock
	handlers []func(context.Context, Event) error
}

// NewOutbox builds an outbox.
func NewOutbox(db *DB, clock Clock) *Outbox { return &Outbox{db: db, clock: clock} }

// Handle registers a handler, before Deliver is used.
func (o *Outbox) Handle(h func(context.Context, Event) error) { o.handlers = append(o.handlers, h) }

// Publish writes an event in the transaction carried by ctx.
func (o *Outbox) Publish(ctx context.Context, kind string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = o.db.Conn(ctx).Exec(ctx, `INSERT INTO outbox (type, payload, created_at) VALUES ($1, $2, $3)`, kind, data, o.clock.Now())
	return err
}

// Deliver gives the waiting events to the handlers, in order. It stops at the
// first failure, to try again later.
func (o *Outbox) Deliver(ctx context.Context) (int, error) {
	rows, err := o.db.Conn(ctx).Query(ctx, `SELECT id, type, payload FROM outbox WHERE sent_at IS NULL ORDER BY id LIMIT 500`)
	if err != nil {
		return 0, err
	}
	type waiting struct {
		ID      int64
		Type    string
		Payload []byte
	}
	events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[waiting])
	if err != nil {
		return 0, err
	}
	for i, e := range events {
		for _, handle := range o.handlers {
			if err := handle(ctx, Event{e.Type, e.Payload}); err != nil {
				return i, err
			}
		}
		if _, err := o.db.Conn(ctx).Exec(ctx, `UPDATE outbox SET sent_at = $2 WHERE id = $1`, e.ID, o.clock.Now()); err != nil {
			return i, err
		}
	}
	return len(events), nil
}

// Clean deletes the events delivered more than a week ago.
func (o *Outbox) Clean(ctx context.Context) error {
	tag, err := o.db.Conn(ctx).Exec(ctx, `DELETE FROM outbox WHERE sent_at < $1`, o.clock.Now().Add(-7*24*time.Hour))
	if err == nil && tag.RowsAffected() > 0 {
		slog.InfoContext(ctx, "old events deleted", "count", tag.RowsAffected())
	}
	return err
}
