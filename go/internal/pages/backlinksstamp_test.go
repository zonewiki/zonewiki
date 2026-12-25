package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// backlinksStampSlugs: the slugs of a new request's Backlinks of slug.
func backlinksStampSlugs(t *testing.T, cn *Pages, slug string) []string {
	t.Helper()
	refs, _, err := cn.Backlinks(&shared.Req{}, slug)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range refs {
		out = append(out, b.Slug)
	}
	return out
}

// A request's Backlinks take each page's entry by the stamp its listing
// gave: a page changed by hand since the entry was cached (a new stamp)
// is read again, its link counted, one it dropped no longer; the page
// itself is none of its own.
func TestReqBacklinksGoByTheListingsStamps(t *testing.T) {
	t.Parallel()
	reqBacklinksGoByTheListingsStamps(t)
}

// TestReqBacklinksGoByTheListingsStamps on SQLite.
func TestOnSQLiteReqBacklinksGoByTheListingsStamps(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestReqBacklinksGoByTheListingsStamps")
	reqBacklinksGoByTheListingsStamps(t)
}

// reqBacklinksGoByTheListingsStamps: TestReqBacklinksGoByTheListingsStamps, on the store in use.
func reqBacklinksGoByTheListingsStamps(t *testing.T) {
	cn := testPages(t, map[string]string{"main/a": "# A\n\n[[b]]\n", "main/b": "# B\n\n[[b]]\n", "main/c": "# C\n"})
	if got := backlinksStampSlugs(t, cn, "main/b"); !slices.Equal(got, []string{"main/a"}) {
		t.Fatalf("backlinks of b: %q", got)
	}
	texts := map[string]string{"main/c.md": "# C\n\nnow [[b]], at more length\n", "main/a.md": "# A\n\nnone now, at more length\n"}
	if storetest.KeptWhole() {
		var writes []storage.Write
		for rel, text := range texts {
			writes = append(writes, storage.Write{Rel: rel, Text: &text})
		}
		accesstest.LandByHand(t, cn.Access, "bob", "", writes)
	} else {
		for rel, text := range texts {
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, rel), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := backlinksStampSlugs(t, cn, "main/b"); !slices.Equal(got, []string{"main/c"}) {
		t.Errorf("backlinks of b after a and c changed by hand: %q", got)
	}
}

// A request whose listing fails as a whole (its context ended) has the
// listing's error for Backlinks, never "no page links here".
func TestReqBacklinksSayAFailedListing(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n\n[[b]]\n", "main/b": "# B\n"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if refs, _, err := cn.Backlinks(&shared.Req{Ctx: ctx}, "main/b"); err == nil {
		t.Errorf("a failed listing gave backlinks %v and no error", refs)
	}
}

// A request that ends while the pages are read has its own error, not a
// list that may lack some.
func TestShownWithOfARequestEndedMeanwhileIsAnError(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n"})
	ctx, end := context.WithCancel(context.Background())
	defer end()
	got, unread, err := cn.ShownWith(&shared.Req{Ctx: ctx}, "", func(string, pagefiles.PageMetaEntry) bool { end(); return true })
	if got != nil || unread != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("%v, unread %v, %v; want the request's end alone", got, unread, err)
	}
}
