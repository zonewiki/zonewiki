package wiki

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// gettingStartedEditAfterRead: the wiki's pages, each Read handing out
// the text and stamp it read, then the page edited by hand (edit).
type gettingStartedEditAfterRead struct {
	storage.Pages
	edit func()
}

// Read: the page as it was, after which it is edited.
func (r gettingStartedEditAfterRead) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	text, at, err := r.Pages.Read(ctx, slug)
	r.edit()
	return text, at, err
}

// The home page edited by hand between ExamplePagesOp's read of it and
// its write is not overwritten (the read's stamp, PageWrite.At): refused
// as changed meanwhile, and no example page written.
func TestExamplePagesRefuseAHomeChangedSinceItsRead(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, map[string]string{"main/index": "# Home\n\nWelcome.\n"})
	home := filepath.Join(wk.Store.Cfg.Data, "main", "index.md")
	const typed = "# Home\n\nTyped by hand meanwhile.\n"
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.examplePagesIn(ph, access.Asker{}, "main/index", gettingStartedEditAfterRead{wk.Access.PageStore(), func() {
			if err := os.WriteFile(home, []byte(typed), 0o666); err != nil {
				t.Fatal(err)
			}
		}})
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("%v: want the home refused as changed meanwhile", err)
	}
	if got, _ := os.ReadFile(home); string(got) != typed {
		t.Errorf("main/index.md holds %q", got)
	}
	pages, err := examplePages(".")
	if err != nil || len(pages) == 0 {
		t.Fatalf("example pages %v %v", pages, err)
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "main", pages[0].Slug+".md")); err == nil {
		t.Errorf("%s written", pages[0].Slug)
	}
}

// ExamplePagesOp refuses another wiki's page lock by its own first check:
// no example page written.
func TestExamplePagesRefuseAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := testWiki(t, map[string]string{"main/index": "# Home\n\nWelcome.\n"}), testWiki(t, nil)
	var err error
	other.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.ExamplePagesOp(ph, access.AsUser("alice"), "main/index") })
	if err == nil || !strings.HasPrefix(err.Error(), "ExamplePagesOp: ") {
		t.Errorf("written under another wiki's lock, or not refused by its own first check: %v", err)
	}
	pages, perr := examplePages(".")
	if perr != nil || len(pages) == 0 {
		t.Fatalf("example pages %v %v", pages, perr)
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "main", pages[0].Slug+".md")); err == nil {
		t.Errorf("%s written under another wiki's lock", pages[0].Slug)
	}
}

// Every exported method of Wiki that takes a PagesHeld refuses another
// wiki's value by its own first check, with no file changed
// (sharedtest.EveryTakerRefuses).
func TestEveryWikiTakerRefusesAnotherWikisLock(t *testing.T) {
	t.Parallel()
	wk, other := testWiki(t, nil), testWiki(t, nil)
	if n := sharedtest.EveryTakerRefuses(t, wk, wk.Store.Cfg.Data, sharedtest.HoldPages(t, other.Shared)); n < 1 {
		t.Error("no taker of a PagesHeld called, under the 1 of today (ExamplePagesOp): the reflection misses it")
	}
}
