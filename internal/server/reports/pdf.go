package reports

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// The model and the fonts are inside the program: a school has no Internet.
//
//go:embed files
var files embed.FS

type figure struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

type labelled struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type chart struct {
	Title string     `json:"title"`
	Lines []labelled `json:"lines"`
}

type grid struct {
	Title  string     `json:"title"`
	Header []string   `json:"header"`
	Rows   [][]string `json:"rows"`
	Note   string     `json:"note"`
}

type document struct {
	Lang        string   `json:"lang"`
	Title       string   `json:"title"`
	Place       string   `json:"place"`
	Period      string   `json:"period"`
	MadeAt      string   `json:"madeAt"`
	Page        string   `json:"page"`
	Figures     []figure `json:"figures"`
	RepairNote  string   `json:"repairNote"`
	Empty       bool     `json:"empty"`
	EmptyText   string   `json:"emptyText"`
	Rooms       grid     `json:"rooms"`
	AlertKinds  chart    `json:"alertKinds"`
	TicketKinds chart    `json:"ticketKinds"`
	Weakest     grid     `json:"weakest"`
	Tickets     grid     `json:"tickets"`
}

func name(texts map[string]string, key string) string {
	if t, ok := texts[key]; ok {
		return t
	}
	return key
}

func (t texts) chart(title string, lines []Line, names map[string]string) chart {
	c := chart{Title: title, Lines: []labelled{}}
	for _, l := range lines {
		c.Lines = append(c.Lines, labelled{name(names, l.Key), l.Count})
	}
	return c
}

// layout turns the figures into texts, ready to be placed on the page.
func layout(r Report, t texts, location *time.Location) document {
	n := strconv.Itoa
	const short = "02/01/2006"
	d := document{
		Lang: t.Lang, Title: t.Title, Place: t.place(r), Period: t.period(r, location), Page: t.Page,
		MadeAt: t.MadeAt + " " + t.date(r.MadeAt.In(location)),
		Figures: []figure{
			{t.Computers, n(r.Total.Computers), ""},
			{t.Alerts, n(r.Total.Alerts), fmt.Sprintf("%s : %d", t.Critical, r.Total.Critical)},
			{t.Incidents, n(r.Total.Incidents), ""},
			{t.Opened, n(r.Total.Opened), ""},
			{t.Closed, n(r.Total.Closed), fmt.Sprintf("%s : %d", t.Repaired, r.Total.Repaired)},
			{t.StillOpen, n(r.Total.StillOpen), ""},
			{t.RepairTime, t.duration(r.Total.RepairHours), ""},
		},
		Empty: r.Total.Alerts+r.Total.Incidents+len(r.tickets) == 0, EmptyText: t.Empty,
		Rooms: grid{
			Title: t.Rooms, Header: []string{t.Room, t.Computers, t.Alerts, t.Incidents, t.Opened, t.Closed, t.RepairTime}, Rows: [][]string{},
		},
		AlertKinds: t.chart(t.AlertKinds, r.AlertKinds, t.Rules), TicketKinds: t.chart(t.TicketKinds, r.TicketKinds, t.Kinds),
		Weakest: grid{Title: t.Weakest, Header: []string{t.Computer, t.Tickets, t.Alerts, t.Score}, Rows: [][]string{}, Note: t.WeakestNote},
		Tickets: grid{
			Title: t.TicketList, Header: []string{t.Number, t.Computer, t.Problem, t.Priority, t.State, t.OpenedAt, t.ClosedAt}, Rows: [][]string{},
		},
	}
	if r.Total.RepairHours != nil {
		d.RepairNote = t.RepairTimeNote
	}
	for _, m := range r.Rooms {
		d.Rooms.Rows = append(d.Rooms.Rows, []string{m.Name, n(m.Computers), n(m.Alerts), n(m.Incidents), n(m.Opened), n(m.Closed), t.duration(m.RepairHours)})
	}
	for _, w := range r.Weakest {
		score := t.None
		if w.Score != nil {
			score = n(*w.Score)
		}
		d.Weakest.Rows = append(d.Weakest.Rows, []string{w.Label, n(w.Tickets), n(w.Alerts), score})
	}
	for _, k := range r.tickets {
		state, closed := name(t.Statuses, k.Status), t.None
		if k.ClosedAt != nil {
			state, closed = name(t.Outcomes, k.Outcome), k.ClosedAt.In(location).Format(short)
		}
		d.Tickets.Rows = append(d.Tickets.Rows, []string{
			strconv.FormatInt(k.Number, 10), k.Label, name(t.Kinds, k.Kind), "P" + n(k.Priority), state, k.CreatedAt.In(location).Format(short), closed,
		})
	}
	return d
}

// pdfSlots bounds the work of several people asking at the same time.
var pdfSlots = make(chan struct{}, 2)

// pdf runs Typst in a folder that holds nothing else.
func pdf(ctx context.Context, program string, d document) ([]byte, error) {
	select {
	case pdfSlots <- struct{}{}:
		defer func() { <-pdfSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "report")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	entries, err := files.ReadDir("files")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		data, err := files.ReadFile("files/" + e.Name())
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o600); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "data.json"), data, 0o600); err != nil { //nolint:gosec // our own temporary folder.
		return nil, err
	}
	var out, problems bytes.Buffer
	cmd := exec.CommandContext(ctx, program, "compile", "--root", dir, "--font-path", dir, "--ignore-system-fonts", //nolint:gosec // program chosen by the installation.
		"--jobs", "1", "--format", "pdf", filepath.Join(dir, "report.typ"), "-")
	cmd.Env = []string{"HOME=" + dir}
	cmd.Stdout, cmd.Stderr = &out, &problems
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("typst: %w: %s", err, problems.String())
	}
	return out.Bytes(), nil
}
