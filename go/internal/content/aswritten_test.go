package content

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
	"zonewiki/internal/plaintest"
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
func asWrittenWiki(t *testing.T) *Content {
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
func asWrittenFile(t *testing.T, cn *Content, rel, text string) string {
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
func asWrittenGit(t *testing.T, cn *Content, author, msg string, files ...string) {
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
func asWrittenFor(t *testing.T, cn *Content, user, msg, file string) {
	t.Helper()
	if err := cn.GitCommit(user, msg, asWrittenFile(t, cn, "main/"+file, "# "+file+"\n")); err != nil {
		t.Fatal(err)
	}
}

// asWrittenRows: of user's Changes as of filters them, each row's message
// and source by its first file.
func asWrittenRows(t *testing.T, cn *Content, user string, of history.ChangesOf) map[string][2]string {
	t.Helper()
	rows := map[string][2]string{}
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser(user), of, 100)) {
		if len(e.Files) > 0 {
			rows[e.Files[0]] = [2]string{e.Msg, e.Source}
		}
	}
	return rows
}

// asWrittenWant: user's rows of the files are those wanted.
func asWrittenWant(t *testing.T, cn *Content, user string, of history.ChangesOf, want map[string][2]string) {
	t.Helper()
	rows := asWrittenRows(t, cn, user, of)
	for file, w := range want {
		if rows[file] != w {
			t.Errorf("%q, %+v, reads %s's %q, want %q", user, of, file, rows[file], w)
		}
	}
}

// Changes tells a hand-made commit as a page's history does: as written to
// bob, in main alone, in Zonewiki's words to a visitor and in sharing mode.
// Beside a file no one is shown it is written out to bob too, and that file
// listed to no one. What Zonewiki wrote keeps dev's list from bob.
func TestAHandMadeCommitIsAsWrittenInChanges(t *testing.T) {
	cn := asWrittenWiki(t)
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "a.md")
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "b.md", ".gitignore")
	asWrittenFor(t, cn, "alice", "Update main/c for #hiring", "c.md")
	asWrittenFor(t, cn, "", "Save pages before renaming list #hiring", "d.md")
	asWrittenGit(t, cn, "", "By hand for #hiring", "e.md")
	written := [2]string{asWrittenSubject, asWrittenSource}
	hidden := access.MsgListChangedHidden.With().String()
	asWrittenWant(t, cn, "bob", history.ChangesOf{}, map[string][2]string{
		"main/a.md": written, "main/b.md": written, "main/c.md": {hidden}, "main/d.md": {hidden}, "main/e.md": {hidden}})
	asWrittenWant(t, cn, "alice", history.ChangesOf{}, map[string][2]string{
		"main/a.md": written, "main/c.md": {"Update main/c for #hiring"}})
	asWrittenWant(t, cn, "bob", history.ChangesOf{Sharing: true}, map[string][2]string{
		"main/a.md": {"Create main/a", "a private page"}, "main/b.md": {}})
	asWrittenWant(t, cn, store.Visitor, history.ChangesOf{}, map[string][2]string{
		"main/a.md": {hidden, asWrittenTold}, "main/b.md": {"Create main/b"}})
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100)) {
		for _, f := range e.Files {
			if f == "main/.gitignore" {
				t.Errorf("bob is listed %s of %q", f, e.Msg)
			}
		}
	}
}

// The filters by source and by connection list a commit to who reads it as
// written, and to no one told it in Zonewiki's words: exactly the rows that
// show a source. One Zonewiki wrote beside a hidden file is in none.
func TestTheFiltersFollowWhatIsAsWritten(t *testing.T) {
	cn := asWrittenWiki(t)
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "a.md")
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "b.md", ".gitignore")
	asWrittenGit(t, cn, "alice <"+history.AuthorEmail("alice")+">", asWrittenMarked, "c.md", ".gitattributes")
	for _, of := range []history.ChangesOf{{Outside: true}, {Via: "Claude"}, {Assistant: true}} {
		for user, want := range map[string][]string{"alice": {"main/a.md", "main/b.md"}, "bob": {"main/a.md", "main/b.md"}, store.Visitor: {"main/a.md"}} {
			rows, all := asWrittenRows(t, cn, user, of), asWrittenRows(t, cn, user, history.ChangesOf{})
			if len(rows) != len(want) {
				t.Errorf("%q, %+v: %v, want %v", user, of, rows, want)
			}
			for _, f := range want {
				if rows[f][1] == "" {
					t.Errorf("%q, %+v: %s isn't listed with its source: %v", user, of, f, rows)
				}
			}
			for f, r := range all {
				if _, listed := rows[f]; listed != (r[1] != "") {
					t.Errorf("%q, %+v: %s, source %q, listed %v", user, of, f, r[1], listed)
				}
			}
		}
	}
}

// Each row by its own store: in one list alice, in dev and main, reads both
// hand-made commits as written; bob main's alone, and has no row of dev's.
// Given dev alone, alice's connection reads dev's and has no row of main's.
func TestEachRowIsAsWrittenByItsOwnStore(t *testing.T) {
	cn := asWrittenWiki(t)
	asWrittenGit(t, cn, asWrittenHand, asWrittenSubject, "a.md")
	asWrittenFile(t, cn, "dev/a.md", "# A\n")
	for _, a := range [][]string{{"add", "a.md"}, {"commit", "-q", "--author", asWrittenHand, "-m", "Take ~/bob/home/x in"}} {
		if r := storetest.GitIn(t, cn.Store, "dev", a...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	main, dev := [2]string{asWrittenSubject}, [2]string{"Take ~/bob/home/x in"}
	asWrittenWant(t, cn, "alice", history.ChangesOf{}, map[string][2]string{"main/a.md": main, "dev/a.md": dev})
	asWrittenWant(t, cn, "bob", history.ChangesOf{}, map[string][2]string{"main/a.md": main, "dev/a.md": {}})
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice").WithSpaces([]string{"dev"}), history.ChangesOf{}, 100)) {
		if e.Sha.Store != "dev" || e.Files[0] == "dev/a.md" && e.Msg != dev[0] {
			t.Errorf("a connection given dev reads %s's %q", e.Sha.Store, e.Msg)
		}
	}
}
