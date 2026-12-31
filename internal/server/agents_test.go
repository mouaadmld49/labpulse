package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/devices"
)

// pc behaves like one agent, without its loops.
type pc struct {
	t        *testing.T
	env      *env
	secret   string
	instance string
}

func setupAgents(t *testing.T) *env {
	t.Helper()
	e := setup(t)
	if err := e.app.Ingest.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { e.app.Devices.Run(ctx) })
	wg.Go(func() { e.app.Ingest.Run(ctx) })
	t.Cleanup(func() { cancel(); wg.Wait() })
	return e
}

func (p *pc) post(path string, in, out any, want int) {
	p.t.Helper()
	body, _ := json.Marshal(in)
	req, _ := http.NewRequestWithContext(p.t.Context(), "POST", p.env.url+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Error(err)
		return
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != want {
		p.t.Errorf("%s: status %d, want %d", path, res.StatusCode, want)
	}
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
}

func (e *env) token(t *testing.T, uses int) string {
	t.Helper()
	token, err := e.app.Devices.CreateToken(t.Context(), nil, uses)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (e *env) pc(t *testing.T) *pc { t.Helper(); return e.pcWithCode(t, "S1-PC01") }

func (e *env) pcWithCode(t *testing.T, code string) *pc {
	t.Helper()
	p := &pc{t: t, env: e, instance: uuid.NewString()}
	var out protocol.EnrollResponse
	p.post(protocol.PathEnroll, protocol.EnrollRequest{Token: e.token(t, 1), OS: "windows", AgentVersion: "1", Code: code}, &out, 201)
	p.secret = out.Secret
	return p
}

func (p *pc) heartbeat() protocol.HeartbeatResponse {
	p.t.Helper()
	var out protocol.HeartbeatResponse
	cpu := 12.0
	p.post(protocol.PathHeartbeat, protocol.HeartbeatRequest{InstanceID: p.instance, AgentVersion: "1", SentAt: p.env.clock.Now(), CPU: &cpu}, &out, 200)
	return out
}

func (p *pc) send(minutes ...protocol.Minute) int {
	p.t.Helper()
	var out protocol.MetricsResponse
	p.post(protocol.PathMetrics, protocol.MetricsRequest{Minutes: minutes}, &out, 200)
	return out.Rejected
}

func (e *env) devices(t *testing.T) []devices.Device {
	t.Helper()
	list, err := e.app.Devices.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (e *env) value(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var out *string
	if err := e.db.Conn(t.Context()).QueryRow(t.Context(), "SELECT ("+sql+")::text", args...).Scan(&out); err != nil {
		t.Fatal(err)
	}
	if out == nil {
		return "null"
	}
	return *out
}

func stat(low, avg, high float64) *protocol.Stat {
	return &protocol.Stat{Min: low, Avg: avg, Max: high}
}

func TestAgentRoutesNeedASecret(t *testing.T) {
	e := setupAgents(t)
	visitor := &pc{t: t, env: e, secret: "wrong"}
	seen := 0
	err := chi.Walk(e.app.Handler, func(_, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/agent/") && route != protocol.PathEnroll {
			seen++
			visitor.post(route, struct{}{}, nil, 401)
		}
		return nil
	})
	if err != nil || seen != 4 {
		t.Errorf("%d routes checked, %v", seen, err)
	}
	visitor.post(protocol.PathEnroll, protocol.EnrollRequest{Token: "wrong", OS: "linux", AgentVersion: "1"}, nil, 403)
}

func TestEnrolment(t *testing.T) {
	e := setupAgents(t)
	if _, err := e.app.Devices.AddRoom(t.Context(), nil, devices.Room{Code: "s1", Name: "Salle 1", Columns: 4, Rows: 2}); err != nil {
		t.Fatal(err)
	}
	p := &pc{t: t, env: e}
	token := e.token(t, 3)
	enroll := func(code string, want int) (out protocol.EnrollResponse) {
		t.Helper()
		p.post(protocol.PathEnroll, protocol.EnrollRequest{Token: token, OS: "linux", AgentVersion: "1", Code: code}, &out, want)
		return out
	}
	enroll("PC de Karim", 422) // must not use up the token
	first := enroll("s1-pc07", 201)
	second := enroll("S1-PC07", 201)
	if !first.CodeAccepted || second.CodeAccepted || first.Secret == second.Secret || len(second.ShortCode) != 5 {
		t.Errorf("got %+v and %+v", first, second)
	}
	if got := e.value(t, `SELECT r.name FROM devices d JOIN rooms r ON r.id = d.room_id WHERE d.code = 'S1-PC07'`); got != "Salle 1" {
		t.Errorf("room %s", got)
	}
	enroll("", 201)
	enroll("", 403) // three uses at most
	token = e.token(t, 5)
	e.clock.Advance(devices.TokenLifetime)
	enroll("", 403) // expired

	if got := e.value(t, `SELECT count(*) FROM agent_credentials WHERE encode(secret_hash, 'escape') LIKE '%' || $1 || '%'`, first.Secret); got != "0" {
		t.Error("secret stored in clear")
	}
	p.secret, p.instance = first.Secret, uuid.NewString()
	p.heartbeat()
	if err := e.app.Devices.Revoke(t.Context(), "S1-PC07"); err != nil {
		t.Fatal(err)
	}
	p.post(protocol.PathHeartbeat, protocol.HeartbeatRequest{}, nil, 401)
}

func TestTokenUsesUnderRace(t *testing.T) {
	e := setupAgents(t)
	token := e.token(t, 3)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			_, _ = e.app.Devices.Enroll(context.Background(), protocol.EnrollRequest{Token: token, OS: "linux"})
		})
	}
	wg.Wait()
	if n := len(e.devices(t)); n != 3 {
		t.Errorf("%d computers enrolled with a token for 3", n)
	}
}

func TestPresence(t *testing.T) {
	e := setupAgents(t)
	p := e.pc(t)
	if d := e.devices(t)[0]; d.LastSeenAt != nil || d.CPU != nil {
		t.Errorf("before any contact: %+v", d)
	}
	if out := p.heartbeat(); !out.ServerTime.Equal(e.clock.Now()) || out.Config != protocol.DefaultConfig() {
		t.Errorf("got %+v", out)
	}
	d := e.devices(t)[0]
	if !d.LastSeenAt.Equal(e.clock.Now()) || *d.CPU != 12 || d.RAM != nil {
		t.Errorf("got %+v", d)
	}
	p.post(protocol.PathGoodbye, protocol.GoodbyeRequest{InstanceID: p.instance, Reason: "shutdown"}, nil, 204)
	if d := e.devices(t)[0]; d.GoodbyeReason != "shutdown" {
		t.Errorf("got %+v", d)
	}
	p.post(protocol.PathGoodbye, protocol.GoodbyeRequest{InstanceID: p.instance, Reason: "holiday"}, nil, 422)
	p.heartbeat()
	if d := e.devices(t)[0]; d.GoodbyeReason != "" {
		t.Error("a computer that is back is not stopped any more")
	}
	late := e.clock.Now().AddDate(-3, 0, 0)
	p.post(protocol.PathHeartbeat, protocol.HeartbeatRequest{InstanceID: p.instance, AgentVersion: "1", SentAt: late}, nil, 200)
	if d := e.devices(t)[0]; d.ClockOffset != late.Sub(e.clock.Now()) {
		t.Errorf("clock offset %v", d.ClockOffset)
	}
}

func TestClonedComputersAreFound(t *testing.T) {
	e := setupAgents(t)
	p := e.pc(t)
	for range 3 { // restarts are normal
		p.instance = uuid.NewString()
		p.heartbeat()
		p.heartbeat()
	}
	if d := e.devices(t)[0]; d.DuplicateSince != nil {
		t.Fatal("a restart was taken for a copy")
	}
	clone := *p
	clone.instance = uuid.NewString()
	clone.heartbeat()
	p.heartbeat()
	if d := e.devices(t)[0]; d.DuplicateSince == nil {
		t.Error("two computers with one identity were not found")
	}
}

func TestMinutesAreStoredOnce(t *testing.T) {
	e := setupAgents(t)
	p := e.pc(t)
	now := e.clock.Now()
	m := protocol.Minute{
		Start: now.Add(-time.Minute), Samples: 6, CPU: stat(1, 2, 3),
		Volumes: []protocol.Volume{{Name: "C:", TotalBytes: 100, UsedBytes: 40}, {Name: "D:", TotalBytes: 100, UsedBytes: 400}},
		Disks:   []protocol.DiskHealth{{Fingerprint: "f", Model: "SSD", Passed: false}},
	}
	var wg sync.WaitGroup
	for range 8 { // the same minute, again and again
		wg.Go(func() { p.send(m) })
	}
	wg.Wait()
	for sql, want := range map[string]string{
		`SELECT count(*) FROM metrics_minute`:                              "1",
		`SELECT cpu_avg FROM metrics_minute`:                               "2",
		`SELECT temp_avg FROM metrics_minute`:                              "null",
		`SELECT string_agg(volume || used_bytes, ',') FROM volume_metrics`: "C:40",
		`SELECT used_bytes FROM volume_daily`:                              "40",
		`SELECT passed FROM disk_health`:                                   "false",
	} {
		if got := e.value(t, sql); got != want {
			t.Errorf("%s: got %s, want %s", sql, got, want)
		}
	}
	good := protocol.Minute{Start: now, Samples: 6}
	rejected := p.send(good,
		protocol.Minute{Start: now.Add(time.Hour), Samples: 6},
		protocol.Minute{Start: now.AddDate(-3, 0, 0), Samples: 6},
		protocol.Minute{Start: now.Add(-2 * time.Minute).Add(time.Second), Samples: 6},
		protocol.Minute{Start: now.Add(-3 * time.Minute), Samples: 6, CPU: stat(0, 50, 101)},
		protocol.Minute{Start: now.Add(-3 * time.Minute)},
	)
	if rejected != 5 || e.value(t, `SELECT count(*) FROM metrics_minute`) != "2" {
		t.Errorf("%d rejected", rejected)
	}
	p.post(protocol.PathMetrics, protocol.MetricsRequest{}, nil, 422)
	p.post(protocol.PathMetrics, map[string]any{"minutes": []any{}, "userName": "karim"}, nil, 400)
}

func TestHourlySummaryIncludesLateData(t *testing.T) {
	e := setupAgents(t)
	p := e.pc(t)
	hour := e.clock.Now()
	p.send(
		protocol.Minute{Start: hour, Samples: 6, CPU: stat(10, 20, 30), Temperature: stat(50, 50, 50)},
		protocol.Minute{Start: hour.Add(time.Minute), Samples: 2, CPU: stat(5, 60, 90)},
	)
	summarise := func(want int) {
		t.Helper()
		if n, err := e.app.Ingest.Summarise(t.Context()); err != nil || n != want {
			t.Fatalf("%d hours, %v; want %d", n, err, want)
		}
	}
	const row = `SELECT concat_ws(' ', minutes, cpu_min, cpu_avg, cpu_max, coalesce(ram_avg::text, 'null'), temp_avg) FROM metrics_hour`
	summarise(0) // the hour is not over
	e.clock.Advance(time.Hour + 3*time.Minute)
	summarise(1)
	if got := e.value(t, row); got != "2 5 30 90 null 50" { // (20x6 + 60x2) / 8
		t.Errorf("got %s", got)
	}
	summarise(0)
	p.send(protocol.Minute{Start: hour.Add(2 * time.Minute), Samples: 8, CPU: stat(30, 30, 95)})
	summarise(1)
	if got := e.value(t, row); got != "3 5 30 95 null 50" {
		t.Errorf("after late data: got %s", got)
	}
}

func TestExpiredDataDisappears(t *testing.T) {
	e := setupAgents(t)
	p := e.pc(t)
	start := e.clock.Now()
	p.send(protocol.Minute{Start: start, Samples: 6, CPU: stat(1, 1, 1), Volumes: []protocol.Volume{{Name: "C:", TotalBytes: 2, UsedBytes: 1}}})
	count := func(table string) string { t.Helper(); return e.value(t, "SELECT count(*) FROM "+table) }
	day := func(n int) {
		t.Helper()
		for range n { // hourly in reality; daily is enough here
			e.clock.Advance(24 * time.Hour)
			if err := e.app.Ingest.Maintain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	day(7)
	if _, err := e.app.Ingest.Summarise(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count("metrics_minute") != "1" || count("metrics_hour") != "1" {
		t.Fatal("deleted before 7 days")
	}
	p.send(protocol.Minute{Start: e.clock.Now(), Samples: 6}) // new partitions are ready
	day(1)
	if count("metrics_minute") != "1" || count("volume_metrics") != "0" {
		t.Error("the first day must be gone after 8 days, and only it")
	}
	if count("metrics_hour") != "1" || count("volume_daily") != "1" {
		t.Error("long-term data must stay")
	}
	e.clock.Advance(14 * 31 * 24 * time.Hour)
	day(1)
	if count("metrics_hour") != "0" || count("volume_daily") != "0" {
		t.Error("nothing must stay after 14 months")
	}
}

func TestInventoryHistory(t *testing.T) {
	e := setupAgents(t)
	p := e.pc(t)
	part := func(model string) protocol.InventoryRequest {
		return protocol.InventoryRequest{Components: []protocol.Component{{Kind: "disk", Model: model, Fingerprint: strings.Repeat("a", 64)}}}
	}
	for i, model := range []string{"A", "A", "B", "A"} {
		e.clock.Advance(time.Hour)
		p.post(protocol.PathInventory, part(model), nil, 204)
		if got, want := e.value(t, `SELECT count(*) FROM hardware_inventories`), []string{"1", "1", "2", "3"}[i]; got != want {
			t.Errorf("step %d: %s rows, want %s", i, got, want)
		}
	}
	bad := part("A")
	bad.Components[0].Kind = "user"
	p.post(protocol.PathInventory, bad, nil, 422)
	p.post(protocol.PathInventory, protocol.InventoryRequest{}, nil, 422)
}

// One hundred computers at the same moment, as after a power cut.
func TestManyComputersAtOnce(t *testing.T) {
	e := setupAgents(t)
	token := e.token(t, 100)
	now := e.clock.Now()
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			p := &pc{t: t, env: e, instance: uuid.NewString()}
			var out protocol.EnrollResponse
			p.post(protocol.PathEnroll, protocol.EnrollRequest{Token: token, OS: "windows", AgentVersion: "1", Code: fmt.Sprintf("S%d-PC%d", i%4, i)}, &out, 201)
			p.secret = out.Secret
			p.heartbeat()
			var backlog []protocol.Minute
			for m := range protocol.MaxMinutes {
				backlog = append(backlog, protocol.Minute{Start: now.Add(-time.Duration(m) * time.Minute), Samples: 6, CPU: stat(1, 2, 3)})
			}
			p.send(backlog...)
		})
	}
	wg.Wait()
	if got := e.value(t, `SELECT count(*) || ' ' || count(DISTINCT device_id) FROM metrics_minute`); got != "6000 100" {
		t.Errorf("got %s", got)
	}
	if got := e.value(t, `SELECT count(*) FROM device_presence`); got != "100" {
		t.Errorf("%s present", got)
	}
}
