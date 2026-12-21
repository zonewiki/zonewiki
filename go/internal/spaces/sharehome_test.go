package spaces

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// shareHomeEditAfterRead: the wiki's pages, each Read handing out the
// text and stamp it read, then the page edited by hand (edit).
type shareHomeEditAfterRead struct {
	storage.Pages
	edit func()
}

func (r shareHomeEditAfterRead) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	text, at, err := r.Pages.Read(ctx, slug)
	r.edit()
	return text, at, err
}

// Share…'s home rests on its read (the stamp, PageWrite.At): a home
// changed by hand after it is left as the hand wrote it; unchanged, it
// becomes the made space's.
func TestShareHomeLeavesAHomeChangedAfterItsRead(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	alice, slug := access.AsUser("alice"), layouttest.Private("alice", "journal", "index")
	file := filepath.Join(wk.Cfg.Data, slug+".md")
	was := spacesFileText(t, wk, file)
	const hand = "# Journal\n\nTyped by hand meanwhile.\n"
	wk.shareHome(ph, alice, shareHomeEditAfterRead{wk.PageStore(), func() {
		spacesPathByHand(t, wk, file, hand, 0o666)
	}}, slug, was, "Journal")
	if got := spacesFileText(t, wk, file); got != hand {
		t.Errorf("the home: %q, want the hand's", got)
	}
	wk.shareHome(ph, alice, wk.PageStore(), slug, hand, "Journal")
	if got := spacesFileText(t, wk, file); got != spaceHomeText("Journal") {
		t.Errorf("the home unchanged since its read: %q", got)
	}
}

// shareHomeReadFails: the wiki's pages, each Read refused.
type shareHomeReadFails struct{ storage.Pages }

func (shareHomeReadFails) Read(context.Context, string) (string, storage.Stamp, error) {
	return "", storage.Stamp{}, errors.New("the disk refused")
}

// A home Share… can't read is left as it is, said in the log. Not
// parallel: it reads the process's standard error.
func TestShareHomeSaysAReadThatFails(t *testing.T) {
	wk := sharedJournal(t)
	ph := sharedtest.HoldPages(t, wk)
	slug := layouttest.Private("alice", "journal", "index")
	was := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, slug+".md"))
	log := spacesStderrOf(t, func() {
		wk.shareHome(ph, access.AsUser("alice"), shareHomeReadFails{wk.PageStore()}, slug, was, "Journal")
	})
	if !strings.Contains(log, slug) || !strings.Contains(log, "the disk refused") {
		t.Errorf("the log: %q", log)
	}
	if got := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, slug+".md")); got != was {
		t.Errorf("the home: %q", got)
	}
}
