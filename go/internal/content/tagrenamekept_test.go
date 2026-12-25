package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// tagRenameKeptWiki: tagRenameStoresWiki (the tag old in main and in dev)
// where alice only reads dev, bob owns it and carol isn't in it.
func tagRenameKeptWiki(t *testing.T) *Content {
	t.Helper()
	cn := tagRenameStoresWiki(t)
	withGroups(t, cn, nil, "alice", "bob", "carol")
	writeSpace(t, cn, "dev", "members = bob:owns, alice:reads\n")
	return cn
}

// tagRenameKeptWrite: the file rel of the wiki holds text, by hand.
func tagRenameKeptWrite(t *testing.T, cn *Content, rel, text string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// tagRenameKeptUntag: the tag old taken off main's page and task, by hand.
func tagRenameKeptUntag(t *testing.T, cn *Content) {
	t.Helper()
	for _, rel := range []string{"main/a.md", "main/_tasks/tasks.json"} {
		text := plaintest.FileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
		tagRenameKeptWrite(t, cn, rel, strings.NewReplacer("tag=old", "tag=other", `"old"`, `"other"`).Replace(text))
	}
}

// tagRenameKeptRefused: user's rename of old to name is refused as kind in
// the words want, by the check and the rename alike, with nothing changed
// in either store.
func tagRenameKeptRefused(t *testing.T, cn *Content, ph shared.PagesHeld, user access.Asker, name string, kind refusal.Refusal, want string) {
	t.Helper()
	main, dev := tagRenameSeenFiles(t, cn, "main", "a"), tagRenameSeenFiles(t, cn, "dev", "b")
	_, checked := cn.CheckTagRename(user, "old", name, false)
	_, err := cn.RenameTagOp(ph, user, "old", name, false, "")
	for door, err := range map[string]error{"check": checked, "rename": err} {
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != kind || pe.Text() != want {
			t.Errorf("the %s to %s: %v, want %q", door, name, err, want)
		}
	}
	if tagRenameSeenFiles(t, cn, "main", "a") != main || tagRenameSeenFiles(t, cn, "dev", "b") != dev {
		t.Errorf("the refused rename to %s changed a file", name)
	}
}

// A tag only on what the asker reads and can't change (alice, in dev) is
// refused as that, not as one already called so, and before a merge is
// offered that couldn't be made. Who doesn't see dev (carol; alice's
// connection given only the main space) is told there is no such tag, as
// if dev didn't have it.
func TestTagRenameKeptRefusesATagOnlyRead(t *testing.T) {
	cn := tagRenameKeptWiki(t)
	tagRenameKeptUntag(t, cn)
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	only := pages.MsgTagRenameReadOnly.With().String()
	for _, name := range []string{"new", "other", "OLD"} {
		tagRenameKeptRefused(t, cn, ph, alice, name, refusal.RefusedReadOnly, only)
	}
	none := pages.MsgTagRenameNoTag.With().String()
	for _, user := range []access.Asker{access.AsUser("carol"), alice.WithSpaces([]string{"main"})} {
		tagRenameKeptRefused(t, cn, ph, user, "new", refusal.RefusedNotFound, none)
	}
	// Spelled so already where she only reads: nothing keeps an old name.
	tagRenameKeptRefused(t, cn, ph, alice, "old", refusal.RefusedUnchanged, pages.MsgTagRenameUnchanged.With("old").String())
}

// A rename that leaves the tag on what the asker only reads says so
// (Kept); who writes there too, and who doesn't see dev, are told nothing
// is left: what carol and alice's connection to the main space hear is
// the same with dev's tag as without it.
func TestTagRenameKeptIsSaidToWhoReadsIt(t *testing.T) {
	for name, c := range map[string]struct {
		user  access.Asker
		tasks int
		kept  bool
	}{
		"a reader":                  {access.AsUser("alice"), 1, true},
		"a writer":                  {access.AsUser("bob"), 2, false},
		"not in the space":          {access.AsUser("carol"), 1, false},
		"a reader's, for main only": {access.AsUser("alice").WithSpaces([]string{"main"}), 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			cn := tagRenameKeptWiki(t)
			dev := tagRenameSeenFiles(t, cn, "dev", "b")
			done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), c.user, "old", "new", false, "")
			if err != nil {
				t.Fatal(err)
			}
			if done.Kept != c.kept || done.Tasks != c.tasks || len(done.Pages) != c.tasks {
				t.Errorf("the rename says %+v", done)
			}
			if !tagRenameStoresRenamed(t, cn, "main", "a") {
				t.Error("main isn't renamed")
			}
			if wrote := tagRenameSeenFiles(t, cn, "dev", "b") != dev; wrote != (c.tasks == 2) {
				t.Errorf("dev written: %v", wrote)
			}
		})
	}
}

// A page alone, or a task alone, that the asker only reads is told as
// kept; a tag of their own alone is another tag than the one a page there
// only links to, so nothing is kept.
func TestTagRenameKeptByAPageOrATaskAlone(t *testing.T) {
	for name, c := range map[string]struct {
		page              string
		task, untag, kept bool
	}{
		"a page":              {"[[tasks: tag=old]]", false, false, true},
		"a task":              {"", true, false, true},
		"neither":             {"", false, false, false},
		"a link, hers alone":  {"[t](/tasks?tag=old)", false, true, false},
		"a link, of a shared": {"[t](/tasks?tag=old)", false, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			cn := tagRenameKeptWiki(t)
			if c.untag {
				tagRenameKeptUntag(t, cn)
				tagRenameKeptWrite(t, cn, "~/alice/home/p.md", "# P\n\n[[tasks: tag=old]]\n")
			}
			tagRenameKeptWrite(t, cn, "dev/b.md", "# B\n\n"+c.page+"\n")
			if !c.task {
				if err := os.Remove(filepath.Join(cn.Cfg.Data, "dev", "_tasks", "tasks.json")); err != nil {
					t.Fatal(err)
				}
			}
			done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
			if err != nil {
				t.Fatal(err)
			}
			if done.Kept != c.kept {
				t.Errorf("the rename says %+v", done)
			}
		})
	}
}
