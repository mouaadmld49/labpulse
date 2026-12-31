package reports

import (
	"bytes"
	"errors"
	"strconv"
	"time"

	"github.com/xuri/excelize/v2"
)

// excel makes a workbook with four sheets: summary, rooms, tickets and computers.
// Numbers and dates are real ones, so that people can sort and add them up.
func excel(r Report, t texts, location *time.Location) (_ []byte, err error) {
	f := excelize.NewFile()
	defer func() { err = errors.Join(err, f.Close()) }()
	head, err1 := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"4338B8"}},
		Alignment: &excelize.Alignment{Vertical: "center"},
	})
	title, err2 := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14}})
	format := "dd/mm/yyyy hh:mm"
	date, err3 := f.NewStyle(&excelize.Style{CustomNumFmt: &format})
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	b := &book{f: f, rtl: t.Lang == "ar", head: head, date: date}

	// Excel has no time zones: dates are written in local time.
	local := func(at time.Time) time.Time {
		l := at.In(location)
		return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC)
	}
	hours := func(v *float64) any {
		if v == nil {
			return nil
		}
		return float64(int(*v*10+0.5)) / 10
	}

	s := b.sheet(t.Summary, 34, 24)
	b.row(s, t.Title)
	b.style(s, 1, 1, title)
	b.row(s, t.Period, t.period(r, location))
	b.row(s, t.Room, t.place(r))
	b.row(s, t.MadeAt, local(r.MadeAt))
	b.row(s)
	for _, x := range []struct {
		label string
		value any
	}{
		{t.Computers, r.Total.Computers}, {t.Alerts, r.Total.Alerts}, {t.Critical, r.Total.Critical}, {t.Incidents, r.Total.Incidents},
		{t.Opened, r.Total.Opened}, {t.Closed, r.Total.Closed}, {t.Repaired, r.Total.Repaired}, {t.StillOpen, r.Total.StillOpen},
		{t.RepairTime + " (" + t.Hours + ")", hours(r.Total.RepairHours)},
	} {
		b.row(s, x.label, x.value)
	}
	for _, group := range []struct {
		title string
		lines []Line
		names map[string]string
	}{{t.AlertKinds, r.AlertKinds, t.Rules}, {t.TicketKinds, r.TicketKinds, t.Kinds}} {
		if len(group.lines) == 0 {
			continue
		}
		b.row(s)
		b.header(s, group.title, t.Count)
		for _, l := range group.lines {
			b.row(s, name(group.names, l.Key), l.Count)
		}
	}

	s = b.sheet(t.Rooms, 12, 30, 12, 12, 16, 18, 18, 18, 18, 22, 24)
	b.header(s, "", t.Room, t.Computers, t.Alerts, t.Critical, t.Incidents, t.Opened, t.Closed, t.Repaired, t.StillOpen, t.RepairTime+" ("+t.Hours+")")
	for _, m := range r.Rooms {
		b.row(s, m.Code, m.Name, m.Computers, m.Alerts, m.Critical, m.Incidents, m.Opened, m.Closed, m.Repaired, m.StillOpen, hours(m.RepairHours))
	}
	b.filter(s, 11)

	s = b.sheet(t.TicketList, 8, 16, 26, 12, 20, 20, 20, 20)
	b.header(s, t.Number, t.Computer, t.Problem, t.Priority, t.State, t.Result, t.OpenedAt, t.ClosedAt)
	for _, k := range r.tickets {
		var closed, outcome any
		if k.ClosedAt != nil {
			closed, outcome = local(*k.ClosedAt), name(t.Outcomes, k.Outcome)
		}
		b.row(s, k.Number, k.Label, name(t.Kinds, k.Kind), "P"+strconv.Itoa(k.Priority), name(t.Statuses, k.Status), outcome, local(k.CreatedAt), closed)
	}
	b.filter(s, 8)

	s = b.sheet(t.Fleet, 16, 12, 12, 40, 16, 40, 16)
	b.header(s, t.Computer, t.Score, t.System, t.CPU, t.Memory, t.Disk, t.Year)
	text := func(v string) any {
		if v == "" {
			return t.Unknown
		}
		return v
	}
	for _, c := range r.computers {
		var memory, year any = t.Unknown, t.Unknown
		if c.MemoryBytes > 0 {
			memory = c.MemoryBytes >> 30
		}
		if c.PurchaseYear != nil {
			year = *c.PurchaseYear
		}
		b.row(s, c.Label, c.Score, map[string]string{"windows": "Windows", "linux": "Linux"}[c.OS], text(c.CPU), memory, text(c.Disks), year)
	}
	b.filter(s, 7)

	if b.err != nil {
		return nil, b.err
	}
	var out bytes.Buffer
	if err := f.Write(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// book writes line after line, and remembers the first error.
type book struct {
	f          *excelize.File
	rtl        bool
	head, date int
	sheets     int
	next       map[string]int
	err        error
}

func (b *book) check(err error) {
	if b.err == nil {
		b.err = err
	}
}

func (b *book) sheet(name string, widths ...float64) string {
	if b.sheets == 0 {
		b.next = map[string]int{}
		b.check(b.f.SetSheetName("Sheet1", name))
	} else {
		_, err := b.f.NewSheet(name)
		b.check(err)
	}
	b.sheets++
	b.next[name] = 1
	b.check(b.f.SetSheetView(name, 0, &excelize.ViewOptions{RightToLeft: &b.rtl}))
	for i, w := range widths {
		column, err := excelize.ColumnNumberToName(i + 1)
		b.check(err)
		b.check(b.f.SetColWidth(name, column, column, w))
	}
	return name
}

func (b *book) style(sheet string, column, row, style int) {
	cell, err := excelize.CoordinatesToCellName(column, row)
	b.check(err)
	b.check(b.f.SetCellStyle(sheet, cell, cell, style))
}

func (b *book) row(sheet string, values ...any) {
	row := b.next[sheet]
	b.next[sheet]++
	for i, v := range values {
		cell, err := excelize.CoordinatesToCellName(i+1, row)
		b.check(err)
		switch v := v.(type) {
		case nil:
		case string:
			// Written as a text, never as a formula, even if it starts with "=".
			b.check(b.f.SetCellStr(sheet, cell, v))
		case time.Time:
			b.check(b.f.SetCellValue(sheet, cell, v))
			b.style(sheet, i+1, row, b.date)
		default:
			b.check(b.f.SetCellValue(sheet, cell, v))
		}
	}
}

func (b *book) header(sheet string, labels ...string) {
	row, values := b.next[sheet], make([]any, len(labels))
	for i, l := range labels {
		values[i] = l
	}
	b.row(sheet, values...)
	for i := range labels {
		b.style(sheet, i+1, row, b.head)
	}
}

// filter adds the usual sort arrows, and keeps the first line visible.
func (b *book) filter(sheet string, columns int) {
	last, err := excelize.CoordinatesToCellName(columns, max(1, b.next[sheet]-1))
	b.check(err)
	b.check(b.f.AutoFilter(sheet, "A1:"+last, nil))
	b.check(b.f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}))
}
