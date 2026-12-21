package pages

// A commit made by hand is as written to who reads its store whole; every
// other commit, and every other reader, as before (What a commit says to
// whom in docs/spec/rendering.md).

import (
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// What the hand-made commits of the tests say: a page and a list of dev's,
// and a source naming that page; asWrittenTold: the source to who isn't
// in dev and doesn't read it as written.
const (
	asWrittenSubject = "Point dev/plan at #hiring"
	asWrittenSource  = "https://zone.example/dev/plan"
	asWrittenMarked  = asWrittenSubject + "\n\nAssistant: Claude\nSource: " + asWrittenSource
	asWrittenTold    = "https://a group's page"
	asWrittenHand    = "Rosa Hand <rosa@example.com>"
)

// asWrittenWiki: a public wiki of a repository per space: alice in dev,
// which has the list hiring, and bob in main alone.
func asWrittenWiki(t *testing.T) *Pages {
	t.Helper()
	storeOnDiskOnly(t, "a commit made by hand with git")
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", ""))
	cn.Cfg.Public = store.PublicView
	asWrittenFile(t, cn, "dev/_tasks/lists.json", `{"lists": [{"name": "hiring"}]}`+"\n")
	storetest.GitOn(t, cn.Store, "dev")
	return cn
}

// asWrittenFile: the file rel holds text.
func asWrittenFile(t *testing.T, cn *Pages, rel, text string) string {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

// asWrittenGit: the files (named inside main) added and committed there with
// git, as a hand does; author "": the repository's own, Zonewiki's.
func asWrittenGit(t *testing.T, cn *Pages, author, msg string, files ...string) {
	t.Helper()
	for _, f := range files {
		asWrittenFile(t, cn, "main/"+f, "# "+f+"\n")
	}
	args := []string{"commit", "-q", "-m", msg}
	if author != "" {
		args = append(args, "--author", author)
	}
	for _, a := range [][]string{append([]string{"add", "-f", "--"}, files...), args} {
		if r := storetest.GitIn(t, cn.Store, "main", a...); r.Code != 0 {
			t.Fatalf("git %v: %s", a, r.Stderr)
		}
	}
}

// asWrittenFor: main's file committed by Zonewiki for user ("": for itself).
func asWrittenFor(t *testing.T, cn *Pages, user, msg, file string) {
	t.Helper()
	if err := cn.GitCommit(user, msg, asWrittenFile(t, cn, "main/"+file, "# "+file+"\n")); err != nil {
		t.Fatal(err)
	}
}

// asWrittenRow: the newest row of main's page as user reads it.
func asWrittenRow(t *testing.T, cn *Pages, user string, sharing bool, page string) history.GitEntry {
	t.Helper()
	log, err := cn.PageLog(access.AsUser(user), sharing, filepath.Join(cn.Cfg.Data, "main", page))
	if err != nil || len(log) == 0 {
		t.Fatalf("PageLog(%q, %s): %d rows, %v", user, page, len(log), err)
	}
	return log[0]
}

// By hand, bob, in main alone, reads the page and the list of dev's it
// names, its source too, also beside a file no one is shown. A visitor,
// and bob in sharing mode, read Zonewiki's words for them.
func TestAHandMadeCommitIsAsWrittenInAPagesHistory(t *testing.T) {
	cn := asWrittenWiki(t)
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "a.md")
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "b.md", ".gitignore")
	hidden := access.MsgListChangedHidden.With().String()
	for _, c := range []struct {
		user    string
		sharing bool
		page    string
		msg     string
		source  string
	}{
		{"alice", false, "a.md", asWrittenSubject, asWrittenSource},
		{"bob", false, "a.md", asWrittenSubject, asWrittenSource},
		{"bob", false, "b.md", asWrittenSubject, asWrittenSource},
		{"bob", true, "a.md", hidden, asWrittenTold},
		{"bob", true, "b.md", "Create main/b", ""},
		{store.Visitor, false, "a.md", hidden, asWrittenTold},
		{store.Visitor, false, "b.md", "Create main/b", ""},
	} {
		if e := asWrittenRow(t, cn, c.user, c.sharing, c.page); e.Msg != c.msg || e.Source != c.source {
			t.Errorf("%q, sharing %v, reads %s's %q from %q; want %q from %q", c.user, c.sharing, c.page, e.Msg, e.Source, c.msg, c.source)
		}
	}
}

// What Zonewiki wrote keeps a list's name from who isn't in its space: for
// alice, her undo quoting it, for itself, and a plain git commit, which the
// repository's config signs as Zonewiki. alice, in dev, reads it.
func TestAListsNameStaysHiddenInWhatZonewikiWroteForAPage(t *testing.T) {
	cn := asWrittenWiki(t)
	asWrittenFor(t, cn, "alice", "Update main/a for #hiring", "a.md")
	asWrittenFor(t, cn, "alice", "Undo “Update main/a for #hiring”", "b.md")
	asWrittenFor(t, cn, "", "Save pages before renaming list #hiring", "c.md")
	asWrittenGit(t, cn, "", "By hand for #hiring", "d.md")
	for _, page := range []string{"a.md", "b.md", "c.md", "d.md"} {
		if e := asWrittenRow(t, cn, "bob", false, page); e.Msg != access.MsgListChangedHidden.With().String() {
			t.Errorf("bob reads %s's %q by %q", page, e.Msg, e.Author)
		}
		if e := asWrittenRow(t, cn, "alice", false, page); e.Msg == access.MsgListChangedHidden.With().String() {
			t.Errorf("alice, in dev, reads %s's %q", page, e.Msg)
		}
	}
}
