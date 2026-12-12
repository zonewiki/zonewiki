package content

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// A page moving to another space whose text can't be read (its file is a
// folder: no "not there", a read that failed) refuses the move's plan:
// the uploads it shows can't be told, and a page carried without their
// copies would show the files of the space it left.
func TestPageReadsRefuseAnUploadPlanTheyCantRead(t *testing.T) {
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

// A listing of the pages that failed (a socket by a page's name) is none,
// for a request's pages and their facts alike: never the part listed
// before it, which would pass for the whole wiki.
func TestPageReadsDropAListingThatFailed(t *testing.T) {
	cn := testContent(t, map[string]string{"a": "# A\n", "z": "# Z\n"})
	if n := len((&Req{}).PageFiles(cn)); n != 2 {
		t.Fatalf("%d pages listed, want 2", n)
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cn.Cfg.Data, "m.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if files := (&Req{}).PageFiles(cn); len(files) != 0 {
		t.Errorf("pages listed beside a socket: %v", files)
	}
	if stats := (&Req{}).PageStats(cn); len(stats) != 0 {
		t.Errorf("pages' facts listed beside a socket: %v", stats)
	}
	if files := (*Req)(nil).PageFiles(cn); files == nil || len(files) != 0 {
		t.Errorf("pages listed now beside a socket: %#v", files)
	}
}
