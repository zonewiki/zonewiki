package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The table in docs/spec/users.md that says what a viewer may send lists
// the routes of viewerWrites, no fewer and no more: whoever checks the gate
// against it neither takes a route for a leak nor misses one.
func TestTheSpecListsWhatAViewerMaySend(t *testing.T) {
	t.Parallel()
	const heading = "#### How viewers are kept from writing\n"
	spec, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "spec", "users.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(spec), heading)
	if !found {
		t.Fatalf("docs/spec/users.md has no %q", heading)
	}
	section, _, _ = strings.Cut(section, "\n### ")
	listed := map[string]bool{}
	for line := range strings.Lines(section) {
		if !strings.HasPrefix(line, "| ") {
			continue
		}
		for _, m := range regexp.MustCompile("`((?:[A-Z]+ )?/[^`]*)`").FindAllStringSubmatch(line, -1) {
			listed[m[1]] = true
		}
	}
	for route := range viewerWrites {
		if !listed[route] {
			t.Errorf("a viewer may send %q, and the table in %q doesn't say so", route, strings.TrimSpace(heading))
		}
	}
	for route := range listed {
		if !viewerWrites[route] {
			t.Errorf("the table in %q says a viewer may send %q, and viewerWrites refuses it", strings.TrimSpace(heading), route)
		}
	}
}
