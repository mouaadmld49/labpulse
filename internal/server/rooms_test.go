package server_test

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"labpulse/internal/protocol"
	"labpulse/internal/server/auth"
)

func (c *client) room(code string, columns, rows int) string {
	c.t.Helper()
	return c.do("POST", "/rooms", map[string]any{"code": code, "name": "Salle " + code, "columns": columns, "rows": rows}, 201)["id"].(string)
}

// plan returns the computers of a room by code, or by short code.
func (c *client) plan(room string) map[string]map[string]any {
	c.t.Helper()
	out := map[string]map[string]any{}
	for _, m := range c.do("GET", "/rooms", nil, 200)["items"].([]any) {
		if m := m.(map[string]any); m["code"] == room {
			for _, d := range m["devices"].([]any) {
				d := d.(map[string]any)
				out[d["code"].(string)] = d
			}
		}
	}
	return out
}

func seat(d map[string]any) [2]float64 {
	s, ok := d["seat"].(map[string]any)
	if !ok {
		return [2]float64{-1, -1}
	}
	return [2]float64{s["x"].(float64), s["y"].(float64)}
}

func TestRoomRights(t *testing.T) {
	e := setupAgents(t)
	admin, _ := e.admin(t)
	room := admin.room("S1", 2, 2)
	admin.room("S2", 2, 2)
	e.pc(t)
	id := admin.plan("S1")["S1-PC01"]["id"].(string)
	device := "/devices/" + id
	manage := [][2]string{
		{"POST", "/rooms"}, {"PUT", "/rooms/" + room}, {"DELETE", "/rooms/" + room}, {"GET", "/devices/unplaced"},
		{"PUT", device + "/place"}, {"POST", device + "/retire"}, {"POST", device + "/forget-duplicate"},
		{"POST", "/enrollment-keys"}, {"GET", "/users/" + id + "/rooms"}, {"PUT", "/users/" + id + "/rooms"},
	}
	for _, tt := range []struct {
		role        auth.Role
		seesAll     bool
		maintenance int
	}{{auth.RoleManager, true, 204}, {auth.RoleDirection, true, 403}, {auth.RoleTechnician, false, 404}} {
		t.Run(string(tt.role), func(t *testing.T) {
			u := e.user(t, string(tt.role)+"@ecole.ma", tt.role)
			c := e.client(t)
			c.login(u.Email)
			for _, r := range manage {
				c.do(r[0], r[1], map[string]any{}, 403)
			}
			rooms, status := 2, 200
			if !tt.seesAll {
				rooms, status = 0, 404
			}
			if n := len(c.do("GET", "/rooms", nil, 200)["items"].([]any)); n != rooms {
				t.Errorf("sees %d rooms", n)
			}
			for _, path := range []string{device, device + "/history?span=24h", device + "/storage"} {
				c.do("GET", path, nil, status)
			}
			c.do("PUT", device+"/maintenance", map[string]bool{"on": false}, tt.maintenance)
			if tt.seesAll {
				return
			}
			admin.do("PUT", "/users/"+u.ID.String()+"/rooms", map[string]any{"roomIds": []string{room}}, 204)
			if n := len(admin.do("GET", "/users/"+u.ID.String()+"/rooms", nil, 200)["roomIds"].([]any)); n != 1 {
				t.Errorf("%d rooms given", n)
			}
			if n := len(c.do("GET", "/rooms", nil, 200)["items"].([]any)); n != 1 {
				t.Errorf("sees %d rooms", n)
			}
			c.do("GET", device, nil, 200)
			c.do("PUT", device+"/maintenance", map[string]bool{"on": true}, 204)
		})
	}
	admin.do("PUT", "/users/"+id+"/rooms", map[string]any{"roomIds": []string{room}}, 404) // not a person
}

func TestRoomPlan(t *testing.T) {
	e := setupAgents(t)
	// Installed before the room exists, in disorder.
	for _, code := range []string{"S1-PC10", "S1-PC2", "S1-PC1", "S10-PC1"} {
		e.pcWithCode(t, code)
	}
	admin, _ := e.admin(t)
	if n := len(admin.do("GET", "/devices/unplaced", nil, 200)["items"].([]any)); n != 4 {
		t.Errorf("%d waiting", n)
	}
	room := admin.room("s1", 2, 2)
	plan := admin.plan("S1")
	if len(plan) != 3 || seat(plan["S1-PC1"]) != [2]float64{0, 0} || seat(plan["S1-PC2"]) != [2]float64{1, 0} || seat(plan["S1-PC10"]) != [2]float64{0, 1} {
		t.Errorf("got %v", plan)
	}
	id := func(code string) string { return plan[code]["id"].(string) }
	put := func(status, columns, rows int, seats ...map[string]any) {
		t.Helper()
		admin.do("PUT", "/rooms/"+room, map[string]any{"name": "Labo", "columns": columns, "rows": rows, "seats": append([]map[string]any{}, seats...)}, status)
	}
	at := func(code string, x, y int) map[string]any {
		return map[string]any{"deviceId": id(code), "x": x, "y": y}
	}
	put(204, 3, 2, at("S1-PC1", 1, 0), at("S1-PC2", 0, 0)) // exchange, and PC10 beside the plan
	after := admin.plan("S1")
	if seat(after["S1-PC1"]) != [2]float64{1, 0} || seat(after["S1-PC2"]) != [2]float64{0, 0} || after["S1-PC10"]["seat"] != nil {
		t.Errorf("got %v", after)
	}
	put(422, 3, 2, at("S1-PC1", 1, 0), at("S1-PC2", 1, 0))
	put(422, 3, 2, at("S1-PC1", 3, 0))
	put(422, 3, 2, at("S1-PC1", 0, 0), at("S1-PC1", 1, 0))
	put(422, 0, 2)
	put(422, 21, 2)
	admin.do("POST", "/rooms", map[string]any{"code": "S1", "name": "x", "columns": 1, "rows": 1}, 409)
	admin.do("POST", "/rooms", map[string]any{"code": "S 1", "name": "x", "columns": 1, "rows": 1}, 422)
	if got := code(admin.do("DELETE", "/rooms/"+room, nil, 409)); got != "room_not_empty" {
		t.Error(got)
	}
	empty := admin.room("S3", 1, 1)
	admin.do("DELETE", "/rooms/"+empty, nil, 204)
	admin.do("DELETE", "/rooms/"+empty, nil, 404)
}

func TestPlaceAndReplace(t *testing.T) {
	e := setupAgents(t)
	admin, _ := e.admin(t)
	admin.room("S1", 2, 1)
	admin.room("S2", 1, 1)
	old := e.pcWithCode(t, "S1-PC01")
	old.heartbeat()
	fresh := e.pcWithCode(t, "")
	waiting := admin.do("GET", "/devices/unplaced", nil, 200)["items"].([]any)
	id := waiting[0].(map[string]any)["id"].(string)
	place := func(code string, replace bool, status int) map[string]any {
		t.Helper()
		return admin.do("PUT", "/devices/"+id+"/place", map[string]any{"code": code, "replace": replace}, status)
	}
	place("PC de Karim", false, 422)
	place("S9-PC01", false, 404)
	place("s1-pc02", false, 204)
	if got := seat(admin.plan("S1")["S1-PC02"]); got != [2]float64{1, 0} {
		t.Errorf("seat %v", got)
	}
	if got := code(place("S1-PC01", false, 409)); got != "code_taken" {
		t.Error(got)
	}
	place("S1-PC01", true, 204) // takes the code and the seat of the old computer
	plan := admin.plan("S1")
	if len(plan) != 1 || plan["S1-PC01"]["id"] != id || seat(plan["S1-PC01"]) != [2]float64{0, 0} {
		t.Errorf("got %v", plan)
	}
	old.post(protocol.PathHeartbeat, protocol.HeartbeatRequest{}, nil, 401)
	fresh.heartbeat()
	if n := e.value(t, `SELECT count(*) FROM devices WHERE retired_at IS NOT NULL`); n != "1" {
		t.Error("the history of the old computer must stay")
	}
	place("S2-PC05", false, 204) // another room
	if len(admin.plan("S1")) != 0 || seat(admin.plan("S2")["S2-PC05"]) != [2]float64{0, 0} {
		t.Error("the computer did not change room")
	}
	e.pcWithCode(t, "S2-PC06") // the room is full
	if admin.plan("S2")["S2-PC06"]["seat"] != nil {
		t.Error("no seat was free")
	}
	admin.do("POST", "/devices/"+id+"/retire", nil, 204)
	admin.do("POST", "/devices/"+id+"/retire", nil, 404)
	admin.do("GET", "/devices/"+id, nil, 404)
	fresh.post(protocol.PathHeartbeat, protocol.HeartbeatRequest{}, nil, 401)
}

func TestDevicePage(t *testing.T) {
	e := setupAgents(t)
	admin, _ := e.admin(t)
	admin.room("S1", 1, 1)
	p := e.pc(t)
	id := admin.plan("S1")["S1-PC01"]["id"].(string)
	d := admin.do("GET", "/devices/"+id, nil, 200)
	if d["state"] != "unreachable" || d["lastSeenAt"] != nil || len(d["components"].([]any)) != 0 {
		t.Errorf("before any contact: %v", d)
	}
	admin.do("GET", "/devices/"+id+"/storage", nil, 200)
	p.heartbeat()
	p.post(protocol.PathInventory, protocol.InventoryRequest{Components: []protocol.Component{{Kind: "memory", Model: "K", Bytes: 8 << 30, Fingerprint: strings.Repeat("a", 64)}}}, nil, 204)
	now := e.clock.Now()
	p.send(
		protocol.Minute{Start: now.Add(-10 * time.Minute), Samples: 6, CPU: stat(10, 20, 30), Volumes: []protocol.Volume{{Name: "C:", TotalBytes: 100, UsedBytes: 40}}},
		protocol.Minute{Start: now.Add(-9 * time.Minute), Samples: 6, CPU: stat(0, 40, 90), Disks: []protocol.DiskHealth{{Fingerprint: "f", Model: "SSD", Passed: true}}},
	)
	d = admin.do("GET", "/devices/"+id, nil, 200)
	if d["state"] != "online" || d["cpu"] != 12.0 || d["ram"] != nil || len(d["components"].([]any)) != 1 {
		t.Errorf("got %v", d)
	}
	storage := admin.do("GET", "/devices/"+id+"/storage", nil, 200)
	if len(storage["volumes"].([]any)) != 1 || len(storage["disks"].([]any)) != 1 {
		t.Errorf("got %v", storage)
	}
	points := admin.do("GET", "/devices/"+id+"/history?span=24h", nil, 200)["points"].([]any)
	if len(points) != 289 {
		t.Fatalf("%d points", len(points))
	}
	measured := points[286].(map[string]any) // 08:50
	if cpu := measured["cpu"].(map[string]any); cpu["min"] != 0.0 || cpu["avg"] != 30.0 || cpu["max"] != 90.0 {
		t.Errorf("got %v", measured)
	}
	if ram := measured["ram"].(map[string]any); ram["avg"] != nil {
		t.Error("what was not measured must not become 0")
	}
	if cpu := points[287].(map[string]any)["cpu"].(map[string]any); cpu["avg"] != nil {
		t.Error("an interruption must stay visible")
	}
	admin.do("GET", "/devices/"+id+"/history?span=7d", nil, 200)
	admin.do("GET", "/devices/"+id+"/history?span=12m", nil, 200)
	admin.do("GET", "/devices/"+id+"/history?span=1y", nil, 400)

	e.clock.Advance(29 * time.Second)
	if s := admin.plan("S1")["S1-PC01"]["state"]; s != "online" {
		t.Errorf("after 29 s: %v", s)
	}
	e.clock.Advance(time.Second)
	if d := admin.plan("S1")["S1-PC01"]; d["state"] != "unreachable" || d["cpu"] != nil {
		t.Errorf("after 30 s: %v", d)
	}
	p.heartbeat()
	p.post(protocol.PathGoodbye, protocol.GoodbyeRequest{InstanceID: p.instance, Reason: "shutdown"}, nil, 204)
	if s := admin.plan("S1")["S1-PC01"]["state"]; s != "off" {
		t.Errorf("after goodbye: %v", s)
	}
	admin.do("PUT", "/devices/"+id+"/maintenance", map[string]bool{"on": true}, 204)
	if s := admin.plan("S1")["S1-PC01"]["state"]; s != "maintenance" {
		t.Errorf("being repaired: %v", s)
	}
}

func TestServerRestartIsNotAnOutage(t *testing.T) {
	e := setupAgents(t)
	admin, _ := e.admin(t)
	admin.room("S1", 1, 1)
	p := e.pc(t)
	p.heartbeat()
	e.clock.Advance(time.Hour) // the server was stopped
	if err := e.app.Devices.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := admin.plan("S1")["S1-PC01"]["state"]; s != "online" {
		t.Errorf("just after the start: %v", s)
	}
	e.clock.Advance(2 * time.Minute)
	if s := admin.plan("S1")["S1-PC01"]["state"]; s != "unreachable" {
		t.Errorf("two minutes later: %v", s)
	}
}

func TestPasswordChange(t *testing.T) {
	e := setupAgents(t)
	admin, a := e.admin(t)
	u := e.user(t, "tech@ecole.ma", auth.RoleTechnician)
	here, elsewhere := e.client(t), e.client(t)
	here.login(u.Email)
	elsewhere.login(u.Email)
	change := func(current, next string, status int) {
		t.Helper()
		here.do("POST", "/auth/password", map[string]string{"current": current, "next": next}, status)
	}
	change("mauvais", "un nouveau mot de passe", 422)
	change(password, "court", 422)
	change(password, "un nouveau mot de passe", 204)
	here.do("GET", "/auth/session", nil, 200)
	elsewhere.do("GET", "/auth/session", nil, 401)
	here.do("POST", "/auth/login", map[string]string{"email": u.Email, "password": password}, 401)

	// Forgotten: the administrator chooses another one.
	admin.do("PATCH", "/users/"+u.ID.String(), map[string]string{"password": password}, 200)
	here.do("GET", "/auth/session", nil, 401)
	here.login(u.Email)
	admin.do("PATCH", "/users/"+a.ID.String(), map[string]string{"password": password}, 409)
}

func TestEnrollmentKey(t *testing.T) {
	e := setupAgents(t)
	admin, _ := e.admin(t)
	out := admin.do("POST", "/enrollment-keys", map[string]int{"uses": 2}, 201)
	key, ok := protocol.ParseEnrollmentKey(out["key"].(string))
	if !ok {
		t.Fatalf("got %v", out)
	}
	(&pc{t: t, env: e}).post(protocol.PathEnroll, protocol.EnrollRequest{Token: key.Token, OS: "linux", AgentVersion: "1"}, nil, 201)
	admin.do("POST", "/enrollment-keys", map[string]int{"uses": 0}, 422)
	if got := e.value(t, `SELECT count(*) FROM audit_log WHERE action = 'enrollment_token.created' AND actor_id IS NOT NULL`); got != "1" {
		t.Error("the author of the key is not recorded")
	}
}

// The stream uses the real rhythm of 2 s, with the manual clock of the test.
func TestStream(t *testing.T) {
	e := setupAgents(t)
	admin, _ := e.admin(t)
	room := admin.room("S1", 1, 1)
	admin.room("S2", 1, 1)
	mine, other := e.pc(t), e.pcWithCode(t, "S2-PC01")
	u := e.user(t, "tech@ecole.ma", auth.RoleTechnician)
	admin.do("PUT", "/users/"+u.ID.String()+"/rooms", map[string]any{"roomIds": []string{room}}, 204)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { e.app.Devices.Watch(ctx) })
	defer func() { cancel(); wg.Wait() }()

	tech := e.client(t)
	tech.login(u.Email)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", e.url+"/api/v1/stream", nil)
	res, err := tech.http.Do(req)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%v %v", res, err)
	}
	defer func() { _ = res.Body.Close() }()
	lines := make(chan string, 100)
	go func() {
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			lines <- s.Text()
		}
		close(lines)
	}()
	wait := func(want string) {
		t.Helper()
		limit := time.After(8 * time.Second)
		for {
			select {
			case line, open := <-lines:
				if strings.Contains(line, "S2-PC01") {
					t.Fatal("a computer of another room was sent")
				}
				if strings.Contains(line, want) {
					return
				}
				if !open {
					t.Fatalf("closed before %q", want)
				}
			case <-limit:
				t.Fatalf("nothing about %q", want)
			}
		}
	}
	wait("ping")
	time.Sleep(watchPeriodForTest)
	other.heartbeat()
	mine.heartbeat()
	wait(`"state":"online"`)
	e.clock.Advance(31 * time.Second)
	wait(`"state":"unreachable"`)
	admin.do("PUT", "/rooms/"+room, map[string]any{"name": "Labo", "columns": 2, "rows": 2, "seats": []any{}}, 204)
	wait("structure")
	e.app.Devices.CloseStreams()
	for range lines { // ends: the server can stop
	}
}

const watchPeriodForTest = 2500 * time.Millisecond

func TestStreamNeedsASession(t *testing.T) {
	e := setupAgents(t)
	res, err := http.Get(e.url + "/api/v1/stream")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Errorf("status %d", res.StatusCode)
	}
}
