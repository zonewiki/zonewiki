package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// With ZONE_SYNC on, an upload, the files of an md import and the copies
// a move takes along each have their bytes synced before their name is
// there; off, none of them is but a move's copy in another space's store,
// on disk before the old one goes whatever ZONE_SYNC says (docs/spec/tasks.md).
func TestUploadsAndTheirCopiesAreSyncedWithZoneSync(t *testing.T) {
	storeOnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	for _, on := range []bool{true, false} {
		cn := importOpContent(t)
		ph := sharedtest.HoldPages(t, cn)
		cn.Cfg.Sync = on
		synced := storetest.PastContentSelectiveSyncs(t, nil)
		assets := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main))
		if err := cn.StoreUpload(ph, access.AsUser("alice"), cn.PlaceOf("main/index"), "new.bin", strings.NewReader("bytes"), "", shared.UploadSeen{}); err != nil {
			t.Fatal(err)
		}
		if got := synced(); on != pastContentSyncedWrite(got, filepath.Join(assets, "new.bin")) || !on && len(got) != 0 {
			t.Errorf("ZONE_SYNC %v: the upload synced %q", on, got)
		}
		before := len(synced())
		if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", pastContentVaultPlan("main/my-vault"), pastContentVaultFiles, "My Vault", ""); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; pastContentSyncedIn(got, assets) != map[bool]int{true: 2, false: 0}[on] {
			t.Errorf("ZONE_SYNC %v: the import synced %q", on, got)
		}

		mw := movesWiki(t)
		mwph := sharedtest.HoldPages(t, mw)
		mw.Cfg.Sync = on
		movesPutFile(t, mw, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
		movesPutFile(t, mw, "main/x.md", []byte("# X\n\n![a](_assets/a.png)\n"))
		movesHistoryOn(t, mw)
		before = len(synced())
		if err := moveLandingPage(mwph, mw, "main/x", layouttest.Space("dev", "x2"), func() {}); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; pastContentSyncedIn(got, filepath.Join(mw.Cfg.Data, layouttest.Uploads(layouttest.Space("dev")))) != 1 {
			t.Errorf("ZONE_SYNC %v: the move's copy synced %q", on, got)
		}
	}
}

// An md import's files and a move's copies are made whole before their
// name is there: when a file's bytes are synced in an uploads folder, the
// name it is written for (the file's own, or the one its temp file is for)
// isn't there yet, so a crash of the host leaves no cut-off file under it.
func TestAnUploadsCopyHasNoNameTillItsBytesAreSynced(t *testing.T) {
	var named []string
	seen := map[string]int{} // how many uploads' bytes were synced, by their store's folder's name
	at := func(path string) {
		name := filepath.Base(path)
		if ok, _ := filepath.Match(atomicfile.TempGlob, name); ok {
			name = name[1:strings.LastIndex(name, ".tmp-")]
		}
		if st, err := os.Stat(path); err == nil && !st.IsDir() && filepath.Base(filepath.Dir(path)) == "_assets" {
			seen[filepath.Base(filepath.Dir(filepath.Dir(path)))]++
			if pagefiles.Exists(filepath.Join(filepath.Dir(path), name)) {
				named = append(named, path)
			}
		}
	}
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	cn.Cfg.Sync = true
	storetest.PastContentSelectiveSyncs(t, at)
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", pastContentVaultPlan("main/my-vault"), pastContentVaultFiles, "My Vault", ""); err != nil {
		t.Fatal(err)
	}
	mw := movesWiki(t)
	mwph := sharedtest.HoldPages(t, mw)
	mw.Cfg.Sync = true
	movesPutFile(t, mw, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, mw, "main/x.md", []byte("# X\n\n![a](_assets/a.png)\n"))
	movesHistoryOn(t, mw)
	if err := moveLandingPage(mwph, mw, "main/x", layouttest.Space("dev", "x2"), func() {}); err != nil {
		t.Fatal(err)
	}
	if len(named) != 0 {
		t.Errorf("named before their bytes were synced: %q", named)
	}
	if seen["main"] != 2 || seen["dev"] != 1 {
		t.Errorf("uploads synced %v, want the import's two in main and the move's copy in dev", seen)
	}
}
