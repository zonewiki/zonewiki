package pages

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// bob's uploads' folder a link to alice's: an upload (the browser's and
// an assistant's: StoreUpload), an import's file and a move's copy into
// it are refused, and alice's folder holds what it held: each a Write,
// whose rel the store refuses through a link.
func TestNoWriterGoesThroughALinkedUploadsFolder(t *testing.T) {
	storeOnDiskOnly(t, "an uploads' folder made a symlink on disk")
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Own("alice"), "keep.png"), []byte("hers"))
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, layouttest.Own("bob")), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("alice"))), filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("bob")))); err != nil {
		t.Fatal(err)
	}
	bob, bobs := access.AsUser("bob"), cn.PlaceOf(layouttest.Own("bob", "x"))
	if err := cn.StoreUpload(ph, bob, bobs, "x.png", bytes.NewReader([]byte("his")), "", shared.UploadSeen{}); err == nil {
		t.Error("an upload into a linked uploads' folder was stored")
	}
	if _, err := cn.ImportOp(ph, bob, layouttest.Own("bob", "vault"), moveVaultPlan(layouttest.Own("bob", "vault")), moveVaultFiles, "", ""); err == nil {
		t.Error("an import's files went into a linked uploads' folder")
	}
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, "main/shown.md", []byte("# Shown\n\n![a](_assets/a.png)\n"))
	if plan, err := cn.PlanUploads(map[string]string{"main/shown": layouttest.Own("bob", "shown")}); err == nil {
		t.Errorf("a move's copy planned into a linked uploads' folder: %q", copiesSaid(plan))
	}
	if names := uploadReadsNames(t, cn, layouttest.Uploads(layouttest.Own("alice"))); !slices.Equal(names, []string{"keep.png"}) {
		t.Errorf("alice's uploads: %q", names)
	}
}

// A move's copy whose name in bob's (real) uploads' folder
// is a link to alice's file is refused at the plan: only the store's Stat
// sees it (uploadCopyOf's folder Lstat finds a folder).
func TestNoMoveCopyGoesOntoALinkAtItsName(t *testing.T) {
	storeOnDiskOnly(t, "a symlink at an upload's name")
	cn := importOpContent(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Own("alice"), "a.png"), []byte("a"))
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("bob"))), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("alice"), "a.png")), filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Own("bob"), "a.png"))); err != nil {
		t.Fatal(err)
	}
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, "main/shown.md", []byte("# Shown\n\n![a](_assets/a.png)\n"))
	if plan, err := cn.PlanUploads(map[string]string{"main/shown": layouttest.Own("bob", "shown")}); err == nil {
		t.Errorf("a move's copy planned onto a link at its name: %q", copiesSaid(plan))
	}
}
