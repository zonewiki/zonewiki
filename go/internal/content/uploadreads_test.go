package content

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/refusal"
)

// uploadReadsNames: the names in the folder rel of the wiki, sorted.
func uploadReadsNames(t *testing.T, cn *Content, rel string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// uploadReadsRefused: err is a refusal of the kind k.
func uploadReadsRefused(err error, k refusal.Refusal) bool {
	re, ok := refusal.RefusalOf(err)
	return ok && re.Kind == k
}

// An upload whose folder can't be looked into is no "not there" to any
// read of it (OpenUpload, StatUpload) nor to a writer by path
// (writableUploadPath): an error, so the door answers 404 and logs it, and
// nothing is written over what may be there; a name that is no file of the
// place's is "not there".
func TestAnUploadThatCantBeLookedAtIsNoMissingOne(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("png"))
	main := cn.PlaceOf("index")
	if f, err := cn.OpenUpload(main, "a.png"); err != nil {
		t.Fatalf("OpenUpload of a readable upload: %v", err)
	} else {
		f.Close()
	}
	if _, err := cn.OpenUpload(main, ".a.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("OpenUpload of a name no upload has: %v; want not there", err)
	}
	putFile(t, cn, "_assets/dir.png/x.md", []byte("# X\n"))
	if _, err := cn.StatUpload(main, "dir.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("StatUpload of a folder at an upload's name: %v; want not there", err)
	}
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "_assets"))
	if f, err := cn.OpenUpload(main, "a.png"); err == nil || errors.Is(err, fs.ErrNotExist) {
		if f != nil {
			f.Close()
		}
		t.Errorf("OpenUpload in a folder that can't be looked into: %v; want an error", err)
	}
	if _, err := cn.StatUpload(main, "a.png"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("StatUpload in a folder that can't be looked into: %v; want an error", err)
	}
	if _, have, err := cn.writableUploadPath(main, "b.png"); err == nil {
		t.Errorf("writableUploadPath in a folder that can't be looked into: %v, nil; want an error", have)
	}
}

// bob's uploads' folder a link to alice's: an upload (the browser's and
// an assistant's: StoreUpload), an import's file and a move's copy into
// it are refused, and alice's folder holds what it held. Written against
// UploadPath's own link check, kept as it is while each writer moves onto
// the store (writableUploadPath, then a Write).
func TestNoWriterGoesThroughALinkedUploadsFolder(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	putFile(t, cn, "spaces/~/alice/_assets/keep.png", []byte("hers"))
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "spaces/~/bob"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cn.Cfg.Data, "spaces/~/alice/_assets"), filepath.Join(cn.Cfg.Data, "spaces/~/bob/_assets")); err != nil {
		t.Fatal(err)
	}
	bob, bobs := access.AsUser("bob"), cn.PlaceOf("spaces/~/bob/x")
	if err := cn.StoreUpload(bob, bobs, "x.png", bytes.NewReader([]byte("his")), "", UploadSeen{}); err == nil {
		t.Error("an upload into a linked uploads' folder was stored")
	}
	if _, err := cn.ImportOp(bob, "spaces/~/bob/vault", moveVaultPlan("spaces/~/bob/vault"), moveVaultFiles, "", ""); err == nil {
		t.Error("an import's files went into a linked uploads' folder")
	}
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "shown.md", []byte("# Shown\n\n![a](/_assets/a.png)\n"))
	if plan, err := cn.PlanUploads(map[string]string{"shown": "spaces/~/bob/shown"}); err == nil {
		t.Errorf("a move's copy planned into a linked uploads' folder: %q", copiesSaid(plan))
	}
	if names := uploadReadsNames(t, cn, "spaces/~/alice/_assets"); !slices.Equal(names, []string{"keep.png"}) {
		t.Errorf("alice's uploads: %q", names)
	}
}

// A move whose page shows a file of its space that can't be looked at (its
// folder unreadable), or that can't be compared with one of the same size
// where its copy goes, is refused: never planned as "not an upload", which
// would move the page with a link to a file its new readers can't open.
func TestAMoveRefusesAFileItCantLookAt(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "spaces/dev/_assets/a.png", []byte("b"))
	putFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "spaces/dev/_assets/a.png"))
	if _, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"}); !uploadReadsRefused(err, refusal.RefusedConflict) {
		t.Errorf("a copy that can't be compared with what is there: %v; want refused", err)
	}
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "_assets"))
	if plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"}); !uploadReadsRefused(err, refusal.RefusedConflict) {
		t.Errorf("a file of the space that can't be looked at: %q, %v; want refused", copiesSaid(plan), err)
	}
}

// A move's copy whose name in bob's (real) uploads' folder
// is a link to alice's file is refused at the plan: only
// writableUploadPath sees it (uploadCopyOf's folder Lstat finds a folder).
func TestNoMoveCopyGoesOntoALinkAtItsName(t *testing.T) {
	cn := importOpContent(t)
	putFile(t, cn, "spaces/~/alice/_assets/a.png", []byte("a"))
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "spaces/~/bob/_assets"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cn.Cfg.Data, "spaces/~/alice/_assets/a.png"), filepath.Join(cn.Cfg.Data, "spaces/~/bob/_assets/a.png")); err != nil {
		t.Fatal(err)
	}
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "shown.md", []byte("# Shown\n\n![a](/_assets/a.png)\n"))
	if plan, err := cn.PlanUploads(map[string]string{"shown": "spaces/~/bob/shown"}); err == nil {
		t.Errorf("a move's copy planned onto a link at its name: %q", copiesSaid(plan))
	}
}
