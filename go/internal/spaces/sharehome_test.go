package spaces

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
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
	alice, slug := access.AsUser("alice"), "spaces/~/alice/journal/index"
	file := filepath.Join(wk.Cfg.Data, slug+".md")
	was := spacesFileText(t, file)
	const hand = "# Journal\n\nTyped by hand meanwhile.\n"
	wk.shareHome(alice, shareHomeEditAfterRead{wk.PageStore(), func() {
		if err := os.WriteFile(file, []byte(hand), 0o666); err != nil {
			t.Fatal(err)
		}
	}}, slug, was, "Journal")
	if got := spacesFileText(t, file); got != hand {
		t.Errorf("the home: %q, want the hand's", got)
	}
	wk.shareHome(alice, wk.PageStore(), slug, hand, "Journal")
	if got := spacesFileText(t, file); got != spaceHomeText("Journal") {
		t.Errorf("the home unchanged since its read: %q", got)
	}
}
