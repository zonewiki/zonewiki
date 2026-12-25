package tasks

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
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
		storetest.WrapStores(t, writersSQLiteOpen, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store { return s })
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
	accesstest.TakeConfig(t, cn.Access, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("carol", "")+storetest.EntriesUser("dana", "role = admin\n"))
	accesstest.WriteSpace(t, cn.Access, "dev", "members = bob, carol\n")
	accesstest.WriteSpace(t, cn.Access, "zeta", "members = alice:owns, bob\n")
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
					accesstest.WriteSpace(t, cn.Access, "zeta", "members = alice, bob:owns\n")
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

// A page of dev naming the list of the main space, dev's git broken: who
// doesn't see dev renames the list as if no page there named it, dev's page
// left as it is; who sees dev is refused, nothing renamed.
func TestAListsRenameTellsNoOneOfAPageTheyDontSee(t *testing.T) {
	for _, sees := range []bool{false, true} {
		t.Run(fmt.Sprintf("sees dev %v", sees), func(t *testing.T) {
			cn := brokenListWiki(t, "objects")
			if sees {
				accesstest.WriteSpace(t, cn.Access, "dev", "members = bob, carol, dana\n")
			}
			named := "# B\n\n[[tasks: list=main/hall]]\n"
			movesPutFile(t, cn, "dev/b.md", []byte(named))
			ph := sharedtest.HoldPages(t, cn)
			var done *listRename
			var err error
			logged := plaintest.StderrOf(t, func() { done, err = cn.RenameListOp(ph, access.AsUser("dana"), "main/hall", "plank", "") })
			if (err != nil) != sees {
				t.Errorf("%+v, %v; refused wanted: %v", done, err, sees)
			}
			if left := strings.Count(logged, "its pages in dev, which the user doesn't see, are left as they are"); left != 1 && !sees || left != 0 && sees {
				t.Errorf("logged %d times that dev's pages are left:\n%s", left, logged)
			}
			if text, _, err := cn.PageStore().Read(t.Context(), "main/p"); err != nil || strings.Contains(text, "plank") == sees {
				t.Errorf("main/p: %q, %v", text, err)
			}
			if text, _, err := cn.PageStore().Read(t.Context(), "dev/b"); err != nil || text != named {
				t.Errorf("dev/b: %q, %v", text, err)
			}
		})
	}
}

// brokenListLocked: a list's rename or move, op, refused as a commit of
// the drafts kept first fails (locked: the space whose index a stopped git
// left locked): the pages naming the list, each a draft of another's, the
// registries and the drafts as they were, and the pages' next commit is
// still their writers'. ref: the list as the pages name it.
func brokenListLocked(t *testing.T, ref, locked string, op func(cn *Tasks, ph shared.PagesHeld) error) {
	t.Helper()
	cn := brokenListWiki(t, "none")
	accesstest.WriteSpace(t, cn.Access, "zeta", "members = alice:owns, bob, dana\n")
	drafts := map[string]string{"main/p.md": "carol", "zeta/p.md": "bob", "dev/b.md": "bob"}
	text := "# T\n\n[[tasks: list=" + ref + "]]\n\ndraft\n"
	for rel, who := range drafts {
		if _, err := cn.LandWrites(t.Context(), store.Landing{User: who, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	registries := func() (all string) {
		for _, space := range []string{"main", "zeta"} {
			b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, space, "_tasks", "lists.json"))
			if err != nil {
				t.Fatal(err)
			}
			all += string(b)
		}
		return all
	}
	was := registries()
	lock := filepath.Join(cn.Cfg.Data, locked, ".git", "index.lock")
	if err := errors.Join(os.WriteFile(lock, nil, 0o644), os.Chtimes(lock, time.Unix(1, 0), time.Unix(1, 0))); err != nil { // old: no save waits for it
		t.Fatal(err)
	}
	var err error
	cn.WithPagesLocked(func(ph shared.PagesHeld) { err = op(cn, ph) })
	if !pagefiles.NothingChanged(err) || strings.Contains(err.Error(), cn.Cfg.Data) {
		t.Errorf("%v; want it refused with nothing changed, no path said", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if now := registries(); now != was {
		t.Errorf("the registries: %s, want %s", now, was)
	}
	for rel, who := range drafts {
		if got, _, err := cn.PageStore().Read(t.Context(), strings.TrimSuffix(rel, ".md")); err != nil || got != text {
			t.Errorf("%s: %q, %v", rel, got, err)
		}
		cn.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := cn.KeepPendingPages(ph, []string{filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))}, "it"); err != nil {
				t.Error(err)
			}
		})
		_, h, err := cn.HistoryOfRel(rel)
		if err != nil {
			t.Fatal(err)
		}
		var last storage.Change
		err = h.Log(t.Context(), storage.LogAsk{Rel: rel, Max: 1}, func(c storage.Change) bool { last = c; return false })
		if err != nil || last.Author != who || !strings.HasPrefix(last.Message, "Save ") {
			t.Errorf("%s's last version: %+v, %v; want %s's draft", rel, last, err, who)
		}
	}
}

// A list's rename or move is refused, nothing changed, where the drafts of
// the pages naming it can't be committed first, in the list's own space or
// another its user sees: never made with the other places re-pointed.
func TestAListsRenameOrMoveIsRefusedWhereADraftCantBeCommittedFirst(t *testing.T) {
	for _, locked := range []string{"main", "zeta"} {
		t.Run("rename/"+locked, func(t *testing.T) {
			brokenListLocked(t, "main/hall", locked, func(cn *Tasks, ph shared.PagesHeld) error {
				_, err := cn.RenameListOp(ph, access.AsUser("dana"), "main/hall", "plank", "")
				return err
			})
		})
		t.Run("move/"+locked, func(t *testing.T) {
			brokenListLocked(t, "zeta/board", locked, func(cn *Tasks, ph shared.PagesHeld) error {
				cn.TaskFiles.Lock()
				defer cn.TaskFiles.Unlock()
				return cn.MoveListTo(ph, access.AsUser("alice"), tasksyntax.ListInfo{Name: "board", Owner: taskmodel.SpaceOwner("zeta")}, taskmodel.SharedOwner(), "Move", "", nil, nil)
			})
		})
	}
}

// The same for a list's move to the main space, which a page of dev names.
func TestAListsMoveTellsNoOneOfAPageTheyDontSee(t *testing.T) {
	cn := brokenListWiki(t, "objects")
	named := "# B\n\n[[tasks: list=zeta/board]]\n"
	movesPutFile(t, cn, "dev/b.md", []byte(named))
	var err error
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		cn.TaskFiles.Lock()
		defer cn.TaskFiles.Unlock()
		err = cn.MoveListTo(ph, access.AsUser("alice"), tasksyntax.ListInfo{Name: "board", Owner: taskmodel.SpaceOwner("zeta")}, taskmodel.SharedOwner(), "Move", "", nil, nil)
	})
	if err != nil {
		t.Error(err)
	}
	if text, _, err := cn.PageStore().Read(t.Context(), "zeta/p"); err != nil || strings.Contains(text, "zeta/board") {
		t.Errorf("zeta/p: %q, %v", text, err)
	}
	if text, _, err := cn.PageStore().Read(t.Context(), "dev/b"); err != nil || text != named {
		t.Errorf("dev/b: %q, %v", text, err)
	}
}

// The catch-up before a task write refuses by itself where a file's writer
// can't be read, whatever the landing after it would say, and asks of no
// other file.
func TestTheCatchUpRefusesWhereAWriterCantBeReadOnSQLiteToo(t *testing.T) {
	cn := brokenListWiki(t, "modified")
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	if err := cn.CatchUpTasks([]string{at("zeta/p.md"), at("dev/n.md")}); err == nil {
		t.Error("dev's draft, whose writer can't be read: no error")
	}
	if err := cn.CatchUpTasks([]string{at("zeta/p.md")}); err != nil {
		t.Errorf("zeta's file: %v", err)
	}
}
