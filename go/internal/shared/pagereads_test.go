package shared

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// An entry a listing of the pages can't read (a socket by a page's name)
// is skipped, for a request's pages and their facts alike, and the pages
// beside it are listed; a listing that fails as a whole (the request's
// context ended) is an error, never a list of none.
func TestPageReadsSkipAnEntryTheyCantRead(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't read as a page (a folder, a socket by its name)")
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
	if files, err := (&Req{Ctx: ctx}).PageListing(cn); err == nil {
		t.Errorf("pages listed for an ended request: %v", files)
	}
	if stats, err := (&Req{Ctx: ctx}).ListedStats(cn); err == nil {
		t.Errorf("pages' facts listed for an ended request: %v", stats)
	}
}
