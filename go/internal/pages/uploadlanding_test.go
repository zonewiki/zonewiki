package pages

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// An upload rests on what its "replace?" question saw: a file put at the
// name since (where none was seen, as for unique=1 and an assistant's free
// name too), or changed since it was seen or since what it held was
// committed, refuses it as uploaded meanwhile, the file there kept; over the
// file seen it is written, what a hand left there a version before.
func TestUploadLandingRestsOnWhatWasSeenOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, _ *Pages) {
		cn := importOpContent(t)
		ph := sharedtest.HoldPages(t, cn)
		alice, main := access.AsUser("alice"), cn.PlaceOf("main/index")
		seen, there, err := cn.SeeUpload(main, "a.png")
		if err != nil || there {
			t.Fatalf("nothing there yet: %v %v", there, err)
		}
		accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), storeText("theirs"))
		if err := cn.StoreUpload(ph, alice, main, "a.png", strings.NewReader("mine"), "", seen); !UploadedMeanwhile(err) {
			t.Errorf("an upload over a file put there since: %v", err)
		}
		if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png")); got != "theirs" {
			t.Errorf("the file put there since holds %q", got)
		}
		if seen, _, err = cn.SeeUpload(main, "a.png"); err != nil {
			t.Fatal(err)
		}
		accesstest.LandDraft(t, cn.Access, "bob", layouttest.Uploads(layouttest.Main, "a.png"), "changed again") // in no version, on SQLite too
		if err := cn.StoreUpload(ph, alice, main, "a.png", strings.NewReader("mine"), "", seen); !UploadedMeanwhile(err) {
			t.Errorf("an upload over a file changed since it was seen: %v", err)
		}
		if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png")); got != "changed again" {
			t.Errorf("the file changed since holds %q", got)
		}
		if kept := accesstest.VersionsSaying(t, cn.Access, "Save a.png"); len(kept) != 0 {
			t.Errorf("refused, but what the file held was committed: %v", kept)
		}
		if seen, _, err = cn.SeeUpload(main, "a.png"); err != nil {
			t.Fatal(err)
		}
		accesstest.EditOnNextCommit(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main, "a.png")), "changed while kept")
		if err := cn.StoreUpload(ph, alice, main, "a.png", strings.NewReader("mine"), "", seen); !UploadedMeanwhile(err) {
			t.Errorf("an upload over a file changed since what it held was committed: %v", err)
		}
		if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png")); got != "changed while kept" {
			t.Errorf("the file changed while it was committed holds %q", got)
		}
		if seen, _, err = cn.SeeUpload(main, "a.png"); err != nil {
			t.Fatal(err)
		}
		if err := cn.StoreUpload(ph, alice, main, "a.png", strings.NewReader("mine"), "", seen); err != nil {
			t.Fatal(err)
		}
		if kept := accesstest.VersionsSaying(t, cn.Access, "Save a.png"); len(kept) == 0 || kept[len(kept)-1].Author != "bob" {
			t.Errorf("what bob left there was committed as %v, want as his", kept)
		}
		past := map[string]bool{}
		for _, v := range accesstest.VersionsSaying(t, cn.Access, "") {
			text, _ := accesstest.MainHistory(t, cn.Access).TextAt(t.Context(), v.ID, layouttest.Uploads(layouttest.Main, "a.png"))
			past[text] = true
		}
		if !past["changed again"] || !past["changed while kept"] || !past["mine"] {
			t.Errorf("the history holds %v, want each text the file held when it was committed or written over", past)
		}
		if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png")); got != "mine" {
			t.Errorf("over the file seen: %q", got)
		}
		if name, err := cn.StoreFreeUpload(ph, alice, main, "a.png", strings.NewReader("free"), ""); err != nil || name != "a-2.png" {
			t.Errorf("a free name: %q %v", name, err)
		}
	})
}

// An upload whose place's folder can't be looked at (EACCES) is refused
// with the words for one that can't be written now, never as a bad name,
// and never read as nothing there (no "replace?" question, a free name
// taken for one): nothing is written.
func TestUploadLandingRefusesWhatItCantLookAt(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode keeps it from being looked into; SQLite's case: TestOnSQLiteUploadLandingRefusesWhatItCantLookAt")
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, main := access.AsUser("alice"), cn.PlaceOf("main/index")
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("kept"))
	accesstest.LockFolder(t, cn.Access, layouttest.Uploads(layouttest.Main), 0)
	want := msgUploadUnwritable.With("a.png").String()
	if _, there, err := cn.SeeUpload(main, "a.png"); err == nil || err.Error() != want {
		t.Errorf("the question saw there=%v and %v, want %q", there, err, want)
	}
	if err := cn.StoreUpload(ph, alice, main, "a.png", strings.NewReader("mine"), "", shared.UploadSeen{}); err == nil || err.Error() != want {
		t.Errorf("an upload into a folder it can't look at: %v, want %q", err, want)
	}
	if name, err := cn.StoreFreeUpload(ph, alice, main, "a.png", strings.NewReader("mine"), ""); err == nil || err.Error() != want {
		t.Errorf("a free name in a folder it can't look at: %q %v, want %q", name, err, want)
	}
	if _, err := cn.freeUploadName(main, "a.png"); err == nil {
		t.Error("a name the store can't look at was free")
	}
	_ = os.Chmod(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main)), 0o777)
	if names := moveAssetNames(t, cn); len(names) != 1 || uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png")) != "kept" {
		t.Errorf("the folder holds %q", names)
	}
}

// An upload over a file is refused, the file kept, where git can't say
// whether it holds what no version has, can't commit that, or can't say
// whether it takes the file: never read as nothing to keep.
func TestUploadLandingRefusesWhatItCantKeep(t *testing.T) {
	storeOnDiskOnly(t, "git failing: only git has it")
	for _, fails := range []string{"status", "commit", "ls-files"} {
		t.Run(fails, func(t *testing.T) {
			cn := importOpContent(t)
			ph := sharedtest.HoldPages(t, cn)
			main, rel := cn.PlaceOf("main/index"), layouttest.Uploads(layouttest.Main, "a.png")
			accesstest.ByHand(t, cn.Access, rel, storeText("theirs"))
			seen, _, err := cn.SeeUpload(main, "a.png")
			if err != nil {
				t.Fatal(err)
			}
			plaintest.FailingGit(t, fails)
			err = cn.StoreUpload(ph, access.AsUser("alice"), main, "a.png", strings.NewReader("mine"), "", seen)
			if got := uploadLandingFile(t, cn, rel); err == nil || UploadedMeanwhile(err) || got != "theirs" {
				t.Errorf("answers %v, the file holds %q; want it refused, the file kept", err, got)
			}
			if want := msgUploadUnwritable.With("a.png").String(); fails != "ls-files" && err != nil && err.Error() != want {
				t.Errorf("answers %q, want %q", err, want)
			}
		})
	}
}

// An upload whose size can't be told is an error before the store is
// asked, nothing written: never a size 0 that asks no room.
func TestUploadLandingSizeUntoldRefuses(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.StoreUpload(ph, access.AsUser("alice"), cn.PlaceOf("main/index"), "a.png", uploadLandingNoSeek{strings.NewReader("x")}, "", shared.UploadSeen{}); err == nil || errors.Is(err, storage.ErrBodySize) {
		t.Errorf("an upload whose size can't be told: %v", err)
	}
	if names := moveAssetNames(t, cn); len(names) != 0 {
		t.Errorf("written: %q", names)
	}
}

// An import's files land with its pages, in one landing: a file that
// can't be read, a page made meanwhile and a file uploaded meanwhile at
// one of its names each leave nothing of it, no page, no file.
func TestImportLandingIsAllOrNone(t *testing.T) {
	t.Parallel()
	for name, then := range map[string]func(t *testing.T, cn *Pages) func(){
		"a file unread": func(*testing.T, *Pages) func() { return nil },
		"a page meanwhile": func(t *testing.T, cn *Pages) func() {
			return func() { accesstest.PutFile(t, cn.Access, "main/vault/garden.md", []byte("# Theirs\n")) }
		},
		"a file meanwhile": func(t *testing.T, cn *Pages) func() {
			return func() {
				accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "deck.pdf"), []byte("theirs"))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			if name != "a file unread" {
				storeOnDiskOnly(t, "a write between the landing's reads: SQLite's landing is one transaction, the write waits for it")
			}
			t.Parallel()
			cn := importOpContent(t)
			ph := sharedtest.HoldPages(t, cn)
			src := uploadLandingFS{MapFS: moveVaultFiles, at: "My Vault/deck.pdf", then: then(t, cn)}
			if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/vault", moveVaultPlan("main/vault"), src, "", ""); err == nil {
				t.Fatal("imported")
			}
			if got := uploadLandingFile(t, cn, layouttest.Uploads(layouttest.Main, "pic.png")); got != "" {
				t.Errorf("a file of it left: %q", got)
			}
			if _, there := accesstest.DataFile(t, cn.Access, "main/vault/index.md"); there {
				t.Error("its index left")
			}
		})
	}
}

// An import whose place's uploads can't be looked at is refused with the
// cause (the name's planning fails), never its files left out as having
// no name.
func TestImportLandingNameUntoldRefuses(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unreadable")
	t.Parallel()
	cn := importOpContent(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "old.png"), []byte("x"))
	accesstest.LockFolder(t, cn.Access, layouttest.Uploads(layouttest.Main), 0)
	opts, err := cn.ImportOptions(access.AsUser("alice"), "main/vault")
	if err != nil {
		t.Fatal(err)
	}
	if name, err := opts.FileName("pic.png"); err == nil {
		t.Errorf("a name in a folder it can't look at: %q and no error", name)
	} else if _, ok := refusal.RefusalOf(err); !ok {
		t.Errorf("not said as a refusal: %v", err)
	}
}

// A name the store keeps for itself (.git, .zone, as any file system
// reads them: GIT~1 is .git's short name) is refused as a bad name by
// every door, the question and the write alike, never answered "not
// there": the store's rules (storage.NameRules.CleanRel) refuse it at any
// depth, so a question that asked the store would read its refusal as
// nothing there.
func TestUploadLandingOwnNamesAreBadNames(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, main := access.AsUser("alice"), cn.PlaceOf("main/index")
	for _, name := range []string{".git", ".zone", ".GIT", "GIT~1", "git~12", "ZONE~1"} {
		want := msgUploadBadName.With(name).String()
		if _, there, err := cn.SeeUpload(main, name); err == nil || err.Error() != want {
			t.Errorf("the question of %q: there %v, %v", name, there, err)
		}
		if err := cn.StoreUpload(ph, alice, main, name, strings.NewReader("x"), "", shared.UploadSeen{}); err == nil || err.Error() != want {
			t.Errorf("the write of %q: %v", name, err)
		}
	}
}

// A page or folder named as a store's own folder (.git, git~1, .git's
// short name) is refused as a name no page can have, before the store is
// asked, never with the store's own error (the "~" rule and the dot
// folder rule answer first; PagePart refuses them too).
func TestPageOwnNamesAreBadNames(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	for _, slug := range []string{"git~1", "notes/GIT~1/p", "notes/.git", "notes/\u200c.git", ".zone"} {
		err := cn.CreatePageOp(ph, alice, slug, "# x\n", "")
		if _, ok := refusal.RefusalOf(err); !ok || strings.Contains(err.Error(), "store's rules") {
			t.Errorf("a page %q: %v", slug, err)
		}
	}
}
