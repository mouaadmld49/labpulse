package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"labpulse/internal/protocol"
	"labpulse/internal/server/auth"
	"labpulse/internal/server/platform"
)

// school is a room whose computers are played minute by minute.
type school struct {
	*env
	t     *testing.T
	admin *client
	room  string
	pcs   []*pc
	ids   []string
}

func newSchool(t *testing.T, size int) *school {
	t.Helper()
	e := setupAgents(t)
	admin, _ := e.admin(t)
	s := &school{env: e, t: t, admin: admin, room: admin.room("S1", 6, 5)}
	for i := range size {
		s.pcs = append(s.pcs, e.pcWithCode(t, fmt.Sprintf("S1-PC%02d", i+1)))
	}
	plan := admin.plan("S1")
	for i := range size {
		s.ids = append(s.ids, plan[fmt.Sprintf("S1-PC%02d", i+1)]["id"].(string))
	}
	return s
}

// evaluate runs every rule, several times: nothing may be opened twice.
func (s *school) evaluate() {
	s.t.Helper()
	for range 2 {
		for _, f := range []func() error{
			func() error { return s.app.Alerts.EvaluateMeasures(s.t.Context()) },
			func() error { return s.app.Alerts.EvaluatePresence(s.t.Context()) },
			func() error { return s.app.Alerts.EvaluateForecasts(s.t.Context()) },
		} {
			if err := f(); err != nil {
				s.t.Fatal(err)
			}
		}
	}
}

// play advances the clock minute by minute. measure describes computer 0; the
// computers in silent say nothing.
func (s *school) play(minutes int, measure func(*protocol.Minute), silent ...int) {
	s.t.Helper()
	quiet := map[int]bool{}
	for _, i := range silent {
		quiet[i] = true
	}
	for range minutes {
		for range 3 { // every 20 s, below the 30 s of allowed silence
			s.clock.Advance(20 * time.Second)
			var wg sync.WaitGroup
			for i, p := range s.pcs {
				if !quiet[i] {
					wg.Go(func() { p.heartbeat() })
				}
			}
			wg.Wait()
		}
		if measure != nil && !quiet[0] {
			m := protocol.Minute{Start: s.clock.Now().Add(-time.Minute).Truncate(time.Minute), Samples: 6}
			measure(&m)
			s.pcs[0].send(m)
		}
		s.evaluate()
	}
}

// opened lists every alert ever opened, as "S1-PC01 rule", with "ended" when over.
func (s *school) opened(want ...string) {
	s.t.Helper()
	got := s.value(s.t, `SELECT coalesce(string_agg(label || ' ' || rule || CASE WHEN resolved_at IS NULL THEN '' ELSE ' ended' END, ', ' ORDER BY opened_at, label), '') FROM alerts`)
	if got != strings.Join(want, ", ") {
		s.t.Errorf("alerts: got [%s], want %v", got, want)
	}
}

func (s *school) incidents(want string) {
	s.t.Helper()
	got := s.value(s.t, `SELECT count(*) || ' opened, ' || count(resolved_at) || ' ended' FROM incidents`)
	if got != want {
		s.t.Errorf("incidents: got %s, want %s", got, want)
	}
}

func TestOverheating(t *testing.T) {
	s := newSchool(t, 1)
	at := func(celsius float64) func(*protocol.Minute) {
		return func(m *protocol.Minute) { m.Temperature = stat(celsius, celsius, celsius) }
	}
	s.play(4, at(91))
	s.opened()
	if st := s.admin.plan("S1")["S1-PC01"]["state"]; st != "online" {
		t.Errorf("state %v", st)
	}
	s.play(3, at(91))
	s.opened("S1-PC01 temp_high")
	if st := s.admin.plan("S1")["S1-PC01"]["state"]; st != "alert" {
		t.Errorf("state %v", st)
	}
	health := s.admin.do("GET", "/devices/"+s.ids[0]+"/health", nil, 200)
	if health["score"] != 70.0 || len(health["reasons"].([]any)) != 1 {
		t.Errorf("got %v", health)
	}
	s.play(5, at(85)) // between the two thresholds
	s.opened("S1-PC01 temp_high")
	s.play(1, at(79))
	s.opened("S1-PC01 temp_high ended")
	s.play(6, at(95)) // it can happen again
	s.opened("S1-PC01 temp_high ended", "S1-PC01 temp_high")
}

func TestMemoryAndLateData(t *testing.T) {
	s := newSchool(t, 1)
	// Forty minutes held back during an outage arrive at once, all above 95 %.
	var late []protocol.Minute
	for i := range 40 {
		late = append(late, protocol.Minute{Start: s.clock.Now().Add(-time.Duration(60-i) * time.Minute), Samples: 6, RAM: stat(99, 99, 99)})
	}
	s.pcs[0].send(late...)
	s.evaluate()
	s.opened()
	s.play(11, func(m *protocol.Minute) { m.RAM = stat(96, 97, 98) })
	s.opened("S1-PC01 ram_high")
}

func TestUnusualTemperature(t *testing.T) {
	s := newSchool(t, 1)
	const history = `INSERT INTO metrics_hour (device_id, hour, minutes, temp_min, temp_avg, temp_max)
		SELECT $1::uuid, h, 60, 40, 45 + extract(hour FROM h)::int % 5, 60
		FROM generate_series($2::timestamptz - $3::interval, $2::timestamptz - interval '1 hour', interval '1 hour') h ON CONFLICT DO NOTHING`
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.db.Conn(t.Context()).Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	hour := s.clock.Now().Truncate(time.Hour)
	exec(history, s.ids[0], hour, "5 days")
	at := func(c float64) func(*protocol.Minute) {
		return func(m *protocol.Minute) { m.Temperature = stat(c, c, c) }
	}
	s.play(17, at(78))
	s.opened() // five days of history are not enough
	exec(`CREATE TABLE IF NOT EXISTS metrics_hour_2027_00 PARTITION OF metrics_hour FOR VALUES FROM ('2026-11-01') TO ('2026-12-01')`)
	exec(history, s.ids[0], hour, "10 days")
	s.play(1, at(78))
	s.opened("S1-PC01 temp_abnormal")
	if got := s.value(t, `SELECT details->>'usual' FROM alerts`); got != "47" {
		t.Errorf("usual temperature %s", got)
	}
	s.play(1, at(60))
	s.opened("S1-PC01 temp_abnormal ended")
}

func TestDiskFull(t *testing.T) {
	s := newSchool(t, 1)
	used := func(c, d int64) func(*protocol.Minute) {
		return func(m *protocol.Minute) {
			m.Volumes = []protocol.Volume{{Name: "C:", TotalBytes: 1000, UsedBytes: c}, {Name: "D:", TotalBytes: 1000, UsedBytes: d}}
		}
	}
	s.play(1, used(940, 100))
	s.opened()
	s.play(2, used(951, 970)) // two full volumes: still one alert, for the worst
	s.opened("S1-PC01 disk_full")
	if got := s.value(t, `SELECT (details->>'volume') || (details->>'value') FROM alerts`); got != "D:97" {
		t.Errorf("got %s", got)
	}
	s.play(1, used(910, 100))
	s.opened("S1-PC01 disk_full")
	s.play(1, used(890, 100))
	s.opened("S1-PC01 disk_full ended")
}

func TestDiskForecast(t *testing.T) {
	s := newSchool(t, 1)
	_, err := s.db.Conn(t.Context()).Exec(t.Context(), `INSERT INTO volume_daily (device_id, volume, day, minute, total_bytes, used_bytes)
		SELECT $1::uuid, 'C:', $2::date - n, $2::date - n, 1000, 900 - 10 * n FROM generate_series(1, 12) n`, s.ids[0], s.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	s.play(2, func(m *protocol.Minute) {
		m.Volumes = []protocol.Volume{{Name: "C:", TotalBytes: 1000, UsedBytes: 900}}
	})
	s.opened("S1-PC01 disk_forecast")
	if got := s.value(t, `SELECT details->>'days' FROM alerts`); got != "10" {
		t.Errorf("full in %s days", got)
	}
	// Once full, the forecast gives way to the fact.
	s.play(2, func(m *protocol.Minute) {
		m.Volumes = []protocol.Volume{{Name: "C:", TotalBytes: 1000, UsedBytes: 960}}
	})
	s.opened("S1-PC01 disk_forecast ended", "S1-PC01 disk_full")
}

func TestFailingDisk(t *testing.T) {
	s := newSchool(t, 1)
	check := func(fingerprint string, passed bool) func(*protocol.Minute) {
		return func(m *protocol.Minute) {
			m.Disks = []protocol.DiskHealth{{Fingerprint: fingerprint, Model: "Disk " + fingerprint, Passed: passed}}
		}
	}
	s.play(1, check("a", true))
	s.opened()
	// The agent restarts and checks again, within the same minute.
	again := protocol.Minute{Start: s.clock.Now().Add(-time.Minute).Truncate(time.Minute), Samples: 1}
	check("a", false)(&again)
	s.pcs[0].send(again)
	s.evaluate()
	s.opened("S1-PC01 smart_failing")
	if h := s.admin.do("GET", "/devices/"+s.ids[0]+"/health", nil, 200); h["score"] != 50.0 {
		t.Errorf("score %v", h["score"])
	}
	// The disk is replaced: the old one is never checked again.
	s.play(1, check("b", true))
	s.opened("S1-PC01 smart_failing")
	s.clock.Advance(25 * time.Hour)
	if err := s.app.Ingest.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.play(1, check("b", true))
	s.opened("S1-PC01 smart_failing ended")
}

func TestHardwareChange(t *testing.T) {
	s := newSchool(t, 1)
	send := func(disk string) {
		t.Helper()
		part := func(kind, model string) protocol.Component {
			return protocol.Component{Kind: kind, Model: model, Fingerprint: strings.Repeat(string(model[0]), 64)}
		}
		s.clock.Advance(time.Minute)
		s.pcs[0].post(protocol.PathInventory, protocol.InventoryRequest{Components: []protocol.Component{part("disk", disk), part("memory", "c")}}, nil, 204)
		s.pcs[0].heartbeat()
		s.evaluate()
	}
	send("a")
	send("a")
	send("b")
	s.opened() // seen once: not believed yet
	send("a")
	send("b")
	s.opened()
	send("b")
	s.opened("S1-PC01 hardware_changed")
	var details struct {
		Removed, Added []struct{ Kind, Model string }
	}
	if err := json.Unmarshal([]byte(s.value(t, `SELECT details FROM alerts`)), &details); err != nil {
		t.Fatal(err)
	}
	if len(details.Removed) != 1 || details.Removed[0].Model != "a" || details.Added[0].Model != "b" {
		t.Errorf("got %+v", details)
	}
	s.admin.do("POST", "/devices/"+s.ids[0]+"/accept-hardware", nil, 204)
	s.evaluate()
	s.opened("S1-PC01 hardware_changed ended")
	send("b")
	s.opened("S1-PC01 hardware_changed ended")
}

func TestOneMissingComputer(t *testing.T) {
	s := newSchool(t, 6)
	s.play(1, nil)
	s.play(2, nil, 0) // 30 s to be missed, then two minutes of patience
	if st := s.admin.plan("S1")["S1-PC01"]["state"]; st != "unreachable" {
		t.Errorf("state %v", st)
	}
	s.opened()
	s.play(1, nil, 0)
	s.opened("S1-PC01 unreachable")
	s.play(5, nil, 0)
	s.opened("S1-PC01 unreachable")
	s.play(1, nil)
	s.opened("S1-PC01 unreachable ended")
	s.incidents("0 opened, 0 ended")

	s.pcs[1].post(protocol.PathGoodbye, protocol.GoodbyeRequest{InstanceID: s.pcs[1].instance, Reason: "shutdown"}, nil, 204)
	s.play(5, nil, 1)
	s.opened("S1-PC01 unreachable ended") // switched off normally
}

func TestRoomWithoutPower(t *testing.T) {
	s := newSchool(t, 10)
	s.play(1, nil)
	all := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	s.play(1, nil, all...)
	s.incidents("1 opened, 0 ended")
	s.play(10, nil, all...)
	s.opened() // one incident instead of ten alerts
	s.incidents("1 opened, 0 ended")
	list := s.admin.do("GET", "/alerts", nil, 200)
	if n := list["incidents"].([]any); len(n) != 1 || n[0].(map[string]any)["devices"] != 10.0 {
		t.Errorf("got %v", list)
	}
	// Power is back; one computer does not start again.
	s.play(4, nil, 9)
	s.incidents("1 opened, 0 ended")
	s.opened()
	s.play(3, nil, 9)
	s.incidents("1 opened, 1 ended")
	s.opened("S1-PC10 unreachable")
}

func TestNobodyToNotice(t *testing.T) {
	s := newSchool(t, 1) // Monday 9:00
	s.play(1, nil)
	s.clock.Advance(9*time.Hour + 5*time.Minute) // 18:06, the school is closed
	s.play(1, nil)
	s.play(5, nil, 0)
	s.opened()
	// Still off when the school opens: it was not lost during the opening hours.
	s.clock.Advance(14 * time.Hour)
	s.play(5, nil, 0)
	s.opened()

	// The server was stopped: what happened meanwhile is unknown.
	s.play(1, nil)
	s.clock.Advance(time.Hour)
	if err := s.app.Devices.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.play(6, nil, 0)
	s.opened()
}

func TestMaintenanceIsQuiet(t *testing.T) {
	s := newSchool(t, 1)
	s.admin.do("PUT", "/devices/"+s.ids[0]+"/maintenance", map[string]bool{"on": true}, 204)
	s.play(8, func(m *protocol.Minute) { m.Temperature = stat(95, 95, 95) })
	s.play(5, nil, 0)
	s.opened()
}

func TestRoomSettings(t *testing.T) {
	s := newSchool(t, 1)
	path := "/rooms/" + s.room + "/alert-rules"
	rules := s.admin.do("GET", path, nil, 200)["rules"].([]any)
	if len(rules) != 8 {
		t.Fatalf("got %v", rules)
	}
	change := func(rule string, values map[string]any, status int) {
		t.Helper()
		for _, r := range rules {
			if r := r.(map[string]any); r["rule"] == rule {
				for k, v := range values {
					r[k] = v
				}
			}
		}
		s.admin.do("PUT", path, map[string]any{"rules": rules}, status)
	}
	hot := func(m *protocol.Minute) { m.Temperature = stat(80, 80, 80) }
	change("temp_high", map[string]any{"openAt": 75, "closeAt": 80, "minutes": 2}, 422)
	change("temp_high", map[string]any{"openAt": 75, "closeAt": 70, "minutes": 2}, 204)
	s.play(3, hot)
	s.opened("S1-PC01 temp_high")
	change("temp_high", map[string]any{"enabled": false}, 204)
	s.play(3, hot)
	s.opened("S1-PC01 temp_high ended")
	s.admin.do("PUT", "/rooms/"+s.ids[0]+"/alert-rules", map[string]any{"rules": rules}, 404)

	hours := s.admin.do("GET", "/rooms/"+s.room+"/hours", nil, 200)
	if days := hours["days"].([]any); days[6] != nil || days[0].(map[string]any)["open"] != "08:00" {
		t.Errorf("got %v", hours)
	}
	s.admin.do("PUT", "/rooms/"+s.room+"/hours", hours, 204)
	s.admin.do("PUT", "/rooms/"+s.room+"/hours", map[string]any{"days": []any{nil}}, 422)
	hours["days"].([]any)[0] = map[string]string{"open": "18:00", "close": "08:00"}
	s.admin.do("PUT", "/rooms/"+s.room+"/hours", hours, 422)

	year := "/devices/" + s.ids[0] + "/purchase-year"
	s.admin.do("PUT", year, map[string]any{"year": 2015}, 204)
	if h := s.admin.do("GET", "/devices/"+s.ids[0]+"/health", nil, 200); h["score"] != 90.0 {
		t.Errorf("got %v", h)
	}
	s.admin.do("PUT", year, map[string]any{"year": 2050}, 422)
	s.admin.do("PUT", year, map[string]any{"year": nil}, 204)
}

func TestAlertRightsAndHistory(t *testing.T) {
	s := newSchool(t, 1)
	s.play(6, func(m *protocol.Minute) { m.Temperature = stat(95, 95, 95) })
	id := s.admin.do("GET", "/alerts", nil, 200)["alerts"].([]any)[0].(map[string]any)["id"].(string)
	for role, sees := range map[auth.Role]int{auth.RoleDirection: 1, auth.RoleTechnician: 0} {
		c := s.client(t)
		c.login(s.user(t, string(role)+"@ecole.ma", role).Email)
		if n := len(c.do("GET", "/alerts", nil, 200)["alerts"].([]any)); n != sees {
			t.Errorf("%s sees %d alerts", role, n)
		}
		c.do("POST", "/alerts/"+id+"/acknowledge", nil, 403)
		c.do("GET", "/rooms/"+s.room+"/alert-rules", nil, 403)
		c.do("PUT", "/rooms/"+s.room+"/hours", nil, 403)
	}
	manager := s.client(t)
	manager.login(s.user(t, "chef@ecole.ma", auth.RoleManager).Email)
	manager.do("POST", "/alerts/"+id+"/acknowledge", nil, 204)
	manager.do("POST", "/alerts/"+id+"/acknowledge", nil, 404) // already done
	manager.do("POST", "/incidents/"+id+"/acknowledge", nil, 404)
	if a := s.admin.do("GET", "/alerts", nil, 200)["alerts"].([]any)[0].(map[string]any); a["acknowledgedBy"] != "Test" {
		t.Errorf("got %v", a)
	}

	// A retired computer leaves no alert behind, but its history stays readable.
	s.admin.do("POST", "/devices/"+s.ids[0]+"/retire", nil, 204)
	s.evaluate()
	s.opened("S1-PC01 temp_high ended")
	_, err := s.db.Conn(t.Context()).Exec(t.Context(), `INSERT INTO alerts (id, device_id, rule, severity, details, label, room_id, opened_at, resolved_at)
		SELECT gen_random_uuid(), device_id, 'ram_high', 'medium', '{}', label, room_id, opened_at - n * interval '1 hour', resolved_at FROM alerts, generate_series(1, 60) n`)
	if err != nil {
		t.Fatal(err)
	}
	first := s.admin.do("GET", "/alerts/past", nil, 200)
	second := s.admin.do("GET", "/alerts/past?cursor="+first["nextCursor"].(string), nil, 200)
	if len(first["alerts"].([]any)) != 50 || len(second["alerts"].([]any)) != 11 || second["nextCursor"] != nil {
		t.Errorf("%d then %d", len(first["alerts"].([]any)), len(second["alerts"].([]any)))
	}
	s.admin.do("GET", "/alerts/past?cursor=x", nil, 400)
}

func TestEventsSurviveAFailure(t *testing.T) {
	s := newSchool(t, 1)
	s.play(6, func(m *protocol.Minute) { m.Temperature = stat(95, 95, 95) })
	box := platform.NewOutbox(s.db, s.clock)
	var seen []string
	broken := true
	box.Handle(func(_ context.Context, e platform.Event) error {
		if broken {
			return fmt.Errorf("not now")
		}
		seen = append(seen, e.Type)
		return nil
	})
	if n, err := box.Deliver(t.Context()); err == nil || n != 0 {
		t.Errorf("%d delivered, %v", n, err)
	}
	broken = false
	for range 2 {
		if _, err := box.Deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 1 || seen[0] != "AlertOpened" {
		t.Errorf("got %v", seen)
	}
	s.clock.Advance(8 * 24 * time.Hour)
	if err := box.Clean(t.Context()); err != nil || s.value(t, `SELECT count(*) FROM outbox`) != "0" {
		t.Errorf("old events stay: %v", err)
	}
}
