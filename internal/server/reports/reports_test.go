package reports

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func casablanca(t *testing.T) *time.Location {
	t.Helper()
	l, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

var (
	s1 = Room{uuid.New(), "S1", "Salle 1"}
	s2 = Room{uuid.New(), "S2", "=1+1"} // a name that looks like a formula
)

func at(day, hour int) time.Time { return time.Date(2027, 1, day, hour, 0, 0, 0, time.UTC) }

func facts() Facts {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	closed := func(day, hour int) *time.Time { x := at(day, hour); return &x }
	year := 2019
	return Facts{
		Rooms: []Room{s1, s2},
		Computers: []Computer{
			{ID: a, Label: "S1-PC01", Room: s1.ID, OS: "windows", CPU: "Intel Core i5", MemoryBytes: 8 << 30, PurchaseYear: &year, Score: 55},
			{ID: b, Label: "S1-PC02", Room: s1.ID, OS: "linux", Score: 100},
			{ID: c, Label: "S2-PC01", Room: s2.ID, OS: "windows", Score: 85},
		},
		Alerts: []Alert{
			{a, "S1-PC01", &s1.ID, "smart_failing", true, at(5, 9)}, {a, "S1-PC01", &s1.ID, "disk_full", false, at(6, 9)},
			{c, "S2-PC01", &s2.ID, "disk_full", false, at(7, 9)},
		},
		Incidents: []uuid.UUID{s2.ID},
		Tickets: []Ticket{
			// Opened in December, repaired in January: 100 hours after the start of the year.
			{Number: 1, Device: a, Label: "S1-PC01", Room: &s1.ID, Kind: "disk", Priority: 2, Status: "closed", Outcome: "fixed", CreatedAt: at(-1, 8), ClosedAt: closed(4, 8)},
			{Number: 2, Device: a, Label: "S1-PC01", Room: &s1.ID, Kind: "screen", Priority: 2, Status: "closed", Outcome: "fixed", CreatedAt: at(10, 8), ClosedAt: closed(10, 10)},
			{Number: 3, Device: b, Label: "S1-PC02", Room: &s1.ID, Kind: "screen", Priority: 3, Status: "closed", Outcome: "no_fault", CreatedAt: at(11, 8), ClosedAt: closed(11, 9)},
			// Repaired after the period: still open at its end.
			{Number: 4, Device: c, Label: "S2-PC01", Room: &s2.ID, Kind: "input", Priority: 3, Status: "closed", Outcome: "fixed", CreatedAt: at(30, 8), ClosedAt: closed(35, 8)},
			{Number: 5, Device: c, Label: "S2-PC01", Room: &s2.ID, Kind: "other", Priority: 3, Status: "open", CreatedAt: at(31, 8)},
		},
	}
}

func january() Report { return build(facts(), nil, at(1, 0), at(32, 0), at(33, 12)) }

func TestFigures(t *testing.T) {
	r := january()
	hours := 61.0 // median of 120 h and 2 h
	want := Counts{Computers: 3, Alerts: 3, Critical: 1, Incidents: 1, Opened: 4, Closed: 3, Repaired: 2, StillOpen: 2, RepairHours: &hours}
	if !reflect.DeepEqual(r.Total, want) {
		t.Errorf("got %+v, want %+v", r.Total, want)
	}
	if s := r.Rooms[1]; s.Computers != 1 || s.Incidents != 1 || s.Opened != 2 || s.Closed != 0 || s.RepairHours != nil {
		t.Errorf("second room: %+v", s)
	}
	if !reflect.DeepEqual(r.AlertKinds, []Line{{"disk_full", 2}, {"smart_failing", 1}}) || r.TicketKinds[0] != (Line{"screen", 2}) || len(r.TicketKinds) != 3 {
		t.Errorf("kinds: %v, %v", r.AlertKinds, r.TicketKinds)
	}
	// S1-PC02 had nothing wrong. S2-PC01 has two tickets, S1-PC01 only one in January.
	if len(r.Weakest) != 2 || r.Weakest[0].Label != "S2-PC01" || r.Weakest[1].Tickets != 1 || *r.Weakest[1].Score != 55 {
		t.Errorf("weakest: %+v", r.Weakest)
	}
	one := build(facts(), &s1, at(1, 0), at(32, 0), at(33, 12))
	if len(one.Rooms) != 1 || one.Total.Alerts != 2 || one.Total.Incidents != 0 || len(one.tickets) != 3 || len(one.computers) != 2 {
		t.Errorf("one room: %+v", one.Total)
	}
	empty := build(Facts{}, nil, at(1, 0), at(32, 0), at(33, 12))
	if empty.Rooms == nil || empty.Weakest == nil || empty.Total.RepairHours != nil {
		t.Error("an empty report must be complete")
	}
}

func TestTextsAreComplete(t *testing.T) {
	fr, ar := reflect.ValueOf(languages["fr"]), reflect.ValueOf(languages["ar"])
	for i := range fr.NumField() {
		field := fr.Type().Field(i).Name
		for _, v := range []reflect.Value{fr.Field(i), ar.Field(i)} {
			if v.IsZero() {
				t.Errorf("%s is empty", field)
			}
		}
		if fr.Field(i).Kind() == reflect.Map {
			for _, k := range fr.Field(i).MapKeys() {
				if v := ar.Field(i).MapIndex(k); !v.IsValid() || v.Len() == 0 {
					t.Errorf("%s %s is not translated", field, k)
				}
			}
		}
	}
}

func TestDuration(t *testing.T) {
	fr := languages["fr"]
	for hours, want := range map[float64]string{0.4: "Moins d'1 h", 2.4: "2 h", 47: "47 h", 61: "3 j"} {
		if got := fr.duration(&hours); got != want {
			t.Errorf("%v: got %s, want %s", hours, got, want)
		}
	}
	if fr.duration(nil) != "–" {
		t.Error("nothing repaired")
	}
}

func TestExcel(t *testing.T) {
	for lang, x := range languages {
		data, err := excel(january(), x, casablanca(t))
		if err != nil {
			t.Fatal(err)
		}
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if got := f.GetSheetList(); !reflect.DeepEqual(got, []string{x.Summary, x.Rooms, x.TicketList, x.Fleet}) {
			t.Errorf("%s: sheets %v", lang, got)
		}
		view, err := f.GetSheetView(x.TicketList, 0)
		if err != nil || *view.RightToLeft != (lang == "ar") {
			t.Errorf("%s: right to left %v, %v", lang, view.RightToLeft, err)
		}
		if formula, _ := f.GetCellFormula(x.Rooms, "B3"); formula != "" {
			t.Error("a room name became a formula")
		}
		cell := func(sheet, at string) string { v, _ := f.GetCellValue(sheet, at); return v }
		if cell(x.Rooms, "B3") != "=1+1" || cell(x.TicketList, "B2") != "S1-PC01" || cell(x.TicketList, "C2") != x.Kinds["disk"] ||
			cell(x.TicketList, "H2") != "04/01/2027 08:00" || cell(x.TicketList, "H6") != "" || cell(x.Fleet, "E2") != "8" || cell(x.Fleet, "E3") != x.Unknown {
			t.Errorf("%s: wrong cells: %v", lang, []string{cell(x.Rooms, "B3"), cell(x.TicketList, "H2"), cell(x.Fleet, "E2"), cell(x.Fleet, "E3")})
		}
		if kind, _ := f.GetCellType(x.Rooms, "C2"); kind == excelize.CellTypeSharedString || kind == excelize.CellTypeInlineString {
			t.Error("figures must be numbers")
		}
		_ = f.Close()
	}
}

// typst finds the program. The CI must have it; elsewhere it may be missing.
func typst(t *testing.T) string {
	t.Helper()
	program := os.Getenv("LABPULSE_TYPST")
	if program == "" {
		program = "typst"
	}
	path, err := exec.LookPath(program)
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("typst is needed here")
		}
		t.Skip("typst is not installed: the PDF is only checked by the CI and by make e2e")
	}
	return path
}

func TestPDF(t *testing.T) {
	program := typst(t)
	reports := map[string]Report{"full": january(), "empty": build(Facts{Rooms: []Room{s1}}, &s1, at(1, 0), at(32, 0), at(33, 12))}
	long := facts()
	for i := range 300 { // several pages, with texts that could break the model
		long.Tickets = append(long.Tickets, Ticket{
			Number: int64(i + 10), Device: uuid.New(), Label: `S1-#"]`, Room: &s1.ID, Kind: "*_$\\<b>", Priority: 1, Status: "open", CreatedAt: at(3, 8),
		})
	}
	reports["long"] = build(long, nil, at(1, 0), at(32, 0), at(33, 12))
	for name, r := range reports {
		for lang, x := range languages {
			data, err := pdf(context.Background(), program, layout(r, x, casablanca(t)))
			if err != nil {
				t.Errorf("%s %s: %v", name, lang, err)
				continue
			}
			if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data, []byte("IBMPlexSansArabic")) {
				t.Errorf("%s %s: not a PDF with our font", name, lang)
			}
			if dir := os.Getenv("LABPULSE_KEEP_PDF"); dir != "" {
				_ = os.WriteFile(dir+"/"+name+"-"+lang+".pdf", data, 0o600)
			}
		}
	}
	if _, err := pdf(context.Background(), program, document{Lang: "not a language"}); err == nil || !strings.Contains(err.Error(), "typst") {
		t.Errorf("a failure must be explained: %v", err)
	}
}
