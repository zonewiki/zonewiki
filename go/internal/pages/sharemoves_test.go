package pages

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Each operation that takes a page away or moves it, or a folder, tells its
// landing what goes: a link follows within its space and ends elsewhere, also
// where the move stops between its two stores; one that made nothing leaves
// the links as they were. Every step finds what goes closed.
func TestShareLinksFollowTheOperationsOnEveryStore(t *testing.T) {
	alice := access.AsUser("alice")
	made := map[string]string{"main/p": "main/p", "main/f/": "main/f/", "main/f/sub/": "main/f/sub/", "main/f/sub/a": "main/f/sub/a"}
	inFolder := []string{"main/f/", "main/f/sub/", "main/f/sub/a"}
	rename := func(slug, newSlug string) func(*Pages, shared.PagesHeld) error {
		return func(cn *Pages, ph shared.PagesHeld) error {
			_, _, err := cn.RenamePageOp(ph, alice, slug, newSlug, "", yesTo(cn, alice, slug, newSlug))
			return err
		}
	}
	folder := func(from, to string) func(*Pages, shared.PagesHeld) error {
		return func(cn *Pages, ph shared.PagesHeld) error {
			_, _, _, err := cn.MoveFolderOp(ph, alice, from, to, "", folderYes(cn, alice, from, to))
			return err
		}
	}
	deletion := func(cn *Pages, ph shared.PagesHeld) error {
		_, err := cn.DeletePageOp(ph, alice, "main/p", "")
		return err
	}
	for name, c := range map[string]struct {
		do   func(*Pages, shared.PagesHeld) error
		goes []string          // the links closed while it runs
		want map[string]string // where those of goes lead after it; none: ended
		stop store.Step        // the step its landing across two stores stops at, on git
	}{
		"a page renamed": {do: rename("main/p", "main/r"), goes: []string{"main/p"}, want: map[string]string{"main/p": "main/r"}},
		"a page deleted": {do: deletion, goes: []string{"main/p"}},
		"a folder moved": {do: folder("main/f", "main/g"), goes: inFolder,
			want: map[string]string{"main/f/": "main/g/", "main/f/sub/": "main/g/sub/", "main/f/sub/a": "main/g/sub/a"}},
		"a folder moved into a full one": {do: folder("main/f", "main/full"), goes: inFolder,
			want: map[string]string{"main/f/sub/": "main/full/sub/", "main/f/sub/a": "main/full/sub/a"}},
		"a folder below a shared one moved": {do: folder("main/f/sub", "main/g"), goes: []string{"main/f/sub/", "main/f/sub/a"},
			want: map[string]string{"main/f/sub/": "main/g/", "main/f/sub/a": "main/g/a"}},
		"a page to another space":        {do: rename("main/p", "dev/p"), goes: []string{"main/p"}},
		"a page made private":            {do: rename("main/p", "~/alice/home/p"), goes: []string{"main/p"}},
		"a folder to another space":      {do: folder("main/f", "dev/f"), goes: inFolder},
		"all of a private space":         {do: folder("~/alice/journal", "main/journal")},
		"stopped before its first store": {do: folder("main/f", "dev/f"), stop: store.StepIntent, goes: inFolder, want: made},
		"stopped between its stores":     {do: folder("main/f", "dev/f"), stop: store.StepPart, goes: inFolder},
	} {
		t.Run(name, func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, cn *Pages) {
				if c.stop != "" {
					storetest.OnDiskOnly(t, "a landing across two stores")
				}
				tokens := shareMovesWiki(t, cn, made)
				ph := sharedtest.HoldPages(t, cn)
				closed, want := maps.Clone(made), maps.Clone(made)
				for _, target := range c.goes {
					delete(closed, target)
					if want[target] = c.want[target]; want[target] == "" {
						delete(want, target)
					}
				}
				steps := 0
				cn.Steps = func(step store.Step, _ store.Landing) error {
					if steps++; !maps.Equal(shareMovesOpen(t, cn, tokens), closed) {
						t.Errorf("at the step %s the links open %q, want %q", step, shareMovesOpen(t, cn, tokens), closed)
					}
					if step == c.stop {
						return errors.New("a test's stop")
					}
					return nil
				}
				err := c.do(cn, ph)
				cn.Steps = nil
				if steps == 0 || (err != nil) != (c.stop != "") {
					t.Fatalf("%v after %d steps", err, steps)
				}
				if got := shareMovesOpen(t, cn, tokens); !maps.Equal(got, want) {
					t.Errorf("the links open %q, want %q", got, want)
				}
			})
		})
	}
}

// shareMovesWiki: main's pages p, f/b, f/sub/a and full/z, dev, which alice
// owns, and her private space journal, each space its own store on git, and alice's links to targets (a "/"
// at the end: the folder): their tokens.
func shareMovesWiki(t *testing.T, cn *Pages, targets map[string]string) map[string]string {
	t.Helper()
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	pages := map[string]*string{}
	for _, slug := range []string{"main/p", "main/f/b", "main/f/sub/a", "main/full/z", "dev/x", "~/alice/home/x", "~/alice/journal/x"} {
		pages[slug+".md"] = plaintest.TextPtr("# " + slug + "\n")
	}
	if storetest.KeptWhole() {
		accesstest.Land(t, cn.Access, "alice", "The pages", pages)
	} else {
		for rel, text := range pages {
			accesstest.ByHand(t, cn.Access, rel, text)
		}
		cn.SplitStores([]storage.StoreKey{"main", "dev", "~/alice/home", "~/alice/journal"})
	}
	storetest.GitOn(t, cn.Store)
	tokens := map[string]string{}
	for target := range targets {
		name, folder := strings.CutSuffix(target, "/")
		token, _, err := cn.MakeShare(access.AsUser("alice"), name, folder, 30)
		if err != nil {
			t.Fatalf("the link to %s: %v", target, err)
		}
		tokens[target] = token
	}
	return tokens
}

// shareMovesOpen: what each link of tokens leads to, but those that open
// nothing.
func shareMovesOpen(t *testing.T, cn *Pages, tokens map[string]string) map[string]string {
	t.Helper()
	open := map[string]string{}
	for target, token := range tokens {
		switch l, err := cn.FindShare(token, cn.Settings()); {
		case err == nil:
			open[target] = l.Target + map[bool]string{true: "/"}[l.Folder]
		case !errors.Is(err, access.ErrNoShare):
			t.Fatal(err)
		}
	}
	return open
}
