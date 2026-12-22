package spaces

import (
	"os/exec"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// endKeepsUploadsGarden: gitOpsWiki with garden's beds showing a.png, an
// upload no page shows (b.pdf), a page on disk the index may not hold
// (stray.md) and another file (notes.txt), committed.
func endKeepsUploadsGarden(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesGitOpsWiki(t)
	spacesPutTestFile(t, wk, layouttest.Space("garden", "beds.md"), "# Beds\n\n![a](/spaces/garden/_assets/a.png)\n")
	if err := spacesCommitAs(t, wk, "alice", "Save", filepath.Join(wk.Cfg.Data, layouttest.Space("garden", "beds.md"))); err != nil {
		t.Fatal(err)
	}
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "a.png"), "png")
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "b.pdf"), "pdf")
	spacesPutTestFile(t, wk, layouttest.Space("garden", "stray.md"), "# Stray\n")
	spacesPutTestFile(t, wk, layouttest.Space("garden", "notes.txt"), "notes")
	if err := spacesCommitAs(t, wk, "alice", "Save", filepath.Join(wk.Cfg.Data, layouttest.Space("garden", "notes.txt"))); err != nil {
		t.Fatal(err) // in git, so a delete loses it not (endUnkeptRefused)
	}
	return wk
}

// endKeepsUploadsCheck: each of rels is there, or (there false) isn't.
func endKeepsUploadsCheck(t *testing.T, wk *spacesTestWiki, there bool, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if spacesExists(t, wk, filepath.Join(wk.Cfg.Data, rel)) != there {
			t.Errorf("%s there: %v, want %v", rel, !there, there)
		}
	}
}

// Make private's end deletes what no page took along, its uploads too,
// only once its checks pass (planSpaceEnd): refused (frank doesn't manage
// garden), it deletes nothing. The upload is in git, as Make private
// asks (makePrivateUnkept).
func TestMakePrivatesEndSweepsOnlyAfterItsChecks(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "a.png"), "png")
	endFilesCommitted(t, wk)
	sp, _ := wk.Space("garden")
	mk := makePrivate{space: sp, from: layouttest.Space("garden"), to: layouttest.Private("frank", "garden")}
	end := func(user access.Asker) (err error) {
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			path, unlock, lockErr := wk.LockSpaceFile("garden")
			if lockErr != nil {
				t.Fatal(lockErr)
			}
			defer unlock()
			err = wk.endMadePrivate(ph, user, mk, path, nil, false)
		})
		return err
	}
	if err := end(access.AsUser("frank")); err == nil {
		t.Fatal("ended by frank")
	}
	endKeepsUploadsCheck(t, wk, true, layouttest.Uploads(layouttest.Space("garden"), "a.png"), layouttest.Space("garden", "beds.md"))
	mk.to = layouttest.Private("alice", "garden")
	if err := end(access.AsUser("alice")); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	endKeepsUploadsCheck(t, wk, false, layouttest.Uploads(layouttest.Space("garden")), layouttest.Space("garden", "beds.md"))
	if sp, _ := wk.Space("garden"); !sp.EndedPrivate {
		t.Errorf("not ended for good: %+v", sp)
	}
}

// endFilesCommitted: git turned on in wk and what is there committed, so
// Make private, whose end deletes the uploads, is done, and offered
// (makePrivateUnkept); skips the test where there is no git.
func endFilesCommitted(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	storetest.GitOn(t, wk.Store)
	if store.OpenerInUse() != nil {
		return // what it holds is in its history
	}
	repos, err := wk.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repos { // a repository there already is left as it is by GitOn
		spacesGitIn(t, wk, string(r.Key), "add", "-A")
		if spacesGitIn(t, wk, string(r.Key), "status", "--porcelain") != "" {
			spacesGitIn(t, wk, string(r.Key), "commit", "-q", "-m", "By hand")
		}
	}
}
