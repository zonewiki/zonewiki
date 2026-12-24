package pages

// A commit made by hand is as written to who reads its store whole; every
// other commit, and every other reader, as before (What a commit says to
// whom in docs/spec/rendering.md).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
		{"bob", true, "a.md", "Create main/a", "a private page"},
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

// asWrittenOwnHidden: main's page, committed by Zonewiki for itself, keeps
// the list's name from bob and shows no author.
func asWrittenOwnHidden(t *testing.T, cn *Pages) {
	t.Helper()
	asWrittenFor(t, cn, "", "Save pages before renaming list #hiring", "own.md")
	if e := asWrittenRow(t, cn, "bob", false, "own.md"); e.Msg != access.MsgListChangedHidden.With().String() || e.Author != "" {
		t.Errorf("bob reads Zonewiki's own %q by %q", e.Msg, e.Author)
	}
}

// Zonewiki's own commit is its own in a repository whose config names
// someone else, name and address, which a start keeps.
func TestZonewikisOwnCommitIsNotByHandUnderAnotherConfig(t *testing.T) {
	cn := asWrittenWiki(t)
	for _, kv := range [][2]string{{"user.name", "Host Person"}, {"user.email", "host@example.com"}} {
		if r := storetest.GitIn(t, cn.Store, "main", "config", kv[0], kv[1]); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	asWrittenOwnHidden(t, cn)
}

// So it is where the server was started with an author of git's in its
// environment (read once per process, so in a run of its own).
func TestZonewikisOwnCommitIsNotByHandUnderAnotherEnvironment(t *testing.T) {
	storeOnDiskOnly(t, "git's environment")
	if os.Getenv("ZONE_AS_WRITTEN_ENV") != "" {
		asWrittenOwnHidden(t, asWrittenWiki(t))
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "ZONE_AS_WRITTEN_ENV=1", "GIT_AUTHOR_NAME=Host Person", "GIT_AUTHOR_EMAIL=host@example.com")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS") {
		t.Fatalf("the run with an author in its environment: %v\n%s", err, out)
	}
}

// A commit Zonewiki made before it named its author, under git's user.name
// then, is told by its address: bob isn't told the list, alice is.
func TestAnOlderCommitAtZonewikisAddressIsNotByHand(t *testing.T) {
	cn := asWrittenWiki(t)
	msg := "Save pages before renaming list #hiring"
	asWrittenGit(t, cn, "Host Person <"+history.OwnEmail+">", msg, "a.md")
	if e := asWrittenRow(t, cn, "bob", false, "a.md"); e.Msg != access.MsgListChangedHidden.With().String() {
		t.Errorf("bob reads %q by %q", e.Msg, e.Author)
	}
	if e := asWrittenRow(t, cn, "alice", false, "a.md"); e.Msg != msg {
		t.Errorf("alice, in dev, reads %q", e.Msg)
	}
}

// The Source of Zonewiki's own commit for a user names the page it writes
// whole, a space in its name too, as the message beside it does: CommitSaid
// gives both the commit's files the reader sees.
func TestACommitsSourceNamesItsOwnPageWhole(t *testing.T) {
	cn := asWrittenWiki(t)
	const source = "main/how to quit/plan (2nd part)"
	asWrittenFor(t, cn, "alice", "Update main/how to quit/plan\n\nAssistant: Claude\nSource: "+source, "how to quit/plan.md")
	if e := asWrittenRow(t, cn, "bob", false, "how to quit/plan.md"); e.Msg != "Update main/how to quit/plan" || e.Source != source {
		t.Errorf("bob reads %q from %q", e.Msg, e.Source)
	}
}

// A hand-made commit whose files aren't known is told in Zonewiki's words
// to who reads its store whole too: nothing says that they see all of it.
func TestAHandMadeCommitOfUnknownFilesIsNotAsWritten(t *testing.T) {
	cn := asWrittenWiki(t)
	asWrittenGit(t, cn, asWrittenHand, asWrittenMarked, "a.md")
	bob, row := access.AsUser("bob"), asWrittenRow(t, cn, "bob", false, "a.md")
	for unknown, source := range map[bool]string{false: asWrittenSource, true: ""} {
		m := history.CommitMark{Source: asWrittenSource}
		split := history.CommitSplit{Seen: []history.FileChange{{Path: "main/a.md", Kind: 'A'}}, Unknown: unknown, AsWritten: true}
		got := cn.CommitSaid(bob, cn.ShownAt(cn.PastSeer(bob), false), row.Sha, asWrittenSubject, &m, split, nil, &Renames{}, cn.ListsUnsaid(bob, false))
		if (got == asWrittenSubject) == unknown || m.Source != source {
			t.Errorf("files unknown %v: bob reads %q from %q", unknown, got, m.Source)
		}
	}
}
