package content

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// brokenPastWiki: alice in zeta, bob in dev and zeta, dana an admin in
// neither. In each space a page changed, one deleted, one deleted and made
// again and one left uncommitted, a page moved from dev to zeta and one
// back; alice's private space old, its file gone since, with a page
// deleted and one there.
func brokenPastWiki(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, map[string]string{"main/index": "# M\n", "dev/index": "# D\n", "zeta/index": "# Z\n", "dev/n": "# N\n", "zeta/n": "# N\n",
		"~/alice/home/index": "# A\n", "~/bob/home/index": "# B\n", "~/alice/old/index": "# O\n"})
	accesstest.Groups(t, cn.Access, nil, "alice:zeta", "bob:dev,zeta", "dana")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, "~alice/old", "title = Old\n")
	storetest.GitOn(t, cn.Store)
	for _, folder := range []string{"main", "dev", "zeta", "~/alice/old"} {
		text := "# Gone\n"
		accesstest.Land(t, cn.Access, "bob", "Create "+folder+"'s", map[string]*string{folder + "/gone.md": &text, folder + "/kept.md": &text})
		accesstest.Land(t, cn.Access, "bob", "Delete "+folder+"'s", map[string]*string{folder + "/gone.md": nil, folder + "/kept.md": nil})
		accesstest.Land(t, cn.Access, "bob", "Bring back "+folder+"'s", map[string]*string{folder + "/kept.md": &text})
	}
	text := "# Moves\n"
	accesstest.Land(t, cn.Access, "bob", "Create out", map[string]*string{"dev/out.md": &text})
	accesstest.Land(t, cn.Access, "bob", "Create in", map[string]*string{"zeta/in.md": &text})
	bob, ph := access.AsUser("bob"), sharedtest.HoldPages(t, cn)
	for from, to := range map[string]string{"dev/out": "zeta/out", "zeta/in": "dev/in"} {
		_, _, err := cn.RenamePageOp(ph, bob, from, to, "", "")
		if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
			_, _, err = cn.RenamePageOp(ph, bob, from, to, "", ask.Digest())
		}
		if err != nil {
			t.Fatalf("%s to %s: %v", from, to, err)
		}
	}
	x1Draft(t, cn, "dev/n.md", "bob")
	x1Draft(t, cn, "zeta/n.md", "bob")
	file := cn.StatePath(people.SpaceFilesDir, "~alice", "old")
	if err := os.Rename(file, file+".away"); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	t.Cleanup(func() { // the check at the test's end wants each page in a space
		_ = os.Rename(file+".away", file)
		cn.TakeSpacesNow()
	})
	return cn
}

// brokenPastDamages: the ways dev breaks: on git its folder shut or its
// objects gone, on SQLite a page's row, a draft's time, the row of a
// change. The history says nothing then where past, the list of
// uncommitted files where drafts.
var brokenPastDamages = map[string]struct {
	do           func(t *testing.T, cn *Content)
	past, drafts bool
}{
	"folder": {func(t *testing.T, cn *Content) {
		dev := brokenPastOnGit(t, cn)
		if err := os.Chmod(dev, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dev, 0o755) })
	}, true, true},
	"objects": {func(t *testing.T, cn *Content) {
		objects := filepath.Join(brokenPastOnGit(t, cn), ".git", "objects")
		if err := os.Rename(objects, objects+"-away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(objects, 0o755); err != nil {
			t.Fatal(err)
		}
	}, true, true},
	"stamp":    {brokenPastRow("UPDATE entries SET stamp = 'broken' WHERE rel = 'dev/index.md'"), false, false},
	"modified": {brokenPastRow("UPDATE entries SET modified = 'broken' WHERE rel = 'dev/n.md'"), false, true},
	"change":   {brokenPastRow("UPDATE changes SET how = 'broken' WHERE rel = 'dev/kept.md'"), true, false},
}

// brokenPastOnGit: dev's folder; the test skipped in the SQLite store.
func brokenPastOnGit(t *testing.T, cn *Content) string {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("git's damage")
	}
	return filepath.Join(cn.Cfg.Data, "dev")
}

// brokenPastRow: a damage of rows by the statement; skipped on git.
func brokenPastRow(statement string) func(t *testing.T, cn *Content) {
	return func(t *testing.T, cn *Content) {
		t.Helper()
		if !storetest.KeptWhole() {
			t.Skip("a row's damage")
		}
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)&_pragma=foreign_keys(0)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		res, err := db.Exec(statement)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := res.RowsAffected(); n < 1 || err != nil {
			t.Fatalf("%s: %d rows, %v", statement, n, err)
		}
	}
}

// brokenPastAnswers: what user is told of the past: Changes by each
// filter, Deleted Pages, and the uncommitted files they see; an error as
// "error" (its words are for the log alone; those of Deleted Pages may
// name a place).
func brokenPastAnswers(cn *Content, user access.Asker) map[string]string {
	out := map[string]string{}
	say := func(ask string, got any, err error) {
		out[ask] = fmt.Sprintf("%+v", got)
		if err != nil {
			out[ask] = "error"
			if ask != "deleted" && strings.Contains(err.Error(), "dev") || ask != "deleted" && strings.Contains(err.Error(), cn.Cfg.Data) {
				out[ask] = "error naming a place: " + err.Error()
			}
		}
	}
	for ask, of := range map[string]history.ChangesOf{"changes": {}, "by bob": {By: "bob"}, "since": {Since: "2020-01-01"}, "watched": {Watched: true},
		"under main": {Under: "main"}, "under zeta": {Under: "zeta"}, "under dev": {Under: "dev"}, "under nosuch": {Under: "nosuch"}, "under ~": {Under: "~"}} {
		log, err := cn.WikiChanges(user, of, 100)
		for i := range log {
			log[i].Rel = "" // "3 seconds ago"
		}
		say(ask, log, err)
	}
	deleted, err := cn.DeletedPagesFor(&shared.Req{User: user})
	say("deleted", deleted, err)
	files, err := cn.UncommittedEntries(user)
	var seen []string
	for _, f := range files {
		if cn.CanSeePath(user, f.Filepath) {
			seen = append(seen, f.Filepath+" "+f.Title)
		}
	}
	say("uncommitted", seen, err)
	return out
}

// dev broken changes no word of Changes, Deleted Pages and the
// uncommitted files for who doesn't see it, a page moved out of it or into
// it among them; who asks for dev by name is answered as of a name that
// isn't there. Bob, who sees dev, is refused what lies in it, never told
// less, and still gets his other spaces'.
func TestThePastPastABrokenSpaceOnSQLiteToo(t *testing.T) {
	narrow := access.AsUser("bob").WithSpaces([]string{"main"})
	narrow.NoPrivate = true
	outside := map[string]access.Asker{"alice": access.AsUser("alice"), "dana, an admin": access.AsUser("dana"), "a visitor": access.AsUser(store.Visitor), "bob for main": narrow}
	for name, broken := range brokenPastDamages {
		t.Run(name, func(t *testing.T) {
			cn := brokenPastWiki(t)
			bob, before := access.AsUser("bob"), map[string]map[string]string{}
			for who, user := range outside {
				before[who] = brokenPastAnswers(cn, user)
			}
			for ask, want := range map[string]string{"changes": "Delete zeta's", "deleted": "zeta/gone", "uncommitted": "zeta/n.md"} {
				if got := before["alice"][ask]; !strings.Contains(got, want) || strings.Contains(got, "Slug:dev/") {
					t.Fatalf("alice's %s before: %s; want %s", ask, got, want)
				}
			}
			bobs := brokenPastAnswers(cn, bob)
			broken.do(t, cn)
			for who, user := range outside {
				now := brokenPastAnswers(cn, user)
				if !maps.Equal(now, before[who]) {
					for ask, got := range now {
						if got != before[who][ask] {
							t.Errorf("%s, %s: %s\nwant as before: %s", who, ask, got, before[who][ask])
						}
					}
				}
				if now["under dev"] != now["under nosuch"] {
					t.Errorf("%s, under dev: %s; want as under a name that isn't there: %s", who, now["under dev"], now["under nosuch"])
				}
			}
			now := brokenPastAnswers(cn, bob)
			refused := map[string]bool{"changes": broken.past, "by bob": broken.past, "since": broken.past,
				"under dev": broken.past, "deleted": name != "change", "uncommitted": broken.drafts}
			for ask, got := range now {
				want := bobs[ask]
				if refused[ask] {
					want = "error"
				}
				if got != want {
					t.Errorf("bob, %s: %s\nwant %s", ask, got, want)
				}
			}
		})
	}
}

// Changes' paths are asked of the folders alone: one in them stays, a
// folder above some is those, any other goes, never read as the whole.
func TestChangesInNarrowsThePaths(t *testing.T) {
	folders := []string{"main", "zeta", "~/alice/home", "~/alice/old"}
	for _, c := range []struct{ paths, folders, want []string }{
		{nil, []string{""}, []string{"/"}},
		{[]string{"dev/"}, []string{""}, []string{"dev/"}},
		{nil, folders, []string{"main/", "zeta/", "~/alice/home/", "~/alice/old/"}},
		{[]string{"/"}, []string{"main"}, []string{"main/"}},
		{[]string{"main/", "main/x/", "zeta/a.md", "dev/", "dev/a.md", "zet/", "zeta.md"}, folders, []string{"main/", "main/x/", "zeta/a.md"}},
		{[]string{"~/alice/"}, folders, []string{"~/alice/home/", "~/alice/old/"}},
		{[]string{"~/alice/old/x/"}, []string{"main", "~/alice"}, []string{"~/alice/old/x/"}},
		{nil, nil, nil},
	} {
		if got := changesIn(c.paths, c.folders); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%q in %q: %q, want %q", c.paths, c.folders, got, c.want)
		}
	}
	if !changesScope(nil).Empty() {
		t.Error("no paths: want the scope that is nothing")
	}
	if in := changesScope([]string{"/"}); fmt.Sprint(in) != fmt.Sprint(storage.Whole()) {
		t.Errorf("/: %v, want the whole wiki", in)
	}
}

// The exception: a message that may name a list is hidden from everyone
// while the lists of one space can't be read, from alice, who doesn't see
// that space, too; her Changes are listed all the same.
func TestAListsNameIsHiddenFromAllPastABrokenSpace(t *testing.T) {
	cn := brokenPastWiki(t)
	text, alice := "# L\n", access.AsUser("alice")
	accesstest.Land(t, cn.Access, "bob", "Rename list #hall to #plank", map[string]*string{"zeta/l.md": &text})
	named := func() (rows int, hall bool) {
		log := plaintest.Must(cn.WikiChanges(alice, history.ChangesOf{}, 100))
		for _, e := range log {
			hall = hall || strings.Contains(e.Msg, "hall")
		}
		return len(log), hall
	}
	before, hall := named()
	if !hall {
		t.Fatal("alice reads no list's name before")
	}
	brokenPastDamages["folder"].do(t, cn)
	if rows, hall := named(); hall || rows != before {
		t.Errorf("alice's Changes: %d rows, want %d; the list named: %v, want hidden", rows, before, hall)
	}
}

// A commit made by hand in bob's name, under another address, is no undo
// of his, though it has an undo's words; the same by Zonewiki for him is.
func TestAnUndoMadeByHandInAnothersNameIsNotTheirs(t *testing.T) {
	storeOnDiskOnly(t, "a commit made by hand with git, under another address")
	cn := testContent(t, map[string]string{"main/index": "# M\n"})
	accesstest.Groups(t, cn.Access, nil, "bob")
	storetest.GitOn(t, cn.Store)
	undo := commitwords.ChangeUndone.Words("abc1234", "Update main/p")
	for address, bobs := range map[string]bool{"other@x": false, history.AuthorEmail("bob"): true} {
		if r := storetest.GitIn(t, cn.Store, "main", "commit", "-q", "--allow-empty", "--author", "bob <"+address+">", "-m", undo); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if got := cn.OwnUndo(access.AsUser("bob"), versionAtHead(t, cn, "main/index.md")+"@main"); got != bobs {
			t.Errorf("made by bob <%s>: bob's own undo: %v, want %v", address, got, bobs)
		}
	}
}

// An undo is told of to the one who made it alone, themselves or through
// an assistant: not another's, not one a second user co-wrote, not a
// commit that is no undo, and not what names no commit.
func TestAnOwnUndoIsItsMakersAloneOnSQLiteToo(t *testing.T) {
	cn := testContent(t, map[string]string{"main/index": "# M\n"})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	storetest.GitOn(t, cn.Store)
	bob, undo := access.AsUser("bob"), commitwords.ChangeUndone.Words("abc1234", "Update main/p")
	for i, c := range []struct {
		author, message string
		bobs            bool
	}{
		{"bob", undo, true},
		{"bob", undo + "\n\nAssistant: Claude", true},
		{"bob", undo + "\n\nCo-authored-by: bob <bob@zone>", true},
		{"bob", undo + "\n\nCo-authored-by: alice <alice@zone>", false},
		{"alice", undo, false},
		{"bob", "Update main/p", false},
	} {
		text := fmt.Sprintf("# P %d\n", i)
		sha := accesstest.Land(t, cn.Access, c.author, c.message, map[string]*string{"main/p.md": &text})
		if got := cn.OwnUndo(bob, " "+versionAtText(t, cn, "main/p.md", sha)+" "); got != c.bobs {
			t.Errorf("%s's %q is bob's own undo: %v, want %v", c.author, c.message, got, c.bobs)
		}
	}
	for _, sha := range []string{"", "nosuch", strings.Repeat("0", 40) + "@main", strings.Repeat("0", 40) + "@nosuch"} {
		if cn.OwnUndo(bob, sha) {
			t.Errorf("%q is an undo", sha)
		}
	}
}
