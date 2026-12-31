// Package agent measures one computer and reports to the server.
package agent

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/agent/buffer"
	"labpulse/internal/agent/collector"
	"labpulse/internal/agent/transport"
	"labpulse/internal/protocol"
)

// Version is set at build time.
var Version = "dev"

// PowerEvent is a change announced by the operating system.
type PowerEvent int

// Power events.
const (
	Suspend PowerEvent = iota
	Resume
)

// confirmAfter is the time between the first inventory and its confirmation.
const confirmAfter = 10 * time.Minute

// refusedPause slows down an agent that the server does not know any more.
const refusedPause = 5 * time.Minute

// Agent is one running agent.
type Agent struct {
	client *transport.Client
	source collector.Source
	queue  *buffer.Queue
	now    func() time.Time // local clock, possibly wrong
	log    *slog.Logger

	instance  string
	latest    chan collector.Reading
	queued    chan struct{}
	inventory chan struct{}

	updater   Updater // nil: this agent never replaces itself
	system    string
	offers    chan string
	spread    time.Duration
	confirmed sync.Once

	// sending keeps heartbeats and the goodbye in order.
	sending sync.Mutex

	mu      sync.Mutex
	config  protocol.Config
	clock   serverClock
	held    []protocol.Minute // closed before the server's time was known
	disks   []protocol.DiskHealth
	paused  bool
	refused time.Time
}

// New builds an agent. now is the computer's clock.
func New(client *transport.Client, source collector.Source, queue *buffer.Queue, now func() time.Time, log *slog.Logger) *Agent {
	return &Agent{
		client: client, source: source, queue: queue, now: now, log: log,
		instance: uuid.NewString(), config: protocol.DefaultConfig(),
		latest: make(chan collector.Reading, 1), queued: make(chan struct{}, 1),
		inventory: make(chan struct{}, 1), offers: make(chan string, 1), spread: updateSpread,
	}
}

// Run works until ctx ends, then announces the stop. reason is asked at that
// moment; an empty reason means no announcement, as in a power cut.
func (a *Agent) Run(ctx context.Context, power <-chan PowerEvent, reason func() string) {
	asked := ctx
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var wg sync.WaitGroup
	if a.updater != nil {
		wg.Go(func() { a.updates(ctx, stop) })
	}
	wg.Go(func() { a.heartbeats(ctx) })
	wg.Go(func() { a.deliveries(ctx) })
	wg.Go(func() { a.inventories(ctx) })
	wg.Go(func() { a.smartChecks(ctx) })
	notify(a.queued) // minutes left by the previous run
	a.measure(ctx, power)
	wg.Wait()

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	defer a.client.Close()
	if asked.Err() == nil {
		return // replaced: the new version comes in a few seconds
	}
	if why := reason(); why != "" {
		a.goodbye(stopCtx, why)
		_, _ = a.deliver(stopCtx)
	}
}

// measure is the main loop: one reading per interval.
func (a *Agent) measure(ctx context.Context, power <-chan PowerEvent) {
	var minute aggregator
	var volumes []protocol.Volume
	var volumesAt time.Time
	// A random first wait spreads the computers of a room over the interval.
	wait := time.Duration(rand.Int64N(int64(a.settings().HeartbeatSeconds) * int64(time.Second))) //nolint:gosec // spreading load needs no secrecy.
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			a.finish(minute.close(), volumes)
			a.keepHeld()
			return
		case event := <-power:
			a.onPower(ctx, event)
		case <-timer.C:
			cfg := a.settings()
			timer.Reset(time.Duration(cfg.HeartbeatSeconds) * time.Second)
			reading := a.source.Read(cfg.Temperature)
			if volumesAt.IsZero() || time.Since(volumesAt) >= time.Duration(cfg.DiskSeconds)*time.Second {
				volumes, volumesAt = a.source.Volumes(), time.Now()
			}
			if closed := minute.add(a.now(), reading); closed != nil {
				a.finish(closed, volumes)
				volumes = nil
			}
			// Only the newest reading matters.
			select {
			case <-a.latest:
			default:
			}
			a.latest <- reading
		}
	}
}

func (a *Agent) onPower(ctx context.Context, event PowerEvent) {
	a.mu.Lock()
	a.paused = event == Suspend
	a.mu.Unlock()
	if event == Suspend {
		stopCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		a.goodbye(stopCtx, protocol.GoodbyeSuspend)
		return
	}
	// With "fast startup", Windows wakes up here instead of starting: somebody
	// may have opened the computer in between.
	a.client.Close()
	notify(a.inventory)
	notify(a.queued)
}

// finish names a closed minute and queues it, or holds it until the server's
// time is known.
func (a *Agent) finish(m *protocol.Minute, volumes []protocol.Volume) {
	if m == nil {
		return
	}
	m.Volumes = volumes
	a.mu.Lock()
	m.Disks, a.disks = a.disks, nil
	if !a.clock.known {
		a.held = append(a.held, *m)
		a.held = a.held[max(0, len(a.held)-buffer.Capacity):]
		a.mu.Unlock()
		return
	}
	m.Start = a.clock.name(m.Start)
	a.mu.Unlock()
	a.push(*m)
}

// keepHeld names and queues the held minutes. When the agent stops before it
// could reach the server, the local time is used: the server refuses impossible
// dates.
func (a *Agent) keepHeld() {
	a.mu.Lock()
	held := a.held
	a.held = nil
	for i := range held {
		held[i].Start = a.clock.name(held[i].Start)
	}
	a.mu.Unlock()
	for _, m := range held {
		a.push(m)
	}
}

func (a *Agent) push(m protocol.Minute) {
	if err := a.queue.Push(m); err != nil {
		a.log.Error("cannot write the queue", "error", err)
	}
	notify(a.queued)
}

func (a *Agent) heartbeats(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case reading := <-a.latest:
			a.heartbeat(ctx, reading)
		}
	}
}

// heartbeat has no growing wait: the server must see a computer come back at
// once, and the random phase already spreads the load.
func (a *Agent) heartbeat(ctx context.Context, r collector.Reading) {
	a.sending.Lock()
	defer a.sending.Unlock()
	a.mu.Lock()
	skip := a.paused || (!a.refused.IsZero() && time.Since(a.refused) < refusedPause)
	a.mu.Unlock()
	if skip {
		return
	}
	sent := a.now()
	var answer protocol.HeartbeatResponse
	err := a.client.Post(ctx, protocol.PathHeartbeat, protocol.HeartbeatRequest{
		InstanceID: a.instance, AgentVersion: Version, SentAt: sent.Round(0).UTC(),
		CPU: r.CPU, RAM: r.RAM, Temperature: r.Temperature,
	}, &answer)
	first := false
	if err == nil {
		a.reached(answer)
	}
	a.mu.Lock()
	defer func() {
		a.mu.Unlock()
		if first {
			a.keepHeld()
		}
	}()
	a.refused = time.Time{}
	if transport.Unauthorized(err) {
		a.refused = time.Now()
		a.log.Error("the server refuses this agent: install it again with a new key")
	}
	if err != nil {
		if ctx.Err() == nil {
			a.log.Warn("heartbeat failed", "error", err)
		}
		return
	}
	a.config = answer.Config.Clamp()
	first = !a.clock.known
	a.clock.update(answer.ServerTime, sent, a.now())
}

func (a *Agent) goodbye(ctx context.Context, reason string) {
	a.sending.Lock()
	defer a.sending.Unlock()
	if err := a.client.Post(ctx, protocol.PathGoodbye, protocol.GoodbyeRequest{InstanceID: a.instance, Reason: reason}, nil); err != nil {
		a.log.Warn("goodbye not delivered", "error", err)
	}
}

// deliveries sends the queue, oldest first.
func (a *Agent) deliveries(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.queued:
		}
		a.retry(ctx, "metrics", a.deliver)
	}
}

// deliver sends one group. more tells whether the queue is not empty yet.
func (a *Agent) deliver(ctx context.Context) (more bool, err error) {
	minutes := a.queue.Peek(protocol.MaxMinutes)
	if len(minutes) == 0 {
		return false, nil
	}
	var answer protocol.MetricsResponse
	err = a.client.Post(ctx, protocol.PathMetrics, protocol.MetricsRequest{Minutes: minutes}, &answer)
	if err != nil && !transport.Permanent(err) {
		return true, err
	}
	if err != nil || answer.Rejected > 0 {
		a.log.Error("the server refused some minutes", "count", len(minutes), "rejected", answer.Rejected, "error", err)
	}
	if err := a.queue.Confirm(minutes); err != nil {
		a.log.Error("cannot write the queue", "error", err)
	}
	return a.queue.Len() > 0, nil
}

// retry repeats send until it has nothing more to do, waiting longer and longer
// after each failure.
func (a *Agent) retry(ctx context.Context, what string, send func(context.Context) (bool, error)) {
	attempt := 0
	for ctx.Err() == nil {
		more, err := send(ctx)
		if err == nil {
			if !more {
				return
			}
			attempt = 0
			continue
		}
		wait := transport.RandomBackoff(attempt)
		attempt++
		a.log.Warn("will try again", "what", what, "wait", wait.Round(time.Second), "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

func (a *Agent) inventories(ctx context.Context) {
	// The second inventory comes early: the server only believes a change that it
	// has seen twice.
	confirm := true
	for {
		request := protocol.InventoryRequest{Components: a.source.Components()}
		if len(request.Components) > 0 {
			a.retry(ctx, "inventory", func(ctx context.Context) (bool, error) {
				err := a.client.Post(ctx, protocol.PathInventory, request, nil)
				if transport.Permanent(err) {
					a.log.Error("inventory refused", "error", err)
					err = nil
				}
				return false, err
			})
		}
		wait := time.Duration(a.settings().InventoryHours) * time.Hour
		if confirm {
			wait, confirm = confirmAfter, false
		}
		if !pause(ctx, wait, a.inventory, &confirm) { // true again after a wake-up
			return
		}
	}
}

func (a *Agent) smartChecks(ctx context.Context) {
	for {
		if a.settings().Smart {
			if disks := a.source.DiskHealth(ctx); len(disks) > 0 {
				a.mu.Lock()
				a.disks = disks
				a.mu.Unlock()
			}
		}
		if !pause(ctx, time.Duration(a.settings().SmartHours)*time.Hour, nil, nil) {
			return
		}
	}
}

func (a *Agent) settings() protocol.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.config
}

// pause waits for d or for wake, and then sets woken. It returns false when ctx ends.
func pause(ctx context.Context, d time.Duration, wake <-chan struct{}, woken *bool) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
	case <-wake:
		*woken = true
	}
	return true
}

func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}
