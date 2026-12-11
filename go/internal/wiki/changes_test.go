package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// changesSay: the messages of user's Changes, one per line.
func changesSay(wk *Wiki, user string) string {
	var out []string
	for _, e := range must(wk.WikiChanges(access.AsUser(user), ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

// Once every user is gone from the settings, the history still tells a
// commit's words only to who sees all its files: a reader who sees one page
// of a commit that also wrote alice's own folder reads it without them,
// as with users; Changes the same. And the search index's split follows
// the settings then too (placesKey never "").
func TestTheHistoryHidesWordsOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice")
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Skip("no git")
	}
	var paths []string
	for _, rel := range []string{"p.md", "spaces/~/alice/x.md"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte("# "+rel+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := wk.GitCommit("alice", "Write the quokkasecret plan", paths...); err != nil {
		t.Fatal(err)
	}
	wk.Settings().Users = nil
	if wk.placesKey() == "" {
		t.Error("placesKey without users: \"\", so a change of the settings splits nothing again")
	}
	for _, a := range []access.Asker{{}, access.AsUser("bob")} {
		log := must(wk.PageLog(a, filepath.Join(wk.Cfg.Data, "p.md")))
		if len(log) == 0 {
			t.Errorf("%q is told no history of p: the test asks nothing", a.Name)
		}
		for _, e := range log {
			if strings.Contains(e.Msg, "quokkasecret") {
				t.Errorf("%q reads p's history: %q", a.Name, e.Msg)
			}
		}
		for _, e := range must(wk.WikiChanges(a, ChangesOf{}, 10)) {
			if strings.Contains(e.Msg, "quokkasecret") {
				t.Errorf("%q reads Changes: %q", a.Name, e.Msg)
			}
		}
	}
	// Zonewiki itself, which may see all, still reads the words: the test asks something.
	if log := must(wk.GitLogAll("", nil, 4, nil, nil)); len(log) == 0 || !strings.Contains(log[0].Msg, "quokkasecret") {
		t.Fatalf("the commit: %+v", log)
	}
}
