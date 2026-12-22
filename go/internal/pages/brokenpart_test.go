package pages

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// brokenPartWiki: alice in zeta, bob in dev and zeta, dana an admin in
// neither; dev's n is bob's draft. solo: carol in dev and not in zeta, so
// links to zeta don't follow into dev. On git, or on SQLite where the
// damage to come (how) is a row's.
func brokenPartWiki(t *testing.T, how string, solo bool) *Pages {
	t.Helper()
	pages := map[string]string{
		"main/a": "# A\n", "main/p": "# P\n\n[[/main/a]]\n", "main/f/x": "# X\n", "main/q": "# Q\n\n[[/main/f/x]]\n",
		"dev/b": "# B\n\n[[/main/a]] [[/main/f/x]] [[/zeta/z]] [[/gone/x]]\n", "dev/n": "# N\n",
		"zeta/z": "# Z\n\n[[/main/a]]\n", "zeta/y": "# Y\n\n[[/zeta/z]]\n",
	}
	var cn *Pages
	if how == "stamp" || how == "modified" {
		x4WrapStores(t, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store { return s })
		cn = testPages(t, nil)
		for slug, text := range pages {
			movesPutFile(t, cn, slug+".md", []byte(text))
		}
	} else {
		if writersSQLiteOpen != nil {
			t.Skip("git's damage: run in the build without the tag")
		}
		cn = testPages(t, pages)
	}
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("carol", "")+entriesUser("dana", "role = admin\n"))
	members := "members = bob"
	if solo {
		members += ", carol"
	}
	writeSpace(t, cn, "dev", members+"\n")
	writeSpace(t, cn, "zeta", "members = alice, bob\n")
	storetest.GitOn(t, cn.Store)
	x1Draft(t, cn, "dev/n.md", "bob")
	return cn
}

// brokenPartDamages: the ways dev can't be read, by name: on git its folder
// shut or its git objects gone; on SQLite the stamp of a page's row, or
// the time of a draft's.
var brokenPartDamages = []string{"folder", "objects", "stamp", "modified"}

// brokenPartDamage breaks dev the way how, and has the guides read anew.
// mend: undone, for what the test then looks at.
func brokenPartDamage(t *testing.T, cn *Pages, how string) (mend func()) {
	t.Helper()
	dev := filepath.Join(cn.Cfg.Data, "dev")
	mend = func() {}
	switch how {
	case "folder":
		if err := os.Chmod(dev, 0); err != nil {
			t.Fatal(err)
		}
		mend = func() { _ = os.Chmod(dev, 0o755) }
	case "objects":
		if err := os.Rename(filepath.Join(dev, ".git", "objects"), filepath.Join(dev, ".git", "objects-away")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dev, ".git", "objects"), 0o755); err != nil {
			t.Fatal(err)
		}
	case "stamp":
		brokenPartSet(t, cn, "stamp", "dev/b.md", "broken")
		mend = func() { brokenPartSet(t, cn, "stamp", "dev/b.md", 1) }
	case "modified":
		brokenPartSet(t, cn, "modified", "dev/n.md", "broken")
		mend = func() { brokenPartSet(t, cn, "modified", "dev/n.md", 1) }
	}
	t.Cleanup(mend)
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "AGENTS.md")})
	return mend
}

// brokenPartSet sets the column col of the row of rel in cn's SQLite store.
func brokenPartSet(t *testing.T, cn *Pages, col, rel string, value any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET "+col+" = ? WHERE rel = ?", value, rel); err != nil {
		t.Fatal(err)
	}
}

// brokenPartText: the text of the page slug.
func brokenPartText(t *testing.T, cn *Pages, slug string) string {
	t.Helper()
	return storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md"))
}

// brokenPartOps: writes that touch no file of dev's in their own landing,
// each with a page whose link follows (page, link).
var brokenPartOps = map[string]struct {
	do         func(t *testing.T, cn *Pages, user access.Asker) error
	page, link string
}{
	"rename": {func(t *testing.T, cn *Pages, user access.Asker) error {
		_, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), user, "main/a", "main/new", "", yesTo(cn, user, "main/a", "main/new"))
		return err
	}, "main/p", "main/new"},
	"folder move": {func(t *testing.T, cn *Pages, user access.Asker) error {
		_, _, _, err := cn.MoveFolderOp(sharedtest.HoldPages(t, cn), user, "main/f", "main/g", "", "yes")
		return err
	}, "main/q", "main/g/x"},
}

// A rename and a folder move in the main space go on for who doesn't see
// the broken space dev, though a page there links to what moves and every
// reader of dev reads the main space: nothing says that dev is broken, the
// links elsewhere follow, and dev's page is as it was. Who sees dev is
// refused with nothing moved, or told that links were left.
func TestAMoveGoesOnPastASpaceThatCantBeReadOnSQLiteToo(t *testing.T) {
	for _, how := range brokenPartDamages {
		for name, op := range brokenPartOps {
			for _, who := range []string{"alice", "dana", "bob"} {
				t.Run(how+"/"+name+"/"+who, func(t *testing.T) {
					cn := brokenPartWiki(t, how, false)
					was := brokenPartText(t, cn, "dev/b")
					mend := brokenPartDamage(t, cn, how)
					err := op.do(t, cn, access.AsUser(who))
					mend()
					moved := strings.Contains(brokenPartText(t, cn, op.page), op.link)
					var left *LinksLeft
					switch {
					case who != "bob" && (err != nil || !moved):
						t.Errorf("%v, the link moved: %v; want it done, nothing said", err, moved)
					case who == "bob" && err == nil:
						t.Error("bob, who sees dev, was told nothing")
					case who == "bob" && errors.As(err, &left) != moved:
						t.Errorf("bob: %v, the link moved: %v", err, moved)
					}
					if got := brokenPartText(t, cn, "dev/b"); got != was {
						t.Errorf("dev's page:\n%s\nwas\n%s", got, was)
					}
				})
			}
		}
	}
}

// With every store read, the same moves say nothing to anyone, and dev's
// link follows.
func TestAMoveRepointsASpaceThatCanBeReadOnSQLiteToo(t *testing.T) {
	for name, op := range brokenPartOps {
		for _, who := range []string{"alice git", "dana git", "bob git", "alice stamp"} {
			t.Run(name+"/"+who, func(t *testing.T) {
				who, how, _ := strings.Cut(who, " ")
				cn := brokenPartWiki(t, how, false)
				if err := op.do(t, cn, access.AsUser(who)); err != nil {
					t.Fatal(err)
				}
				for _, slug := range []string{op.page, "dev/b"} {
					if got := brokenPartText(t, cn, slug); !strings.Contains(got, op.link) {
						t.Errorf("%s: %q, want a link to %s", slug, got, op.link)
					}
				}
			})
		}
	}
}

// Where the links don't follow into dev (carol there is not in zeta),
// nobody is told of it, who sees it neither: nothing there was left.
func TestAMoveSaysNothingOfASpaceItsLinksDontFollowIntoOnSQLiteToo(t *testing.T) {
	for _, how := range brokenPartDamages {
		for _, who := range []string{"alice", "bob"} {
			t.Run(how+"/"+who, func(t *testing.T) {
				cn := brokenPartWiki(t, how, true)
				brokenPartDamage(t, cn, how)
				user := access.AsUser(who)
				if _, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), user, "zeta/z", "zeta/new", "", yesTo(cn, user, "zeta/z", "zeta/new")); err != nil {
					t.Fatal(err)
				}
				if got := brokenPartText(t, cn, "zeta/y"); !strings.Contains(got, "zeta/new") {
					t.Errorf("zeta/y: %q", got)
				}
			})
		}
	}
}

// A replace in zeta goes on past a broken dev, a draft of zeta's kept.
func TestAReplaceGoesOnPastASpaceThatCantBeReadOnSQLiteToo(t *testing.T) {
	for _, how := range brokenPartDamages {
		t.Run(how, func(t *testing.T) {
			cn := brokenPartWiki(t, how, false)
			x1Draft(t, cn, "zeta/y.md", "bob")
			brokenPartDamage(t, cn, how)
			text, at, err := cn.PageStore().Read(t.Context(), "zeta/y")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cn.ReplacePagesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), []PageNewText{{Slug: "zeta/y", Text: text + "more\n", At: at}}, "Replace", "x"); err != nil {
				t.Fatal(err)
			}
			if got := brokenPartText(t, cn, "zeta/y"); !strings.HasSuffix(got, "more\n") {
				t.Errorf("zeta/y: %q", got)
			}
		})
	}
}

// A note is appended to a page past a broken dev, nothing said of it.
func TestAnAppendGoesOnPastASpaceThatCantBeReadOnSQLiteToo(t *testing.T) {
	for _, how := range brokenPartDamages {
		t.Run(how, func(t *testing.T) {
			cn := brokenPartWiki(t, how, false)
			alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
			clock(t, cn, time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC))
			note := pageThereNote(t, ph, cn, alice)
			brokenPartDamage(t, cn, how)
			_, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/p", "Idea", "", "")
			if yes := digestOf(err); yes != "" {
				_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/p", "Idea", "", yes)
			}
			if got := brokenPartText(t, cn, "main/p"); err != nil || !strings.Contains(got, "## Idea") {
				t.Errorf("%v; main/p: %q", err, got)
			}
		})
	}
}

// Step 5 of a space's rename isn't done while a space its links follow into
// can't be read, whoever renames, and only who sees that space is told; a
// space they don't follow into keeps nothing open.
func TestARekeyedStoresLinksAreLeftWhereASpaceCantBeReadOnSQLiteToo(t *testing.T) {
	for _, c := range []struct {
		new       string
		solo      bool
		who       string
		left, say bool
	}{
		{"main", false, "alice", true, false},
		{"main", false, "bob", true, true},
		{"zeta", true, "alice", false, false},
		{"zeta", true, "bob", false, false},
	} {
		for _, how := range []string{"folder", "stamp"} {
			t.Run(how+"/"+c.new+"/"+c.who, func(t *testing.T) {
				cn := brokenPartWiki(t, how, c.solo)
				brokenPartDamage(t, cn, how)
				owner := taskmodel.SpaceOwner(c.new)
				if c.new == "main" {
					owner = taskmodel.SharedOwner()
				}
				_, left, err := cn.RepointRekeyed(sharedtest.HoldPages(t, cn), access.AsUser(c.who), StoreRename{Old: "gone", New: c.new, From: taskmodel.SpaceOwner("gone"), To: owner})
				if left != c.left || (err != nil) != c.say {
					t.Errorf("left %v, told %v; want left %v, told %v", left, err, c.left, c.say)
				}
			})
		}
	}
}

// The refusal bob gets over dev names no space.
func TestARefusalOverABrokenSpaceNamesNoneOnSQLiteToo(t *testing.T) {
	for _, how := range []string{"objects", "modified"} {
		t.Run(how, func(t *testing.T) {
			cn := brokenPartWiki(t, how, false)
			brokenPartDamage(t, cn, how)
			bob := access.AsUser("bob")
			_, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), bob, "main/a", "main/new", "", yesTo(cn, bob, "main/a", "main/new"))
			if _, refused := refusal.RefusalOf(err); err == nil || refused || strings.Contains(err.Error(), "dev") {
				t.Errorf("bob: %v", err)
			}
		})
	}
}

// A task folder that can't be listed is told to who sees its space, where
// links follow into it, and to nobody else.
func TestAMoveTellsOfATaskFolderWhoSeesItOnSQLiteToo(t *testing.T) {
	for _, how := range []string{"folder", "stamp"} {
		for _, c := range []struct {
			who, from, to string
			solo, told    bool
		}{
			{"alice", "main/a", "main/new", false, false},
			{"dana", "main/a", "main/new", false, false},
			{"bob", "main/a", "main/new", false, true},
			{"bob", "zeta/z", "zeta/new", true, false}, // links don't follow into dev
		} {
			t.Run(how+"/"+c.who+"/"+c.from, func(t *testing.T) {
				cn := brokenPartWiki(t, how, c.solo)
				movesPutFile(t, cn, "dev/_tasks/tasks.json", []byte("[]\n"))
				if tasks := filepath.Join(cn.Cfg.Data, "dev", "_tasks"); how == "stamp" {
					brokenPartSet(t, cn, "stamp", "dev/_tasks/tasks.json", "broken")
				} else if err := os.Chmod(tasks, 0); err != nil {
					t.Fatal(err)
				} else {
					t.Cleanup(func() { _ = os.Chmod(tasks, 0o755) })
				}
				user := access.AsUser(c.who)
				_, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), user, c.from, c.to, "", yesTo(cn, user, c.from, c.to))
				var left *LinksLeft
				if errors.As(err, &left) != c.told || err != nil && left == nil {
					t.Errorf("%v; told wanted: %v", err, c.told)
				}
			})
		}
	}
}

// While a guide of dev can't be read, any page there may be one it pulls
// in, and its link is kept for now: step 5 of a space's rename isn't done.
func TestARekeyedStoresLinksAreLeftWhereAGuideCantBeRead(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	guide := filepath.Join(cn.Cfg.Data, "dev", "AGENTS.md")
	if err := os.WriteFile(guide, []byte("# Guide\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	r := StoreRename{Old: "gone", New: "main", From: taskmodel.SpaceOwner("gone"), To: taskmodel.SharedOwner()}
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	again := func(mode os.FileMode) (bool, error) {
		if err := os.Chmod(guide, mode); err != nil {
			t.Fatal(err)
		}
		cn.ForgetGuideReadings([]string{guide})
		_, left, err := cn.RepointRekeyed(ph, alice, r)
		return left, err
	}
	if left, err := again(0); !left || err != nil {
		t.Errorf("the guide unread: left %v, %v; want left, nothing said to alice", left, err)
	}
	if left, err := again(0o644); left || err != nil || !strings.Contains(brokenPartText(t, cn, "dev/b"), "/main/x") {
		t.Errorf("the guide read: left %v, %v, dev/b %q", left, err, brokenPartText(t, cn, "dev/b"))
	}
}

// Every door that changes a page of a space whose repository is gone gives
// the store's error to who sees the space, one who only reads there too,
// never that there is no such page; who doesn't see it is told that, as
// ever, whatever the space holds.
func TestAPageOfABrokenSpaceIsNotMissingToWhoSeesIt(t *testing.T) {
	cn := brokenPartWiki(t, "objects", false)
	ph := sharedtest.HoldPages(t, cn)
	save, err := cn.EditorRead("dev/b")
	if err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(cn.Cfg.Data, "dev")
	if err := os.Rename(filepath.Join(dev, ".git"), filepath.Join(dev, ".git-away")); err != nil {
		t.Fatal(err)
	}
	reads := access.AsUser("bob")
	reads.ReadOnly = true
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for door, change := range map[string]func(user access.Asker) error{
		"save":            func(user access.Asker) error { return cn.WriteDraft(ph, user, save, "# B, new\n", false) },
		"delete":          func(user access.Asker) error { _, err := cn.DeletePageOp(ph, user, "dev/b", ""); return err },
		"restore":         func(user access.Asker) error { _, _, err := cn.RestorePageOp(ph, user, "dev/b", sha, ""); return err },
		"restore deleted": func(user access.Asker) error { _, err := cn.RestoreDeletedOp(ph, user, "dev/b", sha, ""); return err },
		"change": func(user access.Asker) error {
			_, _, _, err := cn.ChangePageOp(ph, user, "dev/b", "Append to", "", func(old string) (string, error) { return old + "x\n", nil })
			return err
		},
	} {
		for who, user := range map[string]access.Asker{"a member": access.AsUser("bob"), "one who only reads": reads} {
			if err := change(user); err == nil {
				t.Errorf("%s, %s: done", door, who)
			} else if r, refused := refusal.RefusalOf(err); refused {
				t.Errorf("%s, %s: refused, %v; want the store's error", door, who, r)
			}
		}
		if err := change(access.AsUser("alice")); err == nil || err.Error() != msgNoPage.With("dev/b").String() {
			t.Errorf("%s, who doesn't see dev: %v", door, err)
		}
	}
}
