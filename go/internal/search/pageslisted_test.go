package search_test

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"zonewiki/internal/shared"
)

// PagesListed answers the error of a listing of the pages that failed as
// a whole (the request ended), which a search answers as an error, and
// nil where the listing only skipped an entry it couldn't read (a socket
// by a page's name): the pages beside it are searched.
func TestPagesListedFailsOnlyAListingThatFailedAsAWhole(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/a": "# A\n\nalpha one\n", "main/z": "# Z\n\nalpha two\n"})
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wk.PagesListed(&shared.Req{Ctx: ended}); err == nil {
		t.Error("a listing for an ended request passed")
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(wk.Cfg.Data, "m.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	rq := &shared.Req{}
	if err := wk.PagesListed(rq); err != nil {
		t.Errorf("a listing that skipped a socket failed: %v", err)
	}
	if hits := wk.SearchIndex(rq).Search("alpha", 5); len(hits) != 2 {
		t.Errorf("the pages beside the socket: %d hits", len(hits))
	}
}
