package server_test

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"labpulse/internal/protocol"
	"labpulse/internal/server/auth"
)

func (s *school) check() (ready, total float64, problems map[string][]string) {
	s.t.Helper()
	c := s.admin.do("POST", "/rooms/"+s.room+"/exam-checks", nil, 201)
	problems = map[string][]string{}
	for _, d := range c["devices"].([]any) {
		d := d.(map[string]any)
		for _, p := range d["problems"].([]any) {
			problems[d["label"].(string)] = append(problems[d["label"].(string)], p.(string))
		}
	}
	return c["ready"].(float64), c["total"].(float64), problems
}

func TestExamCheck(t *testing.T) {
	s := newSchool(t, 8)
	// PC1 ready; PC2 full disk; PC3 failing disk; PC4 off; PC5 missing;
	// PC6 being repaired; PC7 urgent ticket; PC8 ticket that can wait.
	s.play(1, nil)
	start := s.clock.Now().Truncate(time.Minute)
	minute := protocol.Minute{Start: start, Samples: 6, Volumes: []protocol.Volume{{Name: "C:", TotalBytes: 100, UsedBytes: 96}}}
	s.pcs[1].send(minute)
	minute.Volumes, minute.Disks = nil, []protocol.DiskHealth{{Fingerprint: "f", Model: "SSD", Passed: false}}
	s.pcs[2].send(minute)
	s.admin.do("PUT", "/devices/"+s.ids[5]+"/maintenance", map[string]bool{"on": true}, 204)
	for i, kind := range map[int]string{6: "screen", 7: "input"} {
		s.admin.do("POST", "/tickets", map[string]any{"deviceId": s.ids[i], "kind": kind, "comment": "", "rule": ""}, 201)
	}
	s.pcs[3].post(protocol.PathGoodbye, protocol.GoodbyeRequest{InstanceID: s.pcs[3].instance, Reason: "shutdown"}, nil, 204)
	s.play(1, nil, 3, 4)

	ready, total, problems := s.check()
	want := map[string]string{
		"S1-PC02": "disk_full", "S1-PC03": "critical_alert", "S1-PC04": "off", "S1-PC05": "unreachable", "S1-PC06": "maintenance", "S1-PC07": "ticket",
	}
	if ready != 2 || total != 8 || len(problems) != len(want) {
		t.Errorf("%v ready of %v: %v", ready, total, problems)
	}
	for label, p := range want {
		if !slices.Equal(problems[label], []string{p}) {
			t.Errorf("%s: got %v, want %s", label, problems[label], p)
		}
	}
	if n := len(items(s.admin.do("GET", "/rooms/"+s.room+"/exam-checks", nil, 200))); n != 1 {
		t.Errorf("%d checks kept", n)
	}
	s.admin.do("POST", "/rooms/"+s.ids[0]+"/exam-checks", nil, 404)
}

func TestExamRaisesPriorities(t *testing.T) {
	s := newSchool(t, 1)
	s.admin.do("POST", "/tickets", map[string]any{"deviceId": s.ids[0], "kind": "input", "comment": "", "rule": ""}, 201)
	now := s.clock.Now()
	expect := func(when string, priority float64, soon bool) {
		t.Helper()
		x := items(s.admin.do("GET", "/tickets", nil, 200))[0]
		if x["priority"] != priority || x["examSoon"] != soon {
			t.Errorf("%s: P%v, exam soon %v", when, x["priority"], x["examSoon"])
		}
	}
	plan := func(from, to time.Duration, status int) string {
		t.Helper()
		out := s.admin.do("POST", "/exams", map[string]any{"roomId": s.room, "name": "Bac blanc", "startsAt": now.Add(from), "endsAt": now.Add(to)}, status)
		id, _ := out["id"].(string)
		return id
	}
	plan(2*time.Hour, time.Hour, 422)
	plan(-3*time.Hour, -time.Hour, 422)
	expect("no exam", 3, false)
	id := plan(50*time.Hour, 52*time.Hour, 201)
	expect("50 hours before", 3, false)
	again := func() { // sessions do not last that long
		t.Helper()
		if _, err := s.db.Conn(t.Context()).Exec(t.Context(), `UPDATE sessions SET last_seen_at = $1, expires_at = $1::timestamptz + interval '1 day'`, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	s.clock.Advance(2 * time.Hour)
	again()
	expect("48 hours before", 2, true)
	if _, _, problems := s.check(); len(problems["S1-PC01"]) == 0 || slices.Contains(problems["S1-PC01"], "ticket") {
		t.Errorf("a raised ticket must not change the check: %v", problems)
	}
	exams := items(s.admin.do("GET", "/exams", nil, 200))
	if len(exams) != 1 || exams[0]["near"] != true || exams[0]["check"].(map[string]any)["total"] != 1.0 {
		t.Errorf("got %v", exams)
	}
	s.clock.Advance(49 * time.Hour)
	again()
	expect("during the exam", 2, true)
	s.clock.Advance(time.Hour)
	again()
	expect("after the exam", 3, false)

	id2 := plan(60*time.Hour, 61*time.Hour, 201)
	expect("another exam", 2, true)
	s.admin.do("DELETE", "/exams/"+id2, nil, 204)
	s.admin.do("DELETE", "/exams/"+id2, nil, 404)
	expect("cancelled", 3, false)
	_ = id
}

func TestExamAndReportRights(t *testing.T) {
	s := newSchool(t, 1)
	for _, tt := range []struct {
		role                 auth.Role
		plan, check, reports int
	}{{auth.RoleManager, 422, 201, 200}, {auth.RoleTechnician, 403, 404, 403}, {auth.RoleDirection, 403, 403, 200}} {
		c := s.client(t)
		c.login(s.user(t, string(tt.role)+"@ecole.ma", tt.role).Email)
		c.do("POST", "/exams", map[string]any{"roomId": s.room, "name": "", "startsAt": s.clock.Now(), "endsAt": s.clock.Now()}, tt.plan)
		c.do("POST", "/rooms/"+s.room+"/exam-checks", nil, tt.check)
		c.do("GET", "/reports?from=2027-01-01&to=2027-01-31", nil, tt.reports)
		if tt.reports == 403 {
			c.do("GET", "/reports/file?from=2027-01-01&to=2027-01-31&format=xlsx&lang=fr", nil, 403)
		}
	}
}

func TestReportOfThePeriod(t *testing.T) {
	s := newSchool(t, 2)
	s.play(6, func(m *protocol.Minute) { m.Temperature = stat(95, 95, 95) })
	id := s.admin.do("POST", "/tickets", map[string]any{"deviceId": s.ids[0], "kind": "other", "comment": "Karim a renversé du café", "rule": "temp_high"}, 201)["id"].(string)
	s.clock.Advance(time.Hour)
	s.admin.do("POST", "/tickets/"+id+"/close", map[string]string{"outcome": "fixed", "text": ""}, 204)

	r := s.admin.do("GET", "/reports?from=2027-01-11&to=2027-01-11&room="+s.room, nil, 200)
	total := r["total"].(map[string]any)
	if total["alerts"] != 1.0 || total["critical"] != 1.0 || total["opened"] != 1.0 || total["repaired"] != 1.0 || total["repairHours"] != 1.0 || total["computers"] != 2.0 {
		t.Errorf("got %v", total)
	}
	weak := r["weakest"].([]any)
	if len(weak) != 1 || weak[0].(map[string]any)["score"] != 70.0 {
		t.Errorf("weakest: %v", weak)
	}
	if total := s.admin.do("GET", "/reports?from=2027-01-10&to=2027-01-10", nil, 200)["total"].(map[string]any); total["alerts"] != 0.0 {
		t.Errorf("the day before: %v", total)
	}
	for _, bad := range []string{"", "?from=2027-01-11&to=2027-01-10", "?from=2024-01-01&to=2027-01-01", "?from=2027-02-01&to=2027-02-02", "?from=2027-01-01&to=2027-01-02&room=x"} {
		s.admin.do("GET", "/reports"+bad, nil, 422)
	}
	s.admin.do("GET", "/reports?from=2027-01-01&to=2027-01-02&room="+s.ids[0], nil, 404)
	s.admin.do("GET", "/reports/file?from=2027-01-01&to=2027-01-02&format=exe&lang=fr", nil, 422)

	res, err := s.admin.http.Get(s.url + "/api/v1/reports/file?from=2027-01-01&to=2027-01-31&format=xlsx&lang=ar&room=" + s.room)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(string(data), "PK") || res.Header.Get("Content-Disposition") != `attachment; filename="labpulse_S1_2027-01-01_2027-01-31.xlsx"` {
		t.Errorf("status %d, %s", res.StatusCode, res.Header.Get("Content-Disposition"))
	}
}
