package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/taskfiles"
)

// endKeepsUploadsGarden: gitOpsWiki with garden's beds showing a.png, an
// upload no page shows (b.pdf), a page on disk the index may not hold
// (stray.md) and another file (notes.txt).
func endKeepsUploadsGarden(t *testing.T) *Wiki {
	t.Helper()
	wk := gitOpsWiki(t)
	putTestFile(t, wk, "spaces/garden/beds.md", "# Beds\n\n![a](/spaces/garden/_assets/a.png)\n")
	if err := wk.GitCommit("alice", "Save", filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")); err != nil {
		t.Fatal(err)
	}
	putTestFile(t, wk, "spaces/garden/_assets/a.png", "png")
	putTestFile(t, wk, "spaces/garden/_assets/b.pdf", "pdf")
	putTestFile(t, wk, "spaces/garden/stray.md", "# Stray\n")
	putTestFile(t, wk, "spaces/garden/notes.txt", "notes")
	return wk
}

// endKeepsUploadsCheck: each of rels is there, or (there false) isn't.
func endKeepsUploadsCheck(t *testing.T, wk *Wiki, there bool, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if Exists(filepath.Join(wk.Cfg.Data, rel)) != there {
			t.Errorf("%s there: %v, want %v", rel, !there, there)
		}
	}
}

// End, by Delete and by Move, deletes the space's pages, on disk too where
// the index may not hold one, and its other files, but keeps its uploads,
// shown or not, closed: served to no one while it is ended, not under a
// new space of its name either, which can't be made; Restore serves them
// again, and a page deleted by the end and restored from its Deleted
// Pages shows its image again. A Move copies what its pages show along,
// the original staying with the space.
func TestAnEndKeepsItsSpacesUploadsForRestore(t *testing.T) {
	t.Parallel()
	for _, pages := range []string{SpacePagesDelete, SpacePagesMove} {
		t.Run(pages, func(t *testing.T) {
			t.Parallel()
			wk := endKeepsUploadsGarden(t)
			alice, garden := AsUser("alice"), spacePlace("garden")
			to, folder := "", ""
			if pages == SpacePagesMove {
				writeSpace(t, wk, "shed", "members = alice:owns\n")
				to, folder = "shed", "old-garden"
			}
			if _, err := endIt(t, wk, alice, "garden", pages, to, folder); err != nil {
				t.Fatal(err)
			}
			wk.takeSpacesNow()
			endKeepsUploadsCheck(t, wk, true, "spaces/garden/_assets/a.png", "spaces/garden/_assets/b.pdf")
			endKeepsUploadsCheck(t, wk, false, "spaces/garden/beds.md", "spaces/garden/stray.md", "spaces/garden/notes.txt")
			if pages == SpacePagesMove {
				endKeepsUploadsCheck(t, wk, true, "spaces/shed/old-garden/beds.md", "spaces/shed/_assets/a.png")
				endKeepsUploadsCheck(t, wk, false, "spaces/shed/_assets/b.pdf")
			}
			if path, ok := wk.UploadPath(garden, "a.png"); ok {
				t.Errorf("an ended space's kept upload is served: %s", path)
			}
			if _, err := wk.MakeSpaceOp(AsUser("bob"), "garden", "", nil); !refusedWith(err, RefusedExists) {
				t.Errorf("a new space took the ended one's name: %v", err)
			}
			if _, err := wk.MakeSpaceOnHost("garden", entries(t, wk, "bob:owns"), true); err == nil {
				t.Error("the host made a new space on the ended one's folder")
			}
			if err := wk.RestoreSpaceOp(alice, "garden", restoreSpaceYes(wk, alice, "garden")); err != nil {
				t.Fatal(err)
			}
			wk.takeSpacesNow()
			if path, ok := wk.UploadPath(garden, "b.pdf"); !ok || !Exists(path) {
				t.Errorf("a restored space's upload isn't served: %q %v", path, ok)
			}
			if pages == SpacePagesMove {
				return // beds is in shed, not deleted
			}
			sha, _, _, ok := wk.LastDeletion(alice, "spaces/garden/beds")
			if !ok {
				t.Fatal("beds isn't in the Deleted Pages")
			}
			if _, err := wk.RestoreDeletedOp(alice, "spaces/garden/beds", sha, ""); err != nil {
				t.Fatal(err)
			}
			if text := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")); !strings.Contains(text, "/spaces/garden/_assets/a.png") {
				t.Errorf("beds restored reads %q", text)
			}
			if path, ok := wk.UploadPath(wk.PlaceOf("spaces/garden/beds"), "a.png"); !ok || fileText(t, path) != "png" {
				t.Errorf("the image of beds restored isn't served: %q %v", path, ok)
			}
		})
	}
}

// A space that holds files and no page asks the question that says they
// stay closed with it, not that it holds nothing, so does one whose
// uploads can't be read; Restore's says they come back with it. The end
// keeps them.
func TestAnEndOfASpaceWithFilesOnlySaysTheyStay(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := AsUser("alice")
	writeSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	putTestFile(t, wk, "spaces/shed/_assets/a.png", "png")
	wk.PagesMu.Lock()
	_, err := wk.EndSpaceOp(alice, "shed", "", "", "", "", false)
	wk.PagesMu.Unlock()
	var ask *AskError
	if !errors.As(err, &ask) || ask.Text() != msgSpaceEndFilesAsk.With("The shed").String() {
		t.Fatalf("asked %v", err)
	}
	if _, err := endIt(t, wk, alice, "shed", "", "", ""); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	endKeepsUploadsCheck(t, wk, true, "spaces/shed/_assets/a.png")
	err = wk.RestoreSpaceOp(alice, "shed", "")
	if !errors.As(err, &ask) || !strings.HasSuffix(ask.Text(), ". Its files come back with it.") {
		t.Errorf("Restore asked %v", err)
	}

	dir := filepath.Join(wk.Cfg.Data, "spaces/garden/_assets")
	putTestFile(t, wk, "spaces/garden/_assets/x/a.png", "png")
	if err := os.Chmod(filepath.Join(dir, "x"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "x"), 0o755) })
	if _, err := os.ReadDir(filepath.Join(dir, "x")); err == nil {
		t.Skip("the folder is read anyway (root with DAC_OVERRIDE)")
	}
	if !wk.uploadsKept("spaces/garden") || wk.uploadsKept("spaces/none") {
		t.Error("uploads that can't be read are taken for none, or a missing folder for some")
	}
}

// The yes to ending a space with files and no pages is to that question:
// its last file gone before the yes, or a first one come to a space asked
// as empty, asks again and ends nothing.
func TestAYesToEndingASpaceWithFilesIsNoYesWithoutThem(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	alice := AsUser("alice")
	writeSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	file := filepath.Join(wk.Cfg.Data, "spaces/shed/_assets/a.png")
	asked := func(yes string, want message) {
		t.Helper()
		wk.PagesMu.Lock()
		_, err := wk.EndSpaceOp(alice, "shed", "", "", "", yes, false)
		wk.PagesMu.Unlock()
		var ask *AskError
		if !errors.As(err, &ask) || ask.Text() != want.With("The shed").String() {
			t.Fatalf("asked %v", err)
		}
		wk.takeSpacesNow()
		if sp, ok := wk.Space("shed"); !ok || sp.Ended {
			t.Fatalf("the shed is ended: %+v", sp)
		}
	}
	putTestFile(t, wk, "spaces/shed/_assets/a.png", "png")
	withFile := endSpaceYes(wk, alice, "shed", "", "", "")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	asked(withFile, msgSpaceEndEmptyAsk)
	empty := endSpaceYes(wk, alice, "shed", "", "", "")
	putTestFile(t, wk, "spaces/shed/_assets/a.png", "png")
	asked(empty, msgSpaceEndFilesAsk)
}

// Make private's end deletes what no page took along, its uploads too,
// only once its checks pass (planSpaceEnd): refused (frank doesn't manage
// garden), it deletes nothing.
func TestMakePrivatesEndSweepsOnlyAfterItsChecks(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	putTestFile(t, wk, "spaces/garden/_assets/a.png", "png")
	sp, _ := wk.Space("garden")
	mk := makePrivate{space: sp, from: "spaces/garden", to: "spaces/~/frank/garden"}
	end := func(user Asker) error {
		wk.PagesMu.Lock()
		defer wk.PagesMu.Unlock()
		path, unlock, err := wk.lockSpaceFile("garden")
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		return wk.endMadePrivate(user, mk, path, nil, false)
	}
	if err := end(AsUser("frank")); err == nil {
		t.Fatal("ended by frank")
	}
	endKeepsUploadsCheck(t, wk, true, "spaces/garden/_assets/a.png", "spaces/garden/beds.md")
	mk.to = "spaces/~/alice/garden"
	if err := end(AsUser("alice")); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	endKeepsUploadsCheck(t, wk, false, "spaces/garden/_assets", "spaces/garden/beds.md")
	if sp, _ := wk.Space("garden"); !sp.EndedPrivate {
		t.Errorf("not ended for good: %+v", sp)
	}
}

// An _assets or _tasks in a space's folder that is no real folder (a
// file, or a link made on the host) isn't passed over as the folder is:
// the pages after it still count, so the space isn't taken for empty.
func TestAnEndCountsThePagesPastAnAssetsThatIsNoFolder(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"_assets", taskfiles.DirName} {
		for _, kind := range []string{"file", "link"} {
			wk := opsWiki(t)
			at := filepath.Join(wk.Cfg.Data, "spaces/garden", name)
			if kind == "file" {
				putTestFile(t, wk, "spaces/garden/"+name, "not a folder")
			} else if err := os.Symlink(t.TempDir(), at); err != nil {
				t.Fatal(err)
			}
			if _, holds := wk.folderHolds("spaces/garden"); !holds {
				t.Errorf("%s as a %s: beds.md isn't counted", name, kind)
			}
		}
	}
}
