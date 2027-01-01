package pages

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// nameUnreadAsks: page operations that name a page or a folder of dev, by name.
func nameUnreadAsks(cn *Pages) map[string]func(user access.Asker) error {
	return map[string]func(user access.Asker) error{
		"new page": func(user access.Asker) error {
			_, err := cn.pageToWrite(user, PageWrite{Slug: "dev/new", IsNew: true})
			return err
		},
		"rename into": func(user access.Asker) error {
			_, _, err := cn.CheckRename(user, "main/a", "dev/new", "")
			return err
		},
		"rename from": func(user access.Asker) error {
			_, _, err := cn.CheckRename(user, "dev/b", "dev/new", "")
			return err
		},
		"folder into": func(user access.Asker) error {
			_, err := cn.CheckFolderMove(user, "main/f", "dev/f", "")
			return err
		},
		"folder from": func(user access.Asker) error {
			_, err := cn.CheckFolderMove(user, "dev/f", "main/g", "")
			return err
		},
		"one page of a folder": func(user access.Asker) error {
			_, err := cn.folderMoveTarget(user, "main/f", "main/f/x", "dev/f/x")
			return err
		},
		"append": func(user access.Asker) error {
			_, err := cn.appendAsked(user, "main/a", cn.PagePathKey("main/a"), "dev/b", "Heading", "")
			return err
		},
		"import": func(user access.Asker) error {
			_, err := cn.checkImportFolder(user, "dev/in")
			return err
		},
		"undo": func(user access.Asker) error {
			_, err := cn.UndoFileRefusal(user, "v", "v", history.FileChange{Path: "dev/b.md"}, nil, errors.New("none"))
			return err
		},
	}
}

// With dev's folder shut each operation tells bob, who sees dev, that
// nothing was changed as a part couldn't be read: the store's error, no
// refusal of the name, naming no place; who doesn't see dev is told what
// they were with dev whole, word for word.
func TestAnOperationOnAPageThatCantBeReadSaysSoToWhoSeesIt(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	main := access.AsUser("bob").WithSpaces([]string{"main"})
	main.NoPrivate = true
	outside := map[string]access.Asker{"alice": access.AsUser("alice"), "dana, an admin": access.AsUser("dana"), "bob for main": main}
	asks, before := nameUnreadAsks(cn), map[string]string{}
	for name, ask := range asks {
		for who, user := range outside {
			err := ask(user)
			if err == nil {
				t.Fatalf("%s, %s, dev whole: let in", name, who)
			}
			before[name+who] = err.Error()
		}
	}
	brokenPartDamage(t, cn, "folder")
	ph := sharedtest.HoldPages(t, cn)
	asks["home"] = func(user access.Asker) error { // made for whom its door asked
		_, err := cn.MakeHomeOp(ph, user, "dev/index", "# D\n")
		return err
	}
	asks["relink"] = func(user access.Asker) error {
		return cn.RelinkOp(ph, &shared.Req{User: user}, "main/a", "dev/gone", "main/p")
	}
	for name, ask := range asks {
		err := ask(access.AsUser("bob"))
		var we *pagefiles.WriteError
		if _, refused := refusal.RefusalOf(err); refused || !pagefiles.NothingChanged(err) {
			t.Errorf("%s, bob: %v; want the store's error, nothing changed", name, err)
		} else if errors.As(err, &we); we.Said() != "nothing was changed: "+nameUnreadWhy {
			t.Errorf("%s, bob is told %q", name, we.Said())
		}
		if name == "home" || name == "relink" { // asked of the place before
			continue
		}
		for who, user := range outside {
			if err := ask(user); err == nil || err.Error() != before[name+who] {
				t.Errorf("%s, %s: %v; want as before: %s", name, who, err, before[name+who])
			}
		}
	}
}

// A page whose name can't be judged is committed by who may write that very
// page, not by who writes in its space: a guide stays its owners'.
func TestAGuideThatCantBeReadIsNotItsMembersToCommit(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	bob := access.AsUser("bob")
	if cn.MayCommit(bob, "dev/AGENTS.md") || !cn.MayCommit(bob, "dev/b.md") {
		t.Fatal("with dev whole: bob, no owner of dev, commits its guide, or not its page")
	}
	if cn.MayCommit(bob, "main/CLAUDE.md") || !cn.MayCommit(bob, "main/CLAUDE") { // a file of main's, no guide
		t.Error("bob, no admin, commits the wiki's guide, or not the file main/CLAUDE")
	}
	brokenPartDamage(t, cn, "folder")
	if cn.MayCommit(bob, "dev/AGENTS.md") {
		t.Error("with dev shut bob may commit its guide")
	}
	// Nor is it known in sharing mode whether dev's page is for sharing.
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	if hidden, unread := cn.hiddenTold(&shared.Req{User: bob, Sharing: true}, "dev/b"); !hidden || unread == nil {
		t.Errorf("with dev shut its page in sharing mode: hidden %v, %v", hidden, unread)
	}
	// Nor where the store answers again once it is asked why.
	again := brokenPartWiki(t, "folder", false).PageStore()
	if noshare, unread := cn.noshareTold(cn.Settings(), again, "dev/b"); !noshare || unread == nil {
		t.Errorf("with dev shut a moment ago: not for sharing %v, %v", noshare, unread)
	}
}

// Where a link is on the way, in a wiki that can be read, the name is
// refused as ever, no store's error.
func TestALinkOnTheWayIsStillTheNamesRefusal(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	if err := os.Symlink(t.TempDir(), filepath.Join(cn.Cfg.Data, "dev", "f")); err != nil {
		t.Fatal(err)
	}
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	if hidden, unread := cn.hiddenTold(&shared.Req{User: access.AsUser("bob"), Sharing: true}, "dev/f/x"); !hidden || unread != nil {
		t.Errorf("a name past a link in sharing mode: hidden %v, %v; want hidden, and known to be no page", hidden, unread)
	}
	for _, name := range []string{"folder into", "folder from", "one page of a folder"} {
		err := nameUnreadAsks(cn)[name](access.AsUser("bob"))
		if _, refused := refusal.RefusalOf(err); !refused {
			t.Errorf("%s: %v; want a refusal", name, err)
		}
	}
}

// A name that could be judged after all is still answered as one that
// wasn't, never as kept; one too long for a file, in a wiki that can be
// read, is the name's own fault, not a part that couldn't be read.
func TestANameUnreadIsAlwaysAnError(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	bob := access.AsUser("bob")
	if err := cn.NameUnread(bob, "dev/b", "dev/b"); !pagefiles.NothingChanged(err) {
		t.Errorf("the store answering again: %v; want an error that says nothing was changed", err)
	}
	long := "dev/" + strings.Repeat("x", 300)
	if err := cn.pathUnjudged(bob, long, long); err == nil || pagefiles.NothingChanged(err) {
		t.Errorf("a name too long: %v; want the store's no", err)
	}
}

// An undo of a change to a page behind a link in a space its asker doesn't
// see says there is no such change, as of any page there; who sees the space
// is told it changed another file.
func TestAnUndoBehindALinkTellsAnOutsiderNothing(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	if err := os.Symlink(t.TempDir(), filepath.Join(cn.Cfg.Data, "dev", "link")); err != nil {
		t.Fatal(err)
	}
	said := func(user, path string) string {
		_, err := cn.UndoFileRefusal(access.AsUser(user), "v", "v", history.FileChange{Path: path}, nil, errors.New("none"))
		return fmt.Sprint(err)
	}
	if got, want := said("alice", "dev/link/x.md"), said("alice", "dev/b.md"); got != want || got != msgUndoNoChange.With("v").String() {
		t.Errorf("alice: %q; want %q", got, want)
	}
	if got, want := said("bob", "dev/link/x.md"), msgUndoOtherFiles.With("v", msgUndoWhatFiles.With()).String(); got != want {
		t.Errorf("bob: %q; want %q", got, want)
	}
}

// An import that made the home and then stopped doesn't say that nothing was
// changed; one that stopped before the home does.
func TestAnImportThatMadeTheHomeChangedSomethingOnSQLite(t *testing.T) {
	fault, _ := x4OnSQLite(t, "an import stopped after its home")
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	p := moveVaultPlan("main/v")
	p.Files = nil
	*fault = func(op, _ string) error {
		if op != "Unversioned" {
			return nil
		}
		if there, err := cn.PageThere(nil, "main/index"); err != nil || !there {
			return nil
		}
		return errX4Unreadable
	}
	_, err := cn.ImportOp(ph, access.AsUser("alice"), "main/v", p, moveVaultFiles, "", "")
	*fault = nil
	if there, _ := cn.PageThere(nil, "main/index"); err == nil || !there {
		t.Fatalf("the import: %v, the home there: %v; want it stopped after the home", err, there)
	}
	if pagefiles.NothingChanged(err) || strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("%v: says that nothing was changed", err)
	}
}
