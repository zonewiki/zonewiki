package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The wiki's zone is asked in one place (zone, ServerZone in
// internal/store/clock.go): code that reads time.Local or calls .Local()
// shows the process's time where the wiki's is meant, and so does a file's
// ModTime(), a time.Unix(…) or time.Now() formatted as it comes in the same
// call; one kept in a variable first isn't seen.
var processZoneRE = regexp.MustCompile(`\btime\.Local\b|\.Local\(\)|\b(ModTime|time\.Now)\(\)\.Format\(|` +
	`\btime\.Unix(Milli|Micro)?\(([^()]|\([^()]*\))*\)\.Format\(`)

// asksProcessZone: the line of code (its comment aside) shows a time in the
// process's zone.
func asksProcessZone(line string) bool {
	code, _, _ := strings.Cut(line, "//")
	return processZoneRE.MatchString(code)
}

// No line outside clock.go shows a time in the process's zone.
func TestTheZoneIsAskedInOnePlace(t *testing.T) {
	files := packagePaths(t)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "internal/store/clock.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if asksProcessZone(line) {
				t.Errorf("%s:%d asks for the process's timezone: use Zone() (the wiki's), or ServerZone()\n\t%s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Each plant the guard is to refuse is refused, and the wiki's zone passes.
func TestTheZoneGuardRefusesItsPlants(t *testing.T) {
	for _, c := range []struct {
		line    string
		refused bool
	}{
		{`at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.Local)`, true},
		{`day := at.Local().Format("2006-01-02")`, true},
		{`day := fi.ModTime().Format("2006-01-02")`, true},
		{`day := time.Now().Format("2006-01-02")`, true},
		{`day := time.Unix(last.At, 0).Format("2006-01-02")`, true},
		{`day := time.UnixMilli(st.At()).Format("2006-01-02")`, true},
		{`day := time.Unix(last.At, 0).In(st.Zone()).Format("2006-01-02")`, false},
		{`day := fi.ModTime().In(st.Zone()).Format("2006-01-02")`, false},
		{`now := time.Now().In(loc).Format("15:04")`, false},
		{`stamp := fi.ModTime().UTC().Format(time.RFC3339)`, false},
		{`return at // never time.Local`, false},
	} {
		if got := asksProcessZone(c.line); got != c.refused {
			t.Errorf("%s: refused %v, want %v", c.line, got, c.refused)
		}
	}
}
