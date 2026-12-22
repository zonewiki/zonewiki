package spaces

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// takeBackWiki: spaceMoveWiki with dev made private by alice: the made
// file dev ended = private, its repo the first commit .zone/repos names
// for ~/alice/dev.
func takeBackWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spaceMoveWiki(t)
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	return wk
}

// takeBackFile: what dev's made file says now.
func takeBackFile(t *testing.T, wk *spacesTestWiki) people.Space {
	t.Helper()
	return people.ReadSpace(wk.StatePath(people.SpaceFilesDir, "dev"), "dev")
}

// takeBackRefused: err is the refusal of a taken name, and nothing moved:
// alice's private dev still has its folder and file, no folder at dev.
func takeBackRefused(t *testing.T, wk *spacesTestWiki, err error) {
	t.Helper()
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedExists {
		t.Fatalf("Share… of dev: %v, want refused as taken", err)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "~", "alice", "dev", ".git")); err != nil {
		t.Errorf("alice's private dev's repository: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, "dev")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder at dev: %v", err)
	}
	if !takeBackFile(t, wk).EndedPrivate {
		t.Error("dev's file no longer says ended = private")
	}
}

// takeBackSha: the first commit .zone/repos names for key.
func takeBackSha(t *testing.T, wk *spacesTestWiki, key string) string {
	t.Helper()
	sha, _, err := wk.RepoFirstCommit(storage.StoreKey(key))
	if err != nil || sha == "" {
		t.Fatalf("%s's first commit: %q, %v", key, sha, err)
	}
	return sha
}

// Make private keeps the repository's first commit in the ended file;
// Share… by alice, its sole owner, of the same repository takes the name
// back: the folder renamed back, the file written anew and restored,
// and a second Make private and Share… go as the first (the old ended
// record blocks nothing).
func TestTakeBackBySoleOwnerOfTheSameRepository(t *testing.T) {
	wk := takeBackWiki(t)
	sha := takeBackSha(t, wk, "~/alice/dev")
	if sp := takeBackFile(t, wk); sp.Repo != sha {
		t.Fatalf("dev's ended file keeps repo %q, want %q", sp.Repo, sha)
	}
	for round := range 2 {
		was := strings.Count(spaceMoveGit(t, wk, "~/alice/dev", "log", "--format=%s"), "\n") + 1
		if err := spaceMoveShare(t, wk, "dev"); err != nil {
			t.Fatalf("round %d: the take-back: %v", round, err)
		}
		spaceMoveAt(t, wk, "~/alice/dev", "dev", was)
		sp := takeBackFile(t, wk)
		if sp.Broken != "" || sp.Ended || sp.EndedPrivate || sp.Repo != "" || len(sp.Entries) != 1 || sp.Entries[0] != (people.SpaceEntry{Who: "alice", Role: people.SpaceOwns}) {
			t.Fatalf("round %d: dev's file after the take-back: %+v", round, sp)
		}
		if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "dev")); err != nil || strings.Contains(string(text), people.SpaceRepoKey) {
			t.Errorf("round %d: dev's file keeps the repository's line: %q, %v", round, text, err)
		}
		if log, err := os.ReadFile(wk.StatePath("spaces.log")); err != nil || !strings.Contains(lastLine(string(log)), `"restored":true`) {
			t.Errorf("round %d: the take-back's line: %q, %v", round, lastLine(string(log)), err)
		}
		if _, ok := wk.Space("dev"); !ok || !wk.Sees(access.SpacePlace("dev"), access.AsUser("alice")) {
			t.Errorf("round %d: alice doesn't see dev after the take-back", round)
		}
		if err := spaceMoveMakePrivate(t, wk); err != nil {
			t.Fatalf("round %d: Make private again: %v", round, err)
		}
		if got := takeBackFile(t, wk).Repo; got != sha {
			t.Errorf("round %d: repo after Make private again: %q, want %q", round, got, sha)
		}
	}
}

// lastLine: s's last line that isn't empty.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// A co-owner named in the ended file (by hand: Make private writes its
// one owner) makes alice no sole owner: refused, nothing moved.
func TestTakeBackRefusedForACoOwner(t *testing.T) {
	wk := takeBackWiki(t)
	sha := takeBackSha(t, wk, "~/alice/dev")
	spaceMoveGuardFile(t, wk, "dev", "title = Dev\nmembers = alice:owns, bob:owns\nended = private\nrepo = "+sha+"\n")
	takeBackRefused(t, wk, spaceMoveShare(t, wk, "dev"))
}

// bob's own private dev, though the ended file names his repository's
// first commit, is no take-back of alice's space: refused.
func TestTakeBackRefusedForAnotherUser(t *testing.T) {
	wk := takeBackWiki(t)
	bob := access.AsUser("bob")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, bob, "dev", "Bob's dev"); err != nil {
			t.Fatal(err)
		}
	})
	text := "# Bob\n"
	if _, err := wk.Land(store.Landing{User: "bob", Message: "Write", Writes: []storage.Write{{Rel: "~/bob/dev/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	spaceMoveGuardFile(t, wk, "dev", "title = Dev\nmembers = alice:owns\nended = private\nrepo = "+takeBackSha(t, wk, "~/bob/dev")+"\n")
	bob.Under = wk.LatestSettings()
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.SharePrivateOp(ph, bob, "dev", "", "", nil, "")
	})
	takeBackRefused(t, wk, err)
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "~", "bob", "dev", ".git")); err != nil {
		t.Errorf("bob's private dev's repository: %v", err)
	}
}

// After Remove, alice's private dev made anew on a fresh repository (the
// old folder moved away) has the name but not the repository: refused.
func TestTakeBackRefusedForAnotherRepositoryOfTheName(t *testing.T) {
	wk := takeBackWiki(t)
	old := takeBackSha(t, wk, "~/alice/dev")
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.RemovePrivateSpaceOp(ph, alice, "dev", removeYes(ph, wk, alice, "dev")); err != nil {
			t.Fatal(err)
		}
	})
	if err := os.Rename(filepath.Join(wk.Cfg.Data, "~", "alice", "dev"), filepath.Join(t.TempDir(), "dev")); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(wk.Cfg.Data, people.StateDirName, store.ReposListName)
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if !strings.HasPrefix(line, "~/alice/dev\t") {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(list, []byte(strings.Join(kept, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "dev", "Dev again"); err != nil {
			t.Fatal(err)
		}
	})
	text := "# Again\n"
	if _, err := wk.Land(store.Landing{User: "alice", Message: "Write again", Writes: []storage.Write{{Rel: "~/alice/dev/again.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if fresh := takeBackSha(t, wk, "~/alice/dev"); fresh == old {
		t.Fatalf("the new private dev has the old repository's first commit %s", old)
	}
	takeBackRefused(t, wk, spaceMoveShare(t, wk, "dev"))
}

// Each read the take-back rests on, failing, refuses it (never read as
// allowed): the ended file unreadable, or one without repo (B3's), the
// list of repositories unreadable, the private space's line missing from
// it, and its line outliving its folder or .git, gone, put behind a link
// or not to be looked at. Judged by shareTakesBack itself, as the Share… and its recheck
// under the locks both ask it.
func TestTakeBackRefusedWhenAReadFails(t *testing.T) {
	alice := access.AsUser("alice")
	cases := map[string]func(t *testing.T, wk *spacesTestWiki){
		"ended file unreadable": func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Chmod(wk.StatePath(people.SpaceFilesDir, "dev"), 0); err != nil {
				t.Fatal(err)
			}
			if _, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "dev")); err == nil {
				t.Skip("a file of mode 0 is read here (root)")
			}
		},
		"ended file broken": func(t *testing.T, wk *spacesTestWiki) {
			spaceMoveGuardFile(t, wk, "dev", "members = alice:owns\nended = private\nrepo = "+takeBackSha(t, wk, "~/alice/dev")+"\nwhat = else\n")
		},
		"ended file without repo": func(t *testing.T, wk *spacesTestWiki) {
			spaceMoveGuardFile(t, wk, "dev", "title = Dev\nmembers = alice:owns\nended = private\n")
		},
		"ended file without repo, the line without a first commit": func(t *testing.T, wk *spacesTestWiki) {
			spaceMoveGuardFile(t, wk, "dev", "title = Dev\nmembers = alice:owns\nended = private\n")
			list := filepath.Join(wk.Cfg.Data, people.StateDirName, store.ReposListName)
			b, err := os.ReadFile(list)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.SplitAfter(string(b), "\n")
			for i, line := range lines {
				if f := strings.Split(line, "\t"); f[0] == "~/alice/dev" && len(f) == 3 {
					lines[i] = f[0] + "\t" + f[1] + "\t\n"
				}
			}
			if err := os.WriteFile(list, []byte(strings.Join(lines, "")), 0o600); err != nil {
				t.Fatal(err)
			}
			if sha, _, err := wk.RepoFirstCommit("~/alice/dev"); sha != "" || err != nil {
				t.Fatalf("the line keeps %q, %v", sha, err)
			}
		},
		"repositories list unreadable": func(t *testing.T, wk *spacesTestWiki) {
			list := filepath.Join(wk.Cfg.Data, people.StateDirName, store.ReposListName)
			b, err := os.ReadFile(list)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(list, append(b, "not a line\n"...), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"private space's folder gone, its line kept": func(t *testing.T, wk *spacesTestWiki) {
			takeBackMoved(t, filepath.Join(wk.Cfg.Data, "~", "alice", "dev"))
		},
		"private space's folder a link": func(t *testing.T, wk *spacesTestWiki) {
			dir := filepath.Join(wk.Cfg.Data, "~", "alice", "dev")
			takeBackLinked(t, takeBackMoved(t, dir), dir)
		},
		"its user's folder a link": func(t *testing.T, wk *spacesTestWiki) {
			dir := filepath.Join(wk.Cfg.Data, "~", "alice")
			takeBackLinked(t, takeBackMoved(t, dir), dir)
		},
		"private space's .git gone": func(t *testing.T, wk *spacesTestWiki) {
			takeBackMoved(t, filepath.Join(wk.Cfg.Data, "~", "alice", "dev", ".git"))
		},
		"private space's folder can't be looked in": func(t *testing.T, wk *spacesTestWiki) {
			dir := filepath.Join(wk.Cfg.Data, "~", "alice", "dev")
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				t.Skip("a folder of mode 0 is looked in here (root)")
			}
		},
		"private space's line missing": func(t *testing.T, wk *spacesTestWiki) {
			list := filepath.Join(wk.Cfg.Data, people.StateDirName, store.ReposListName)
			b, err := os.ReadFile(list)
			if err != nil {
				t.Fatal(err)
			}
			text := strings.ReplaceAll(string(b), "~/alice/dev\t", "~/alice/gone\t")
			if err := os.WriteFile(list, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, fail := range cases {
		t.Run(name, func(t *testing.T) {
			wk := takeBackWiki(t)
			if err := wk.Spaces.shareTakesBack(alice, "~/alice/dev", "dev"); err != nil {
				t.Fatalf("before the failure: %v", err)
			}
			fail(t, wk)
			if r, ok := refusal.RefusalOf(wk.Spaces.shareTakesBack(alice, "~/alice/dev", "dev")); !ok || r.Kind != refusal.RefusedExists {
				t.Errorf("take-back after %s: %v, want refused as taken", name, r)
			}
		})
	}
}

// Nothing of the private space shows to bob, who wasn't asked in: not
// while the Share…'s question waits, nor after the take-back that names
// alice alone.
func TestTakeBackShowsNothingToWhoIsNotIn(t *testing.T) {
	wk := takeBackWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	unseen := func(when string) {
		t.Helper()
		for _, slug := range []string{"dev/plan", "~/alice/dev/plan"} {
			if wk.Sees(wk.PlaceOf(slug), bob) {
				t.Errorf("%s: bob sees %s", when, slug)
			}
		}
		if wk.Sees(access.SpacePlace("dev"), bob) {
			t.Errorf("%s: bob sees the space dev", when)
		}
	}
	alice.Under = wk.LatestSettings()
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err := wk.SharePrivateOp(ph, alice, "dev", "", "", nil, "")
		if !errors.As(err, &ask) {
			t.Fatalf("the question: %v", err)
		}
	})
	unseen("with the question open")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.SharePrivateOp(ph, alice, "dev", "", "", nil, ask.Digest()); err != nil {
			t.Fatalf("the take-back: %v", err)
		}
	})
	unseen("after the take-back")
	if !wk.Sees(wk.PlaceOf("dev/plan"), alice) {
		t.Error("alice doesn't see dev/plan after the take-back")
	}
}

// The take-back is judged again under the move's locks: an ended file
// whose repo changed after the question (past the wiki) refuses it
// there, before its intent, nothing moved.
func TestTakeBackRecheckedUnderTheLocks(t *testing.T) {
	wk := takeBackWiki(t)
	other := takeBackSha(t, wk, "~/alice/notes")
	spaceMoveGuardMeanwhile(t, wk, "~/alice/dev", func() {
		spaceMoveGuardFile(t, wk, "dev", "title = Dev\nmembers = alice:owns\nended = private\nrepo = "+other+"\n")
	})
	ask := spaceMoveGuardAsk(t, wk, "dev")
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) { _, err = wk.SharePrivateOp(ph, alice, "dev", "", "", nil, ask.Digest()) })
	takeBackRefused(t, wk, err)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents left open: %v, %v", open, err)
	}
}

// takeBackTaken: err is the refusal of a taken name.
func takeBackTaken(err error) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == refusal.RefusedExists
}

// takeBackMoved: what is at p moved out of the wiki; where it is now.
func takeBackMoved(t *testing.T, p string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(p, to); err != nil {
		t.Fatal(err)
	}
	return to
}

// takeBackLinked: a link to to put at p.
func takeBackLinked(t *testing.T, to, p string) {
	t.Helper()
	if err := os.Symlink(to, p); err != nil {
		t.Fatal(err)
	}
}

// ~/alice/dev's folder moved away by hand, its line on .zone/repos kept:
// Share… is refused as taken; so is one whose folder becomes a link after
// the question, by the recheck under the locks. dev stays ended.
func TestTakeBackRefusedWithoutItsFolder(t *testing.T) {
	ended := func(t *testing.T, wk *spacesTestWiki, err error) {
		t.Helper()
		if !takeBackTaken(err) {
			t.Errorf("Share… of dev: %v, want refused as taken", err)
		}
		if !takeBackFile(t, wk).EndedPrivate {
			t.Error("dev's file no longer says ended = private")
		}
	}
	t.Run("before a start", func(t *testing.T) {
		wk := takeBackWiki(t)
		takeBackMoved(t, filepath.Join(wk.Cfg.Data, "~", "alice", "dev"))
		if _, err := wk.StartStores(wk.Settings()); err != nil {
			t.Fatal(err)
		}
		ended(t, wk, spaceMoveShare(t, wk, "dev"))
	})
	t.Run("after the question", func(t *testing.T) {
		wk := takeBackWiki(t)
		spaceMoveGuardMeanwhile(t, wk, "~/alice/dev", func() { // a link: the pending page's commit still works
			dir := filepath.Join(wk.Cfg.Data, "~", "alice", "dev")
			takeBackLinked(t, takeBackMoved(t, dir), dir)
		})
		ended(t, wk, spaceMoveShare(t, wk, "dev"))
		if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
			t.Errorf("intents left open: %v, %v", open, err)
		}
	})
}

// A take-back with bob on the list, the ended file with a line of
// alice's own, stopped after each of its steps, is finished by a start:
// the file as Share… writes one, one line restored in the log, and
// Manage…'s changes tell bob who was added.
func TestTakeBackStoppedIsFinishedByAStart(t *testing.T) {
	stop := errors.New("stopped by the test")
	atStep := func(step store.Step) func(t *testing.T, wk *spacesTestWiki) func() {
		return func(t *testing.T, wk *spacesTestWiki) func() {
			wk.Content.Steps = func(at store.Step, _ store.Landing) error {
				if at == step {
					return stop
				}
				return nil
			}
			return func() { wk.Content.Steps = nil }
		}
	}
	atStage := func(stage string) func(t *testing.T, wk *spacesTestWiki) func() {
		return func(t *testing.T, _ *spacesTestWiki) func() {
			spacesSet(t, &spaceMoving, func(at string) error {
				if at == stage {
					return stop
				}
				return nil
			})
			return func() { spaceMoving = nil }
		}
	}
	for name, stopped := range map[string]func(t *testing.T, wk *spacesTestWiki) (again func()){
		"folder renamed": atStep("space-folder"),
		"list carried":   atStep("space-list"),
		"made file written": func(t *testing.T, wk *spacesTestWiki) func() { // the private file can't be taken away
			dir := wk.StatePath(people.SpaceFilesDir, "~alice")
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			again := func() { os.Chmod(dir, 0o700) }
			t.Cleanup(again)
			if f, err := os.Create(filepath.Join(dir, "x")); err == nil {
				f.Close()
				t.Skip("a folder of mode 0500 is written in here (root)")
			}
			return again
		},
		store.SpaceStageFiles:   atStage(store.SpaceStageFiles),
		store.SpaceStageRenamed: atStage(store.SpaceStageRenamed),
		store.SpaceStageOwn:     atStage(store.SpaceStageOwn),
	} {
		t.Run(name, func(t *testing.T) {
			wk := takeBackWiki(t)
			text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "dev"))
			if err != nil {
				t.Fatal(err)
			}
			spaceMoveGuardFile(t, wk, "dev", "# mine\n"+string(text))
			was := strings.Count(spaceMoveGit(t, wk, "~/alice/dev", "log", "--format=%s"), "\n") + 1
			again := stopped(t, wk)
			if err := spaceMoveShareWith(t, wk, "dev", []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}); err == nil {
				t.Fatal("the take-back wasn't stopped")
			}
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 {
				t.Fatalf("after the stop: %+v, %v", open, err)
			}
			again()
			wk.WithPagesLocked(wk.FinishSpaceMove)
			spaceMoveAt(t, wk, "~/alice/dev", "dev", was)
			sp := takeBackFile(t, wk)
			if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "dev")); err != nil || sp.Broken != "" || sp.Ended || len(sp.Entries) != 2 || strings.Contains(string(text), "mine") {
				t.Errorf("dev's file: %q, %v", text, err)
			}
			if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, "~alice", "dev")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("alice's private file: %v", err)
			}
			if log, err := os.ReadFile(wk.StatePath(people.SpacesLogName)); err != nil || strings.Count(string(log), `"restored":true`) != 1 {
				t.Errorf("the log: %s, %v", log, err)
			}
			bob := access.AsUser("bob")
			bob.Under = wk.LatestSettings()
			if ch := wk.SpaceChanges(bob, "dev"); len(ch) != 1 || ch[0].By != "alice" || !slices.Equal(ch[0].Added, []string{"bob:reads"}) {
				t.Errorf("dev's changes, asked by bob: %+v, want alice adding bob:reads", ch)
			}
		})
	}
}

// Remove hides alice's private dev, its folder kept: no Share… of it;
// made again on that folder it is the same repository, and taken back.
func TestTakeBackAfterRemoveAndMakeAgain(t *testing.T) {
	wk := takeBackWiki(t)
	alice := access.AsUser("alice")
	was := strings.Count(spaceMoveGit(t, wk, "~/alice/dev", "log", "--format=%s"), "\n") + 1
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.RemovePrivateSpaceOp(ph, alice, "dev", removeYes(ph, wk, alice, "dev")); err != nil {
			t.Fatal(err)
		}
	})
	if err := spaceMoveShare(t, wk, "dev"); !errors.Is(err, refusal.ErrNotFound) {
		t.Errorf("Share… of the removed dev: %v", err)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "dev", "Again"); err != nil {
			t.Fatal(err)
		}
	})
	if err := spaceMoveShare(t, wk, "dev"); err != nil {
		t.Fatalf("the take-back after making it again: %v", err)
	}
	spaceMoveAt(t, wk, "~/alice/dev", "dev", was)
	if sp := takeBackFile(t, wk); sp.Broken != "" || sp.Ended || sp.Title != "Again" {
		t.Errorf("dev's file: %+v", sp)
	}
	if _, _, err := wk.PageStore().Read(context.Background(), "dev/plan"); err != nil {
		t.Errorf("dev/plan: %v", err)
	}
}

// A made space whose folder has no repository and no line on .zone/repos
// (put there by hand in a wiki without git) is made private, with a page
// in it or none, its ended file without repo: Share… of it is refused.
func TestMakePrivateOfAFolderWithNoRepository(t *testing.T) {
	for name, page := range map[string]bool{"empty": false, "with a page": true} {
		t.Run(name, func(t *testing.T) {
			wk := spaceMoveWiki(t)
			spaceFileAlone(t, wk, "ops", "title = Ops\nmembers = alice:owns\n")
			if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "ops"), 0o755); err != nil {
				t.Fatal(err)
			}
			if page {
				if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "ops", "p.md"), []byte("# P\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			wk.Cfg.Caps.History = false
			wk.TakeSpacesNow()
			if _, err := wk.StartStores(wk.Settings()); err != nil {
				t.Fatal(err)
			}
			alice := access.AsUser("alice")
			alice.Under = wk.LatestSettings()
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if err := wk.MakePrivateOp(ph, alice, "ops", wk.MakePrivateYes(alice, "ops")); err != nil {
					t.Errorf("Make private: %v", err)
				}
			})
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
				t.Errorf("intents left open: %v, %v", open, err)
			}
			if sp := people.ReadSpace(wk.StatePath(people.SpaceFilesDir, "ops"), "ops"); !sp.EndedPrivate || sp.Repo != "" {
				t.Errorf("ops's file: %+v", sp)
			}
			if fi, err := os.Lstat(filepath.Join(wk.Cfg.Data, "~", "alice", "ops")); err != nil || !fi.IsDir() {
				t.Errorf("alice's private ops's folder: %v", err)
			}
			if err := spaceMoveShare(t, wk, "ops"); !takeBackTaken(err) {
				t.Errorf("Share… of ops: %v, want refused as taken", err)
			}
		})
	}
}

// takeBackBreakList: .zone/repos made one that can't be read; mend puts
// it back.
func takeBackBreakList(t *testing.T, wk *spacesTestWiki) (mend func()) {
	t.Helper()
	list := filepath.Join(wk.Cfg.Data, people.StateDirName, store.ReposListName)
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		if err := os.WriteFile(list, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(append(slices.Clone(b), "not a line\n"...))
	return func() { write(b) }
}

// Make private with .zone/repos unreadable once its locks are taken
// stops before its intent, nothing renamed or written.
func TestMakePrivateStopsBeforeItsIntentWhereTheListCantBeRead(t *testing.T) {
	wk := spaceMoveWiki(t)
	spaceMoveGuardMeanwhile(t, wk, "dev", func() { takeBackBreakList(t, wk) })
	if err := spaceMoveMakePrivate(t, wk); err == nil || !strings.Contains(err.Error(), store.ReposListName) {
		t.Errorf("Make private: %v, want the list named", err)
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents left open: %v, %v", open, err)
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, "dev", ".git")); err != nil {
		t.Errorf("dev's repository: %v", err)
	}
	if takeBackFile(t, wk).Ended {
		t.Error("dev is ended")
	}
}

// Make private stopped once its line is at the new key: a start that
// can't read the list keeps the intent and writes no ended file; one
// that can finds the first commit there and finishes it.
func TestMakePrivateFinishedByAStartKeepsTheFirstCommit(t *testing.T) {
	wk := spaceMoveWiki(t)
	sha := takeBackSha(t, wk, "dev")
	stop := errors.New("stopped by the test")
	wk.Content.Steps = func(at store.Step, _ store.Landing) error {
		if at == "space-list" {
			return stop
		}
		return nil
	}
	if err := spaceMoveMakePrivate(t, wk); !errors.Is(err, stop) {
		t.Fatalf("Make private: %v", err)
	}
	wk.Content.Steps = nil
	mend := takeBackBreakList(t, wk)
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || takeBackFile(t, wk).Ended {
		t.Fatalf("a start with the list unreadable: %+v, %v; dev's file %+v", open, err, takeBackFile(t, wk))
	}
	mend()
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents left open: %v, %v", open, err)
	}
	if sp := takeBackFile(t, wk); !sp.EndedPrivate || sp.Repo != sha {
		t.Errorf("dev's ended file: %+v, want repo %s", sp, sha)
	}
}

// Share… that takes a name back asks under its locks whether its yes still
// holds, as any Share… does: where it doesn't, nothing moves.
func TestTakeBackAsksItsQuestionAgainUnderTheLocks(t *testing.T) {
	wk := takeBackWiki(t)
	asked, changed := 0, errors.New("asked anew")
	sp := people.Space{Name: "dev", Title: "Dev", Entries: []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}}
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.shareSpaceStore(ph, access.AsUser("alice"), "dev", "~/alice/dev", "dev", sp, carriedTasks{}, func() error { asked++; return changed })
	})
	if !errors.Is(err, changed) || asked != 1 {
		t.Fatalf("asked again %d times: %v; want once, and its answer", asked, err)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "~", "alice", "dev", ".git")); err != nil || !takeBackFile(t, wk).EndedPrivate {
		t.Errorf("moved all the same: %v", err)
	}
}
