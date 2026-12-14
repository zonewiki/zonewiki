package content

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/shared"
)

// A page moving to another space whose text can't be read (its file is a
// folder: no "not there", a read that failed) refuses the move's plan:
// the uploads it shows can't be told, and a page carried without their
// copies would show the files of the space it left.
func TestPageReadsRefuseAnUploadPlanTheyCantRead(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't read as a page (a folder, a socket by its name)")
	cn := spacesWiki(t)
	writeSpace(t, cn, "dev", "members = alice:owns\n")
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "p.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if plan, err := cn.PlanUploads(map[string]string{"p": "spaces/dev/p"}); err == nil {
		t.Errorf("a page that can't be read planned: %+v", plan)
	}
	if _, err := cn.PlanUploads(map[string]string{"gone": "spaces/dev/gone"}); err != nil {
		t.Errorf("a page that isn't there refused the plan: %v", err)
	}
}

// An entry a listing of the pages can't read (a socket by a page's name)
// is skipped, for a request's pages and their facts alike, and the pages
// beside it are listed; a listing that fails as a whole (the request's
// context ended) is an error, never a list of none.
func TestPageReadsSkipAnEntryTheyCantRead(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't read as a page (a folder, a socket by its name)")
	cn := testContent(t, map[string]string{"a": "# A\n", "z": "# Z\n"})
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cn.Cfg.Data, "m.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if files := (&shared.Req{}).PageFiles(cn.Shared); len(files) != 2 {
		t.Errorf("pages listed beside a socket: %v", files)
	}
	if stats, err := (&shared.Req{}).ListedStats(cn.Shared); len(stats) != 2 || err != nil {
		t.Errorf("pages' facts listed beside a socket: %v, %v", stats, err)
	}
	if files := (*shared.Req)(nil).PageFiles(cn.Shared); len(files) != 2 {
		t.Errorf("pages listed now beside a socket: %#v", files)
	}
	rq := &shared.Req{}
	rq.PageFiles(cn.Shared)
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "z.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "m.md"), filepath.Join(cn.Cfg.Data, "z.md")); err != nil {
		t.Fatal(err)
	}
	if stats, err := rq.ListedStats(cn.Shared); len(stats) != 1 || stats[0].Slug != "a" || err != nil {
		t.Errorf("pages' facts of the pages listed, one now a socket: %v, %v", stats, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if files, err := (&shared.Req{Ctx: ctx}).PageListing(cn.Shared); err == nil {
		t.Errorf("pages listed for an ended request: %v", files)
	}
	if stats, err := (&shared.Req{Ctx: ctx}).ListedStats(cn.Shared); err == nil {
		t.Errorf("pages' facts listed for an ended request: %v", stats)
	}
}
