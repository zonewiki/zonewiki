package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The wiki's zone is asked in one place (zone, ServerZone in
// internal/store/clock.go): code that reads time.Local or calls .Local()
// shows the process's time where the wiki's is meant.
func TestTheZoneIsAskedInOnePlace(t *testing.T) {
	local := regexp.MustCompile(`\btime\.Local\b|\.Local\(\)`)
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
			if code, _, _ := strings.Cut(line, "//"); local.MatchString(code) {
				t.Errorf("%s:%d asks for the process's timezone: use Zone() (the wiki's), or ServerZone()\n\t%s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}
