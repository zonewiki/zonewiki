package content

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/refusal"
)

// uploadReadsRefused: err is a refusal of the kind k.
func uploadReadsRefused(err error, k refusal.Refusal) bool {
	re, ok := refusal.RefusalOf(err)
	return ok && re.Kind == k
}

// An upload whose folder can't be looked into is no "not there" to any
// read of it (OpenUpload, StatUpload): an error, so the door answers 404
// and logs it; a name that is no file of the place's is "not there".
func TestAnUploadThatCantBeLookedAtIsNoMissingOne(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("png"))
	main := cn.PlaceOf("main/index")
	if f, err := cn.OpenUpload(main, "a.png"); err != nil {
		t.Fatalf("OpenUpload of a readable upload: %v", err)
	} else {
		f.Close()
	}
	if _, err := cn.OpenUpload(main, ".a.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("OpenUpload of a name no upload has: %v; want not there", err)
	}
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "dir.png/x.md"), []byte("# X\n"))
	if _, err := cn.StatUpload(main, "dir.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("StatUpload of a folder at an upload's name: %v; want not there", err)
	}
	t.Run("unreadable", func(t *testing.T) {
		storeOnDiskOnly(t, "a folder its mode makes unreadable")
		modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main)))
		if f, err := cn.OpenUpload(main, "a.png"); err == nil || errors.Is(err, fs.ErrNotExist) {
			if f != nil {
				f.Close()
			}
			t.Errorf("OpenUpload in a folder that can't be looked into: %v; want an error", err)
		}
		if _, err := cn.StatUpload(main, "a.png"); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("StatUpload in a folder that can't be looked into: %v; want an error", err)
		}
	})
}

// A move whose page shows a file of its space that can't be looked at (its
// folder unreadable), or that can't be compared with one of the same size
// where its copy goes, is refused: never planned as "not an upload", which
// would move the page with a link to a file its new readers can't open.
func TestAMoveRefusesAFileItCantLookAt(t *testing.T) {
	storeOnDiskOnly(t, "an upload and a folder their modes make unreadable")
	t.Parallel()
	cn := moveWiki(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("b"))
	accesstest.PutFile(t, cn.Access, "main/x.md", []byte("# X\n\n![a](_assets/a.png)\n"))
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), "a.png")))
	if _, err := cn.PlanUploads(map[string]string{"main/x": layouttest.Space("dev", "x")}); !uploadReadsRefused(err, refusal.RefusedConflict) {
		t.Errorf("a copy that can't be compared with what is there: %v; want refused", err)
	}
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main)))
	if plan, err := cn.PlanUploads(map[string]string{"main/x": layouttest.Space("dev", "x")}); !uploadReadsRefused(err, refusal.RefusedConflict) {
		t.Errorf("a file of the space that can't be looked at: %q, %v; want refused", copiesSaid(plan), err)
	}
}
