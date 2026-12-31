package server_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"labpulse/internal/server/auth"
)

// phone is a visitor's phone, without account or cookies.
type phone struct {
	t        *testing.T
	env      *env
	language string
}

func (p phone) send(method, path string, body io.Reader, contentType string) (int, string, http.Header) {
	p.t.Helper()
	req, _ := http.NewRequestWithContext(p.t.Context(), method, p.env.url+path, body)
	req.Header.Set("Accept-Language", p.language)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	page, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(page), res.Header
}

func (p phone) report(code string, fields map[string]string, photo []byte) (int, string) {
	p.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = form.WriteField(k, v)
	}
	part, _ := form.CreateFormFile("photo", "IMG_0001.jpg") // browsers send it even when empty
	_, _ = part.Write(photo)
	_ = form.Close()
	status, page, header := p.send("POST", "/r/"+code, &body, form.FormDataContentType())
	if status == 303 {
		if thanks, _, _ := p.send("GET", header.Get("Location"), nil, ""); thanks != 200 {
			p.t.Errorf("after sending, %s answers %d", header.Get("Location"), thanks)
		}
	}
	return status, page
}

func photo() []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 60, 40)), nil)
	return b.Bytes()
}

func (s *school) qr(i int) string {
	s.t.Helper()
	return s.value(s.t, `SELECT qr_code FROM devices WHERE id = $1::uuid`, s.ids[i])
}

func items(m map[string]any) []map[string]any {
	var out []map[string]any
	for _, x := range m["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestReportFromAPhone(t *testing.T) {
	s := newSchool(t, 2)
	p := phone{t, s.env, "ar-MA,fr;q=0.8"}
	code := s.qr(0)
	status, page, header := p.send("GET", "/r/"+code, nil, "")
	if status != 200 || !strings.Contains(page, `dir="rtl"`) || !strings.Contains(page, "S1-PC01") || len(page) > 20_000 {
		t.Errorf("status %d, %d bytes", status, len(page))
	}
	if strings.Contains(page, "Salle") || header.Get("Set-Cookie") != "" || !strings.Contains(header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Error("the page says or allows too much")
	}
	if _, page, _ := p.send("GET", "/r/"+code+"?lang=fr", nil, ""); !strings.Contains(page, "Quel est le problème") {
		t.Error("the language cannot be changed")
	}
	if status, _, _ := p.send("GET", "/r/aaaaaaaaaaaaaaaa", nil, ""); status != 404 {
		t.Errorf("unknown code: status %d", status)
	}

	if status, page := p.report(code, nil, nil); status != 422 || !strings.Contains(page, `role="alert"`) {
		t.Errorf("nothing chosen: status %d", status)
	}
	if status, page := p.report(code, map[string]string{"kind": "screen", "comment": `<script>alert("x")</script>`}, []byte("not a photo")); status != 422 ||
		strings.Contains(page, "<script>alert") || !strings.Contains(page, "&lt;script&gt;") || !strings.Contains(page, "checked") {
		t.Errorf("bad photo: status %d, or the text was lost or not escaped", status)
	}
	if status, _ := p.report(code, map[string]string{"kind": "disk"}, nil); status != 422 {
		t.Errorf("a kind reserved for the staff: status %d", status)
	}
	if status, _ := p.report(code, map[string]string{"kind": "screen"}, make([]byte, 7<<20)); status != 413 {
		t.Errorf("7 MB: status %d", status)
	}
	if n := s.value(t, `SELECT count(*) FROM tickets`); n != "0" {
		t.Errorf("%s tickets after bad reports", n)
	}

	if status, _ := p.report(code, map[string]string{"kind": "screen", "comment": "شاشة سوداء", "name": "أمين"}, photo()); status != 303 {
		t.Fatalf("status %d", status)
	}
	if status, page, _ := p.send("GET", "/r/"+code+"?sent", nil, ""); status != 200 || !strings.Contains(page, "شكرًا") {
		t.Errorf("thanks: status %d", status)
	}
	list := items(s.admin.do("GET", "/tickets", nil, 200))
	if len(list) != 1 || list[0]["label"] != "S1-PC01" || list[0]["priority"] != 2.0 || list[0]["source"] != "qr" || list[0]["number"] != 1.0 {
		t.Fatalf("got %v", list)
	}
	ticket := s.admin.do("GET", "/tickets/"+list[0]["id"].(string), nil, 200)
	report := ticket["reports"].([]any)[0].(map[string]any)
	if report["comment"] != "شاشة سوداء" || report["name"] != "أمين" || len(ticket["photos"].([]any)) != 1 || len(ticket["events"].([]any)) != 2 {
		t.Errorf("got %v", ticket)
	}

	// The same problem again joins the ticket; another one opens a new ticket.
	if status, _ := p.report(code, map[string]string{"kind": "screen"}, nil); status != 303 {
		t.Errorf("status %d", status)
	}
	if status, _ := p.report(code, map[string]string{"kind": "input"}, nil); status != 303 {
		t.Errorf("status %d", status)
	}
	if n := s.value(t, `SELECT count(*) FROM tickets`); n != "2" {
		t.Errorf("%s tickets", n)
	}
	if got := s.value(t, `SELECT string_agg(kind, ' ' ORDER BY at, id) FROM ticket_events WHERE ticket_id = $1::uuid`, list[0]["id"]); got != "created photo reported" {
		t.Errorf("history: %s", got)
	}
}

func TestReportsAtTheSameMoment(t *testing.T) {
	s := newSchool(t, 1)
	code := s.qr(0)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if status, _ := (phone{t, s.env, "fr"}).report(code, map[string]string{"kind": "no_boot"}, nil); status != 303 {
				t.Errorf("status %d", status)
			}
		})
	}
	wg.Wait()
	if got := s.value(t, `SELECT (SELECT count(*) FROM tickets) || ' ticket, ' || (SELECT count(*) FROM ticket_events) || ' reports'`); got != "1 ticket, 6 reports" {
		t.Errorf("got %s", got)
	}
}

func TestReportRateLimit(t *testing.T) {
	s := newSchool(t, 2)
	p := phone{t, s.env, "fr"}
	for i := range 8 {
		if status, _ := p.report(s.qr(0), map[string]string{"kind": "other"}, nil); status != 303 {
			t.Fatalf("report %d: status %d", i, status)
		}
	}
	if status, page := p.report(s.qr(0), map[string]string{"kind": "other"}, nil); status != 429 || !strings.Contains(page, "10 minutes") {
		t.Errorf("status %d", status)
	}
	if status, _ := p.report(s.qr(1), map[string]string{"kind": "other"}, nil); status != 303 {
		t.Errorf("another computer must still work: status %d", status)
	}
	s.clock.Advance(10 * time.Minute)
	if status, _ := p.report(s.qr(0), map[string]string{"kind": "other"}, nil); status != 303 {
		t.Errorf("ten minutes later: status %d", status)
	}
}

func TestTicketLife(t *testing.T) {
	s := newSchool(t, 2)
	tech, other := s.user(t, "tech@ecole.ma", auth.RoleTechnician), s.user(t, "autre@ecole.ma", auth.RoleTechnician)
	s.admin.do("PUT", "/users/"+tech.ID.String()+"/rooms", map[string]any{"roomIds": []string{s.room}}, 204)
	direction := s.user(t, "dir@ecole.ma", auth.RoleDirection)
	as := func(u auth.User) *client { c := s.client(t); c.login(u.Email); return c }
	worker, stranger, watcher := as(tech), as(other), as(direction)

	in := map[string]any{"deviceId": s.ids[0], "kind": "disk", "comment": "Bruit étrange", "rule": "smart_failing"}
	watcher.do("POST", "/tickets", in, 403)
	stranger.do("POST", "/tickets", in, 404)
	created := worker.do("POST", "/tickets", in, 201)
	path := "/tickets/" + created["id"].(string)
	if created["source"] != "alert" || created["status"] != "open" {
		t.Errorf("got %v", created)
	}
	s.admin.do("POST", "/tickets", map[string]any{"deviceId": s.ids[0], "kind": "magic", "comment": "", "rule": ""}, 422)

	watcher.do("GET", path, nil, 200)
	stranger.do("GET", path, nil, 404)
	for _, r := range [][2]string{{"POST", "/start"}, {"POST", "/reopen"}} {
		watcher.do(r[0], path+r[1], nil, 403)
	}
	watcher.do("POST", path+"/comments", map[string]string{"text": "x"}, 403)
	watcher.do("POST", path+"/photos", nil, 403)

	assign := func(c *client, to any, status int) {
		t.Helper()
		c.do("PUT", path+"/assignee", map[string]any{"userId": to}, status)
	}
	assign(worker, other.ID, 403)
	assign(worker, tech.ID, 204)
	assign(s.admin, direction.ID, 422) // cannot work on tickets
	assign(s.admin, other.ID, 204)
	stranger.do("GET", path, nil, 200) // given to them, in a room that is not theirs
	assign(worker, tech.ID, 403)       // somebody already has it
	assign(stranger, nil, 204)
	stranger.do("GET", path, nil, 404)
	assign(worker, tech.ID, 204)

	worker.do("PUT", path+"/priority", map[string]int{"impact": 3, "urgency": 3}, 403)
	s.admin.do("PUT", path+"/priority", map[string]int{"impact": 3, "urgency": 4}, 422)
	s.admin.do("PUT", path+"/priority", map[string]int{"impact": 3, "urgency": 3}, 204)
	worker.do("POST", path+"/start", nil, 204)
	worker.do("POST", path+"/start", nil, 409)
	worker.do("POST", path+"/comments", map[string]string{"text": " "}, 422)
	worker.do("POST", path+"/comments", map[string]string{"text": "Disque commandé"}, 204)
	upload := func(data []byte) int {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), "POST", s.url+"/api/v1"+path+"/photos", bytes.NewReader(data))
		req.Header.Set("Content-Type", "image/jpeg")
		res, err := worker.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if a, b := upload(photo()), upload([]byte("x")); a != 204 || b != 422 {
		t.Errorf("photos: %d, %d", a, b)
	}
	list := items(worker.do("GET", "/tickets?mine=true&room="+s.room, nil, 200))
	if len(list) != 1 || list[0]["priority"] != 1.0 || list[0]["status"] != "in_progress" {
		t.Errorf("got %v", list)
	}

	closing := map[string]string{"outcome": "fixed", "text": "Disque remplacé"}
	worker.do("POST", path+"/close", map[string]string{"outcome": "lost", "text": ""}, 422)
	worker.do("POST", path+"/close", closing, 204)
	worker.do("POST", path+"/close", closing, 409)
	assign(s.admin, tech.ID, 409)
	if n := len(items(worker.do("GET", "/tickets", nil, 200))); n != 0 {
		t.Errorf("%d open tickets", n)
	}
	if n := len(items(worker.do("GET", "/tickets?status=closed&mine=true&room="+s.room, nil, 200))); n != 1 {
		t.Errorf("%d closed tickets", n)
	}

	// Somebody reports it again: the old ticket cannot come back beside the new one.
	again := worker.do("POST", "/tickets", in, 201)
	if again["id"] == created["id"] {
		t.Error("a closed ticket must not take new reports")
	}
	if got := code(worker.do("POST", path+"/reopen", nil, 409)); got != "ticket_already_open" {
		t.Error(got)
	}
	worker.do("POST", "/tickets/"+again["id"].(string)+"/close", map[string]string{"outcome": "no_fault", "text": ""}, 204)
	worker.do("POST", path+"/reopen", nil, 204)
	events := worker.do("GET", path, nil, 200)["events"].([]any)
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, e.(map[string]any)["kind"].(string))
	}
	if got := strings.Join(kinds, " "); got != "created assigned assigned unassigned assigned priority started comment photo closed reopened" {
		t.Errorf("history: %s", got)
	}
	for _, sql := range []string{`UPDATE ticket_events SET actor_name = 'x'`, `DELETE FROM ticket_events`} {
		if _, err := s.db.Conn(t.Context()).Exec(t.Context(), sql); err == nil {
			t.Errorf("%s was accepted", sql)
		}
	}
	if n := len(items(watcher.do("GET", "/devices/"+s.ids[0]+"/tickets", nil, 200))); n != 2 {
		t.Errorf("%d tickets on the computer's page", n)
	}
	stranger.do("GET", "/devices/"+s.ids[0]+"/tickets", nil, 404)
}

func TestRepeatedBreakdownsLowerTheScore(t *testing.T) {
	s := newSchool(t, 1)
	score := func() any { return s.admin.do("GET", "/devices/"+s.ids[0]+"/health", nil, 200)["score"] }
	repair := func(outcome string) {
		t.Helper()
		id := s.admin.do("POST", "/tickets", map[string]any{"deviceId": s.ids[0], "kind": "screen", "comment": "", "rule": ""}, 201)["id"].(string)
		s.admin.do("POST", "/tickets/"+id+"/close", map[string]string{"outcome": outcome, "text": ""}, 204)
	}
	repair("fixed")
	repair("fixed")
	repair("no_fault")
	if got := score(); got != 100.0 {
		t.Errorf("two real breakdowns: %v", got)
	}
	repair("fixed")
	if got := score(); got != 85.0 {
		t.Errorf("three breakdowns: %v", got)
	}
}

func TestVisitorDataIsErased(t *testing.T) {
	s := newSchool(t, 1)
	p := phone{t, s.env, "fr"}
	p.report(s.qr(0), map[string]string{"kind": "screen", "name": "Yasmine", "comment": "Écran noir"}, photo())
	path := "/tickets/" + items(s.admin.do("GET", "/tickets", nil, 200))[0]["id"].(string)
	const day = 24 * time.Hour
	after := func(d time.Duration, want string) {
		t.Helper()
		s.clock.Advance(d)
		if err := s.app.Tickets.Erase(context.Background()); err != nil {
			t.Fatal(err)
		}
		got := s.value(t, `SELECT concat_ws(' ', count(name), count(comment), (SELECT count(*) FROM ticket_attachments), (SELECT count(*) FROM ticket_events)) FROM ticket_reports`)
		if got != want {
			t.Errorf("names, comments, photos, events: got %s, want %s", got, want)
		}
	}
	after(89*day, "1 1 1 2")
	after(2*day, "0 1 1 2") // the name goes after 90 days, even on an open ticket
	c := s.client(t)
	c.login("admin@ecole.ma")
	if _, err := s.db.Conn(t.Context()).Exec(t.Context(), `UPDATE users SET totp_enabled_at = NULL, role = 'manager'`); err != nil {
		t.Fatal(err)
	}
	c.login("admin@ecole.ma")
	c.do("POST", path+"/close", map[string]string{"outcome": "fixed", "text": ""}, 204)
	after(89*day, "0 1 1 3")
	after(2*day, "0 0 0 3") // the history itself never disappears
}

func TestPhotosArePrivate(t *testing.T) {
	s := newSchool(t, 1)
	(phone{t, s.env, "fr"}).report(s.qr(0), map[string]string{"kind": "screen"}, photo())
	id := items(s.admin.do("GET", "/tickets", nil, 200))[0]["id"].(string)
	ticket := s.admin.do("GET", "/tickets/"+id, nil, 200)
	path := fmt.Sprintf("/api/v1/tickets/%s/photos/%s", id, ticket["photos"].([]any)[0])
	fetch := func(c *http.Client) (int, string) {
		t.Helper()
		res, err := c.Get(s.url + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode, res.Header.Get("Content-Type")
	}
	if status, kind := fetch(s.admin.http); status != 200 || kind != "image/jpeg" {
		t.Errorf("administrator: %d %s", status, kind)
	}
	if status, _ := fetch(http.DefaultClient); status != 401 {
		t.Errorf("visitor: %d", status)
	}
	stranger := s.client(t)
	stranger.login(s.user(t, "autre@ecole.ma", auth.RoleTechnician).Email)
	if status, _ := fetch(stranger.http); status != 404 {
		t.Errorf("technician of another room: %d", status)
	}
}

func TestQRCodeFollowsTheSeat(t *testing.T) {
	s := newSchool(t, 1)
	code := s.qr(0)
	codes := items(s.admin.do("GET", "/rooms/"+s.room+"/qr-codes", nil, 200))
	if len(codes) != 1 || codes[0]["label"] != "S1-PC01" || !strings.HasSuffix(codes[0]["url"].(string), "/r/"+code) {
		t.Errorf("got %v", codes)
	}
	s.pcWithCode(t, "") // the computer was replaced
	fresh := items(s.admin.do("GET", "/devices/unplaced", nil, 200))[0]["id"].(string)
	s.admin.do("PUT", "/devices/"+fresh+"/place", map[string]any{"code": "S1-PC01", "replace": true}, 204)
	if got := s.value(t, `SELECT qr_code FROM devices WHERE id = $1::uuid`, fresh); got != code {
		t.Error("the label stuck on the table no longer works")
	}
	s.admin.do("POST", "/devices/"+fresh+"/retire", nil, 204)
	if status, _, _ := (phone{t, s.env, "fr"}).send("GET", "/r/"+code, nil, ""); status != 404 {
		t.Errorf("removed computer: status %d", status)
	}
}
