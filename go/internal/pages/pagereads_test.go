package pages

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
)

// A page moving to another space whose text can't be read (its file is a
// folder: no "not there", a read that failed) refuses the move's plan:
// the uploads it shows can't be told, and a page carried without their
// copies would show the files of the space it left.
func TestPageReadsRefuseAnUploadPlanTheyCantRead(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't read as a page (a folder, a socket by its name)")
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "main", "p.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if plan, err := cn.PlanUploads(map[string]string{"main/p": layouttest.Space("dev", "p")}); err == nil {
		t.Errorf("a page that can't be read planned: %+v", plan)
	}
	if _, err := cn.PlanUploads(map[string]string{"main/gone": layouttest.Space("dev", "gone")}); err != nil {
		t.Errorf("a page that isn't there refused the plan: %v", err)
	}
}
