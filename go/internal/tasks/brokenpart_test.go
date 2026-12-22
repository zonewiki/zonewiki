package tasks

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// brokenListWiki: alice in zeta, bob in dev and zeta, carol in dev alone,
// the list board in zeta and hall in the main space (every page of dev
// may name hall, none board), each named by a page beside it; bob's draft
// in dev. dev then broken the way how: on git its folder shut or its git
// objects gone, on SQLite a page's stamp or the draft's time damaged.
func brokenListWiki(t *testing.T, how string) *Tasks {
	t.Helper()
	pages := map[string]string{"dev/b": "# B\n", "dev/n": "# N\n", "zeta/p": "# P\n\n[[tasks: list=zeta/board]]\n", "main/p": "# P\n\n[[tasks: list=main/hall]]\n"}
	var cn *Tasks
	if how == "stamp" || how == "modified" {
		x4WrapStores(t, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store { return s })
		cn = testTasks(t, nil)
		for slug, text := range pages {
			movesPutFile(t, cn, slug+".md", []byte(text))
		}
	} else {
		if writersSQLiteOpen != nil {
			t.Skip("git's damage: run in the build without the tag")
		}
		cn = testTasks(t, pages)
	}
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("carol", "")+entriesUser("dana", "role = admin\n"))
	writeSpace(t, cn, "dev", "members = bob, carol\n")
	writeSpace(t, cn, "zeta", "members = alice:owns, bob\n")
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "board", false, false, "zeta", ""); err != nil {
			t.Fatal(err)
		}
		mustList(t, ph, cn, "dana", "hall", false)
	})
	draft := "# N\n\nbob's\n"
	_, err := cn.LandWrites(t.Context(), store.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "dev/n.md", Text: &draft}}})
	if err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(cn.Cfg.Data, "dev")
	switch how {
	case "folder":
		err = os.Chmod(dev, 0)
		t.Cleanup(func() { _ = os.Chmod(dev, 0o755) })
	case "objects":
		if err = os.Rename(filepath.Join(dev, ".git", "objects"), filepath.Join(dev, ".git", "objects-away")); err == nil {
			err = os.Mkdir(filepath.Join(dev, ".git", "objects"), 0o755)
		}
	case "stamp":
		err = brokenListSet(cn, "stamp", "dev/b.md")
	case "modified":
		err = brokenListSet(cn, "modified", "dev/n.md")
	}
	if err != nil {
		t.Fatal(err)
	}
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "AGENTS.md")})
	return cn
}

// brokenListSet damages the column col of the row of rel in cn's SQLite store.
func brokenListSet(cn *Tasks, col, rel string) error {
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("UPDATE entries SET "+col+" = 'broken' WHERE rel = ?", rel)
	return err
}

// A task is written in zeta and in the main space past a dev that can't be
// read; by who sees it too, but where dev's own tasks, which a new one is
// ordered among, can't be read.
func TestATaskWriteGoesOnPastASpaceThatCantBeReadOnSQLiteToo(t *testing.T) {
	for _, how := range []string{"folder", "objects", "stamp", "modified"} {
		t.Run(how, func(t *testing.T) {
			cn := brokenListWiki(t, how)
			for user, list := range map[string]string{"alice": "zeta/board", "bob": "zeta/board", "dana": "main/hall"} {
				data := jsonobj.Obj{}
				data.Set("title", user+"'s")
				data.Set("list", list)
				if _, err := cn.CreateTask(access.AsUser(user), data, "Create"); (err != nil) != (how == "folder" && user == "bob") {
					t.Errorf("%s's task in %s: %v", user, list, err)
				}
			}
		})
	}
}

// A list of zeta, which not every reader of dev sees, is renamed past a dev
// that can't be read, by who sees dev too; one of the main space, which
// pages and tasks of dev may name, is refused where they can't be listed,
// with nothing renamed, and renamed where only dev's history is broken.
func TestAListsRenameAsksOnlyTheSpacesItsNameFollowsIntoOnSQLiteToo(t *testing.T) {
	for _, how := range []string{"folder", "objects", "stamp", "modified"} {
		for _, c := range []struct{ who, list, page string }{{"alice", "zeta/board", "zeta/p"}, {"bob", "zeta/board", "zeta/p"}, {"dana", "main/hall", "main/p"}} {
			t.Run(how+"/"+c.who, func(t *testing.T) {
				cn := brokenListWiki(t, how)
				if c.who == "bob" {
					writeSpace(t, cn, "zeta", "members = alice, bob:owns\n")
				}
				unlisted := c.list == "main/hall" && how != "objects"
				_, err := cn.RenameListOp(sharedtest.HoldPages(t, cn), access.AsUser(c.who), c.list, "plank", "")
				if unlisted != (err != nil) || unlisted && how != "folder" && err.Error() != refusal.Refuse(shared.MsgRenamePagesUnlisted).Error() {
					t.Errorf("%v; refused wanted: %v", err, unlisted)
				}
				text, _, rerr := cn.PageStore().Read(t.Context(), c.page)
				if rerr != nil || strings.Contains(text, "plank") == unlisted {
					t.Errorf("%s: %q, %v", c.page, text, rerr)
				}
			})
		}
	}
}
