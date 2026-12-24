package shared

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
)

// An entry a listing of the pages can't read (a socket by a page's name)
// is skipped, for a request's pages and their facts alike, and the pages
// beside it are listed; a listing that fails as a whole (the request's
// context ended) is an error, never a list of none.
func TestPageReadsSkipAnEntryTheyCantRead(t *testing.T) {
	storetest.OnDiskOnly(t, "an entry the disk can't read as a page (a folder, a socket by its name)")
	cn := testShared(t, map[string]string{"main/a": "# A\n", "main/z": "# Z\n"})
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cn.Cfg.Data, "main", "m.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if files := (&Req{}).PageFiles(cn); len(files) != 2 {
		t.Errorf("pages listed beside a socket: %v", files)
	}
	if stats, err := (&Req{}).ListedStats(cn); len(stats) != 2 || err != nil {
		t.Errorf("pages' facts listed beside a socket: %v, %v", stats, err)
	}
	if files := (*Req)(nil).PageFiles(cn); len(files) != 2 {
		t.Errorf("pages listed now beside a socket: %#v", files)
	}
	rq := &Req{}
	rq.PageFiles(cn)
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", "z.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", "m.md"), filepath.Join(cn.Cfg.Data, "main", "z.md")); err != nil {
		t.Fatal(err)
	}
	if stats, err := rq.ListedStats(cn); len(stats) != 1 || stats[0].Slug != "main/a" || err != nil {
		t.Errorf("pages' facts of the pages listed, one now a socket: %v, %v", stats, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if files, err := (&Req{Ctx: ctx}).pageListing(cn); err == nil {
		t.Errorf("pages listed for an ended request: %v", files)
	}
	if stats, err := (&Req{Ctx: ctx}).ListedStats(cn); err == nil {
		t.Errorf("pages' facts listed for an ended request: %v", stats)
	}
}

// ShownStats: every page with its times and the stamp the store gives it,
// and the request keeps them as its listing (PageFiles). A listing that
// failed as a whole is an error, and seeds nothing.
func TestShownStatsSeedsTheRequestsListing(t *testing.T) {
	cn := testShared(t, map[string]string{"main/a": "# A\n", "main/n/b": "# B\n"})
	rq := &Req{}
	got, whole, err := rq.ShownStats(cn)
	if err != nil || !whole || len(got) != 2 {
		t.Fatalf("%d pages listed, whole %v, %v; want 2, whole", len(got), whole, err)
	}
	for _, p := range got {
		pi, err := cn.PageStore().Stat(context.Background(), p.Slug)
		if err != nil || p.Mtime.IsZero() || p.Created.IsZero() || p.At != pi.At || !p.Mtime.Equal(pi.Modified) || !p.Created.Equal(pi.Created) {
			t.Errorf("%s listed as %+v; the store says %+v, %v", p.Slug, p, pi, err)
		}
	}
	if len(rq.Files) != len(got) {
		t.Errorf("the request's listing: %d files of %d", len(rq.Files), len(got))
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	failed := &Req{Ctx: ended, User: access.AsUser("alice")}
	if got, _, err := failed.ShownStats(cn); err == nil || got != nil || failed.Files != nil {
		t.Errorf("a listing that failed: %v, %v, %d files", got, err, len(failed.Files))
	}
}
