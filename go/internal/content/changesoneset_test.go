package content

import (
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
)

// Changes in sharing mode lists no commit when the settings are swapped
// between two of its files, each set hiding the other one: neither set
// shows it, nor its message.
func TestChangesAreWorkedOutOfOneSet(t *testing.T) {
	t.Parallel()
	const message = "Secret merger plan"
	cn := importOpContent(t)
	accesstest.Land(t, cn.Access, "alice", message, map[string]string{"main/a/q.md": "# Q\n", "main/b/r.md": "# R\n"})
	hiding := func(folders ...string) *people.Settings {
		s := *cn.Settings()
		s.NoshareFolder, s.NoshareTags = folders, nil
		return &s
	}
	for name, c := range map[string]struct {
		from, to *people.Settings
		listed   bool
	}{
		"q hidden, then r": {hiding("main/a/"), hiding("main/b/"), false},
		"r hidden, then q": {hiding("main/b/"), hiding("main/a/"), false},
		"nothing hidden":   {hiding(), hiding(), true},
	} {
		cn.Current.Store(c.from)
		past, swapped := cn.PastSeer(access.AsUser("alice")), false
		shown := cn.ShownAt(past, true)
		entries, err := cn.changesShown(past, history.ChangesOf{Sharing: true}, 20, func(sha, path string) bool {
			seen := shown(sha, path)
			if !swapped && (path == "main/a/q.md" || path == "main/b/r.md") {
				swapped = true
				cn.Current.Store(c.to)
			}
			return seen
		})
		if err != nil || !swapped {
			t.Fatalf("%s: swapped %v, %v", name, swapped, err)
		}
		listed := false
		for _, e := range entries {
			listed = listed || strings.Contains(e.Msg, message)
		}
		if listed != c.listed {
			t.Errorf("%s: listed %v, want %v: %+v", name, listed, c.listed, entries)
		}
	}
}
