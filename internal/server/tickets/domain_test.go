package tickets

import (
	"strings"
	"testing"
)

func TestPriority(t *testing.T) {
	want := map[Level]int{
		{3, 3}: 1, {3, 2}: 2, {2, 3}: 2, {2, 2}: 3, {3, 1}: 3, {1, 3}: 3, {2, 1}: 4, {1, 2}: 4, {1, 1}: 4,
	}
	for l, p := range want {
		if got := l.Priority(); got != p {
			t.Errorf("%v: got P%d, want P%d", l, got, p)
		}
	}
	for _, bad := range []Level{{0, 1}, {1, 4}, {-1, 2}} {
		if bad.valid() {
			t.Errorf("%v must be refused", bad)
		}
	}
	for _, k := range visitorKinds {
		if !levels[k].valid() {
			t.Errorf("no level for %s", k)
		}
	}
}

func TestRaised(t *testing.T) {
	for p, want := range map[int]int{1: 1, 2: 1, 3: 2, 4: 3} {
		if raised(p) != want {
			t.Errorf("P%d becomes P%d", p, raised(p))
		}
	}
}

func TestCleanText(t *testing.T) {
	if got, ok := cleanText("  bon\x00jour\r\n\x1b[31mà tous\xff ", 100); !ok || got != "bonjour\n[31mà tous" {
		t.Errorf("got %q, %v", got, ok)
	}
	if _, ok := cleanText(strings.Repeat("ش", 100), 100); !ok {
		t.Error("the limit counts letters, not bytes")
	}
	if _, ok := cleanText(strings.Repeat("a", 101), 100); ok {
		t.Error("too long")
	}
}

func TestPageIsComplete(t *testing.T) {
	fr, ar := languages["fr"], languages["ar"]
	for _, k := range visitorKinds {
		if fr.Kinds[k] == "" || ar.Kinds[k] == "" {
			t.Errorf("no text for %s", k)
		}
	}
	for code := range fr.Errors {
		if ar.Errors[code] == "" {
			t.Errorf("error %s is not translated", code)
		}
	}
	total := 0
	for _, name := range []string{"report.html", "report.css", "report.js"} {
		data, err := pageFiles.ReadFile("page/" + name)
		if err != nil {
			t.Fatal(err)
		}
		total += len(data)
	}
	if total > 20_000 { // the limit is 100 KB, but there is no reason to come near it
		t.Errorf("the page weighs %d bytes", total)
	}
}
