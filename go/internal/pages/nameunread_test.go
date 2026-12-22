package pages

import (
	"errors"
	"os"
	"path/filepath"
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
	if cn.mayCommit(bob, "dev/AGENTS.md") || !cn.mayCommit(bob, "dev/b.md") {
		t.Fatal("with dev whole: bob, no owner of dev, commits its guide, or not its page")
	}
	brokenPartDamage(t, cn, "folder")
	if cn.mayCommit(bob, "dev/AGENTS.md") {
		t.Error("with dev shut bob may commit its guide")
	}
}

// Where a link is on the way, in a wiki that can be read, the name is
// refused as ever, no store's error.
func TestALinkOnTheWayIsStillTheNamesRefusal(t *testing.T) {
	cn := brokenPartWiki(t, "folder", false)
	if err := os.Symlink(t.TempDir(), filepath.Join(cn.Cfg.Data, "dev", "f")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"folder into", "folder from", "one page of a folder"} {
		err := nameUnreadAsks(cn)[name](access.AsUser("bob"))
		if _, refused := refusal.RefusalOf(err); !refused {
			t.Errorf("%s: %v; want a refusal", name, err)
		}
	}
}
