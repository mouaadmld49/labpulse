// Command simulator runs many real agents with invented measures. It is the only
// place in the project allowed to produce fake data.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"labpulse/internal/agent"
	"labpulse/internal/protocol"
)

const scenarios = "normal, overheat, memory, disk-full, smart-failure, hardware-change, room-outage, wrong-clock, all"

type options struct {
	server, key, scenario, state string
	devices, rooms               int
	duration                     time.Duration
	outageAfter, outageFor       time.Duration
	verbose                      bool
}

func main() {
	var o options
	flag.StringVar(&o.server, "server", "https://localhost:8443", "server address")
	flag.StringVar(&o.key, "key", "", "enrolment key, needed for computers that do not exist yet")
	flag.StringVar(&o.scenario, "scenario", "normal", scenarios)
	flag.StringVar(&o.state, "state", "bin/simulator-state", "folder that keeps the fake computers between runs")
	flag.IntVar(&o.devices, "devices", 100, "number of computers")
	flag.IntVar(&o.rooms, "rooms", 4, "number of rooms")
	flag.DurationVar(&o.duration, "duration", 0, "stop after this time (0: until Ctrl+C)")
	flag.DurationVar(&o.outageAfter, "outage-after", time.Minute, "room-outage: when room 1 loses power")
	flag.DurationVar(&o.outageFor, "outage-for", 3*time.Minute, "room-outage: for how long")
	flag.BoolVar(&o.verbose, "verbose", false, "print what each agent logs")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1) //nolint:gocritic // nothing else to release.
	}
}

type computer struct {
	id    agent.Identity
	dir   string
	fake  *fakeSource
	now   func() time.Time
	room  int
	index int
}

func run(ctx context.Context, o options) error {
	if o.devices < 1 || o.rooms < 1 || o.rooms > o.devices {
		return errors.New("wrong number of computers or rooms")
	}
	computers := make([]*computer, o.devices)
	for i := range computers {
		c := &computer{room: i%o.rooms + 1, index: i/o.rooms + 1, fake: newFakeSource(uint64(i)), now: time.Now} //nolint:gosec // positive.
		c.dir = filepath.Join(o.state, fmt.Sprintf("%04d", i))
		if err := applyScenario(c, o.scenario); err != nil {
			return err
		}
		computers[i] = c
	}
	created, err := enrollAll(ctx, o, computers)
	if err != nil {
		return err
	}
	fmt.Printf("%d computers in %d rooms (%d new), scenario %s\n", o.devices, o.rooms, created, o.scenario)

	runCtx := ctx
	if o.duration > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, o.duration)
		defer cancel()
	}
	stats := &latencies{byPath: map[string][]time.Duration{}, running: runCtx}
	outage := o.scenario == "room-outage" || o.scenario == "all"
	var wg sync.WaitGroup
	for _, c := range computers {
		wg.Go(func() {
			if outage && c.room == 1 {
				first, cut := context.WithTimeout(runCtx, o.outageAfter)
				c.live(first, o, stats, func() string {
					if runCtx.Err() == nil {
						return "" // power cut: no goodbye
					}
					return protocol.GoodbyeStop
				})
				cut()
				select {
				case <-runCtx.Done():
					return
				case <-time.After(o.outageFor):
				}
			}
			c.live(runCtx, o, stats, func() string { return protocol.GoodbyeStop })
		})
	}
	wg.Wait()
	stats.print(os.Stdout)
	return nil
}

func (c *computer) live(ctx context.Context, o options, stats *latencies, reason func() string) {
	client, err := c.id.Client()
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		return
	}
	client.Observe = stats.add
	queue, err := agent.OpenQueue(c.dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	log := slog.New(slog.DiscardHandler)
	if o.verbose {
		log = slog.New(slog.NewTextHandler(os.Stderr, nil)).With("room", c.room, "pc", c.index)
	}
	agent.New(client, c.fake, queue, c.now, log).Run(ctx, nil, reason)
}

// enrollAll gives an identity to the computers that have none for this server.
func enrollAll(ctx context.Context, o options, computers []*computer) (created int, err error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 16)
	for _, c := range computers {
		id, loadErr := agent.LoadIdentity(c.dir)
		if loadErr == nil && id.Server == o.server {
			c.id = id
			continue
		}
		if o.key == "" {
			return 0, errors.New("new computers need -key: see `server enroll-token`")
		}
		created++
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			e := os.MkdirAll(c.dir, 0o700)
			if e == nil {
				c.id, e = agent.Enroll(ctx, o.server, o.key, fmt.Sprintf("SIM%d-PC%02d", c.room, c.index))
			}
			if e == nil {
				e = c.id.Save(c.dir)
			}
			if e != nil {
				mu.Lock()
				err = e
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return created, err
}

type latencies struct {
	running context.Context //nolint:containedctx // tells the normal rhythm from the final rush.

	mu     sync.Mutex
	byPath map[string][]time.Duration
	failed int
	last   string
}

func (l *latencies) add(path string, d time.Duration, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.failed++
		l.last = err.Error()
		return
	}
	if l.running.Err() != nil { // every computer stops at the same moment
		path += " (mass stop)"
	}
	l.byPath[path] = append(l.byPath[path], d)
}

func (l *latencies) print(w io.Writer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	paths := make([]string, 0, len(l.byPath))
	for p := range l.byPath {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	_, _ = fmt.Fprintf(w, "%-40s %8s %8s %8s %8s %8s\n", "message", "count", "p50", "p95", "p99", "max")
	for _, p := range paths {
		d := l.byPath[p]
		slices.Sort(d)
		at := func(q float64) string { return d[int(q*float64(len(d)-1))].Round(100 * time.Microsecond).String() }
		_, _ = fmt.Fprintf(w, "%-40s %8d %8s %8s %8s %8s\n", p, len(d), at(.5), at(.95), at(.99), at(1))
	}
	_, _ = fmt.Fprintf(w, "failed: %d %s\n", l.failed, l.last)
}
