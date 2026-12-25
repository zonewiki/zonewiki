//go:build unix

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptPlaceWiki: adoptFrameWiki with main/, so that a start takes it, and
// the source's head.
func adoptPlaceWiki(t *testing.T) (dir string, getenv func(string) string, head string) {
	t.Helper()
	dir, getenv = adoptFrameWiki(t)
	adoptFrameWrite(t, dir, "main/index.md", "# Home\n")
	adoptFrameGit(t, filepath.Join(dir, "main"), "init", "-q", "-b", "main")
	adoptFrameCommitAll(t, filepath.Join(dir, "main"))
	adoptFrameWrite(t, dir, ".zone/repos", "main\tstart\t"+adoptPlaceHead(t, filepath.Join(dir, "main"), "HEAD")+"\n")
	return dir, getenv, adoptPlaceHead(t, adoptFrameSource(dir), "HEAD")
}

// adoptPlaceHead: the commit rev names in the repository at dir.
func adoptPlaceHead(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", rev).Output()
	if err != nil {
		t.Fatalf("rev-parse %s in %s: %v", rev, dir, err)
	}
	return strings.TrimSpace(string(out))
}

// adoptPlaceStopAt: atStep of a run stopped at step.
func adoptPlaceStopAt(step string) func(string) error {
	return func(s string) error {
		if s == step {
			return errors.New("a test stops it")
		}
		return nil
	}
}

// adoptPlaceDone fails where key of the wiki at dir isn't adopted whole:
// Zonewiki's commit on head in place, the line of it, the space's file (rel
// in .zone/spaces, "": none) with words, and no temp folder left.
func adoptPlaceDone(t *testing.T, dir, key, head, rel, words string) {
	t.Helper()
	at := filepath.Join(dir, key)
	if got := adoptPlaceHead(t, at, "HEAD^"); got != head {
		t.Errorf("%s's HEAD^ is %s, want the source's head %s", key, got, head)
	}
	if b, err := os.ReadFile(filepath.Join(at, "page.md")); string(b) != "# A page\n" {
		t.Errorf("%s/page.md: %q %v", key, b, err)
	}
	adoptKindsListed(t, dir, key, adoptPlaceHead(t, at, "HEAD"))
	if rel != "" && !strings.Contains(adoptKindsRead(t, dir, ".zone/spaces/"+rel), words) {
		t.Errorf("the space's file: %q, want %q in it", adoptKindsRead(t, dir, ".zone/spaces/"+rel), words)
	}
	adoptStageLeftNothing(t, dir)
}

// adoptPlaceStart: a start's taking of the wiki at dir, to its stores read.
func adoptPlaceStart(t *testing.T, dir string) *wiki.Wiki {
	t.Helper()
	wk := wiki.NewWiki()
	if err := wk.Store.TakeFolder(&store.Config{Data: dir, Caps: storage.Caps{History: true}}); err != nil {
		t.Fatal(err)
	}
	s, err := store.SettingsIn(dir)
	if err == nil {
		err = wk.Store.StartFolder(s)
	}
	if err != nil {
		t.Fatalf("the start: %v", err)
	}
	return wk
}

// adoptPlaceRunOn: a run with args on the wiki wk, stop asked at the
// store's steps too (between the line on the list and the rename).
func adoptPlaceRunOn(t *testing.T, getenv func(string) string, stop func(string) error, args ...string) (int, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, _ := adoptOptions(adoptFrameArgs(getenv, args), &out, &errs)
	if r == nil {
		t.Fatalf("%v: %s", args, errs.String())
	}
	wk := wiki.NewWiki()
	r.atStep, wk.Store.Steps = stop, func(s store.Step, _ store.Landing) error { return stop(string(s)) }
	code := r.main(wk, getenv)
	return code, errs.String()
}

// TestAdoptPutsInPlace: a real run of each kind of space: the history in
// place and listed, the space's file last, the source untouched, and a
// second run refused as taken, but a home's, which has no file and says
// that it is adopted.
func TestAdoptPutsInPlace(t *testing.T) {
	for key, c := range map[string]struct {
		file, words string
		entries     []string
		again       int
	}{
		"dev":             {"dev", "members = alice:owns", []string{"+alice:owns"}, 3},
		"~/alice/journal": {"~alice/journal", "title", nil, 3},
		"~/alice/home":    {"", "", nil, 0},
	} {
		t.Run(key, func(t *testing.T) {
			dir, getenv, head := adoptPlaceWiki(t)
			before := adoptStageSnapshot(t, adoptFrameSource(dir))
			args := append([]string{"SRC", key}, c.entries...)
			code, out, errs := adoptFrameRun(getenv, append(args, "--json")...)
			s := adoptStageSummary(t, out)
			if code != 0 || s.Result != "adopted" || s.Head != head || s.Source != adoptFrameSource(dir) || strings.Contains(out, "archive") {
				t.Fatalf("adopt: %d %s %s", code, out, errs)
			}
			adoptPlaceDone(t, dir, key, head, c.file, c.words)
			if code, _, errs := adoptFrameRun(getenv, args...); code != c.again {
				t.Errorf("the second run: %d %s, want %d", code, errs, c.again)
			}
			adoptPlaceDone(t, dir, key, head, c.file, c.words)
			adoptFrameSame(t, before, adoptStageSnapshot(t, adoptFrameSource(dir)))
		})
	}
}

// TestAdoptOrder: the line, then the rename, then the space's file, all
// under the settings lock, which the stage doesn't hold: at the list
// nothing is in place, before the rename the key is listed and its place
// empty, and before the file the repository is there.
func TestAdoptOrder(t *testing.T) {
	dir, getenv, _ := adoptPlaceWiki(t)
	type state struct{ locked, listed, placed, file bool }
	seen := map[string]state{}
	there := func(rel string) bool { _, err := os.Lstat(filepath.Join(dir, rel)); return err == nil }
	code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
		unlock, err := store.LockFileNow(filepath.Join(dir, ".zone", "config.lock"))
		if err == nil {
			unlock()
		}
		seen[step] = state{errors.Is(err, store.ErrLockTaken), strings.Contains(adoptKindsRead(t, dir, ".zone/repos"), "dev\tadopt"), there("dev"), there(".zone/spaces/dev")}
		return nil
	}, "SRC", "dev", "+alice:owns")
	if code != 0 {
		t.Fatalf("adopt: %d %s", code, errs)
	}
	for step, want := range map[string]state{
		"fetch": {}, "commit": {}, "lock": {},
		"list": {locked: true}, "list-store": {locked: true, listed: true},
		"sync-store": {locked: true, listed: true, placed: true}, "file": {locked: true, listed: true, placed: true},
	} {
		if got, ok := seen[step]; !ok || got != want {
			t.Errorf("at %s: %+v (%v), want %+v", step, got, ok, want)
		}
	}
}

// TestAdoptKilledAtEachPoint: what a kill at each point leaves (a copy of
// the wiki taken there), then the same command, or a start and the command,
// ends in the one adopted space; one killed once the space's file was
// written is refused, as it is there. Until the command has run, no user,
// an admin or the private space's own, sees a page of it, and no start
// makes a space of it; a home is its user's, done once a start has finished
// it.
func TestAdoptKilledAtEachPoint(t *testing.T) {
	for _, k := range []struct{ key, file, words, args string }{
		{"dev", "dev", "members = alice:owns", "+alice:owns"},
		{"~/alice/journal", "~alice/journal", "title", ""},
		{"~/alice/home", "", "", ""},
	} {
		t.Run(k.key, func(t *testing.T) {
			dir, getenv, head := adoptPlaceWiki(t)
			args := append([]string{adoptFrameSource(dir), k.key}, strings.Fields(k.args)...)
			copies := map[string]string{}
			code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
				copies[step] = filepath.Join(t.TempDir(), "w")
				return adoptPlaceCopy(dir, copies[step])
			}, args...)
			if code != 0 || len(copies) < 13 {
				t.Fatalf("adopt: %d %s, %d points", code, errs, len(copies))
			}
			for step, killed := range copies {
				for _, started := range []bool{false, true} {
					at := filepath.Join(t.TempDir(), "w")
					if err := adoptPlaceCopy(killed, at); err != nil {
						t.Fatal(err)
					}
					written := step == "scan-read" // the space's file is there, the temp folder not yet gone
					if started {
						adoptPlaceReaders(t, adoptPlaceStart(t, at), k.key, written)
					}
					code, _, errs := adoptFrameRun(adoptPlaceGetenv(at), args...)
					if written && (code != adoptExitRefused || !strings.Contains(errs, "taken")) || !written && code != 0 {
						t.Errorf("killed at %s, a start %v: the next run %d %s", step, started, code, errs)
						continue
					}
					adoptPlaceDone(t, at, k.key, head, k.file, k.words)
				}
			}
		})
	}
}

// adoptPlaceGetenv: the environment of a command on the wiki at dir.
func adoptPlaceGetenv(dir string) func(string) string {
	return func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
}

// adoptPlaceCopy: the wiki at dir copied to to, as it lies on the disk.
func adoptPlaceCopy(dir, to string) error {
	out, err := exec.Command("cp", "-a", dir, to).CombinedOutput()
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}

// adoptPlaceReaders fails where a user reads the space key before its file
// is written, or another than its owner alice after; a home is alice's
// throughout.
func adoptPlaceReaders(t *testing.T, wk *wiki.Wiki, key string, written bool) {
	t.Helper()
	for _, user := range []string{"alice", "bob"} {
		want := user == "alice" && (written || strings.HasSuffix(key, "/home"))
		if got := wk.Access.CanSee(access.AsUser(user), key+"/page"); got != want {
			t.Errorf("%s sees %s/page: %v, want %v (the space's file written: %v)", user, key, got, want, written)
		}
	}
}

// TestAdoptStoppedBeforeTheListChangesNothing: a stop at the lock, at the
// list or at the rename (whose line is taken off again) ends with exit 4,
// the key free, nothing at its place, no temp folder; one at the file with
// exit 5, the key held, which the second run finishes with its own entries.
func TestAdoptStoppedBeforeTheListChangesNothing(t *testing.T) {
	dir, getenv, head := adoptPlaceWiki(t)
	for _, step := range []string{"lock", "list", "list-store"} {
		code, errs := adoptPlaceRunOn(t, getenv, adoptPlaceStopAt(step), "SRC", "dev", "+alice:owns")
		if code != adoptExitStopped || !strings.Contains(errs, "nothing else in the wiki changed") {
			t.Errorf("stopped at %s: %d %s", step, code, errs)
		}
		if _, err := os.Lstat(filepath.Join(dir, "dev")); !errors.Is(err, fs.ErrNotExist) || strings.Contains(adoptKindsRead(t, dir, ".zone/repos"), "\tadopt\t") {
			t.Errorf("stopped at %s: dev is there (%v) or listed", step, err)
		}
		adoptStageLeftNothing(t, dir)
	}
	code, errs := adoptPlaceRunOn(t, getenv, adoptPlaceStopAt("file"), "SRC", "dev", "+alice:owns")
	if code != adoptExitPlacing || !strings.Contains(errs, "run the same command again") || adoptKindsRead(t, dir, ".zone/spaces/dev") != "" {
		t.Errorf("stopped at the file: %d %s", code, errs)
	}
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+bob:owns", "--dry-run"); code != 0 || adoptKindsRead(t, dir, ".zone/spaces/dev") != "" {
		t.Errorf("a dry run of the second: %d %s %s", code, out, errs)
	}
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+bob:owns"); code != 0 {
		t.Errorf("the second run: %d %s %s", code, out, errs)
	}
	adoptPlaceDone(t, dir, "dev", head, "dev", "members = bob:owns")
	if lines := adoptKindsLog(t, dir); len(lines) != 1 {
		t.Errorf("spaces.log: %+v, want one line", lines)
	}
}

// TestAdoptMeetsAFileLaidAtTheLastMoment: a file laid by hand at the
// space's file's name once the repository is in place stays as it is; the
// answer says to move it away first, and then the same command finishes.
func TestAdoptMeetsAFileLaidAtTheLastMoment(t *testing.T) {
	for key, args := range map[string][]string{"dev": {"SRC", "dev", "+alice:owns"}, "~/alice/journal": {"SRC", "~/alice/journal"}} {
		for form, text := range map[string]string{"whole": "title = Theirs\n", "empty": "", "broken": "[nonsense\n"} {
			t.Run(key+" "+form, func(t *testing.T) {
				dir, getenv, head := adoptPlaceWiki(t)
				rel := strings.TrimPrefix(key, "~/")
				if rel != key {
					rel = "~" + rel
				}
				path := filepath.Join(dir, ".zone/spaces", rel)
				code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
					if step == "file" {
						adoptFrameWrite(t, dir, ".zone/spaces/"+rel, text)
					}
					return nil
				}, args...)
				if code != adoptExitPlacing || !strings.Contains(errs, "move .zone/spaces/"+rel+" out of the wiki's folder first") || strings.Contains(errs, "Choose another") {
					t.Errorf("adopt: %d %s", code, errs)
				}
				if b, err := os.ReadFile(path); err != nil || string(b) != text {
					t.Errorf("the file laid there: %q %v", b, err)
				}
				if code, _, errs := adoptFrameRun(getenv, args...); code != adoptExitRefused || strings.Join(adoptFrameRefused(errs), " ") != "taken" {
					t.Errorf("run again with it there: %d %s", code, errs)
				}
				if err := os.Rename(path, filepath.Join(t.TempDir(), "away")); err != nil {
					t.Fatal(err)
				}
				if code, _, errs := adoptFrameRun(getenv, args...); code != 0 {
					t.Errorf("run again with it moved away: %d %s", code, errs)
				}
				adoptPlaceDone(t, dir, key, head, rel, map[bool]string{true: "members = alice:owns", false: "title"}[key == "dev"])
			})
		}
	}
}

// TestAdoptSecondRunOnlyOfItsSource: a second run finishes only what this
// source's adopt left: another source, or the same one a commit further,
// is refused as taken, both commits named, and so is one where the
// repository holds one more commit (a space adopted long ago that lost its
// file: its entries would read what was written since), told to restore the
// file. No file is written. The same for a home, which has none.
func TestAdoptSecondRunOnlyOfItsSource(t *testing.T) {
	for _, key := range []string{"dev", "~/alice/home"} {
		t.Run(key, func(t *testing.T) {
			dir, getenv, head := adoptPlaceWiki(t)
			args := []string{"SRC", key, "+alice:owns"}
			if key != "dev" {
				args = args[:2]
			}
			if key == "dev" {
				if code, errs := adoptPlaceRunOn(t, getenv, adoptPlaceStopAt("file"), args...); code != adoptExitPlacing {
					t.Fatalf("the cut: %d %s", code, errs)
				}
			} else if code, _, errs := adoptFrameRun(getenv, args...); code != 0 {
				t.Fatalf("adopt: %d %s", code, errs)
			}
			refused := func(what string, want ...string) {
				t.Helper()
				code, _, errs := adoptFrameRun(getenv, args...)
				if code != adoptExitRefused || strings.Join(adoptFrameRefused(errs), " ") != "taken" {
					t.Errorf("%s: %d %s, want taken refused alone", what, code, errs)
				}
				for _, w := range want {
					if !strings.Contains(errs, w) {
						t.Errorf("%s: %s, want %q named", what, errs, w)
					}
				}
				if adoptKindsRead(t, dir, ".zone/spaces/dev") != "" {
					t.Errorf("%s: the space's file is written", what)
				}
			}
			adoptFrameWrite(t, dir, "../dev/more.md", "# More\n")
			adoptFrameCommitAll(t, adoptFrameSource(dir))
			refused("another commit", head, adoptPlaceHead(t, adoptFrameSource(dir), "HEAD"))
			adoptFrameGit(t, adoptFrameSource(dir), "reset", "-q", "--hard", head)
			adoptFrameWrite(t, dir, key+"/since.md", "# Written since\n")
			adoptFrameCommitAll(t, filepath.Join(dir, key))
			if key == "dev" {
				refused("written in since", adoptPlaceLostFile)
			} else {
				refused("written in since", "is there already. If an earlier adopt put it there and its pages and their history are as they should be, nothing needs doing. Otherwise: it was written in since: to adopt in its place, stop Zonewiki, move its folder "+filepath.Join(dir, key)+" out of the wiki's folder, take its line out of .zone/repos, then adopt again")
			}
		})
	}
}

// adoptPlaceLostFile: how a second run's refusal ends for a made or private
// space: the backup is the way out of another case than the one before it.
const adoptPlaceLostFile = "If this is no adopt cut off but a space that lost its file, restore that file from a backup instead"

// TestAdoptSecondRunAsksTheFiles: a second run opens no file the last commit
// at the space's place doesn't hold, nor says that a home with a page or a
// tree gone is adopted: refused as taken, the file named, no space's file
// written; also one put there while the run staged. Once it is moved away the
// same command goes on.
func TestAdoptSecondRunAsksTheFiles(t *testing.T) {
	for _, key := range []string{"dev", "~/alice/journal", "~/alice/home"} {
		for name, c := range map[string]struct {
			change func(at string) error
			says   string
		}{
			"one more":     {func(at string) error { return os.WriteFile(filepath.Join(at, "secret.md"), []byte("x\n"), 0o600) }, "secret.md"},
			"page missing": {func(at string) error { return os.Rename(filepath.Join(at, "page.md"), at+"-page") }, "page.md missing"},
			"tree gone": {func(at string) error {
				id := adoptPlaceHead(t, at, "HEAD^{tree}")
				return os.Rename(filepath.Join(at, ".git", "objects", id[:2], id[2:]), at+"-tree")
			}, "last commit can't be read whole"},
		} {
			t.Run(key+" "+name, func(t *testing.T) {
				dir, getenv, head := adoptPlaceWiki(t)
				args := []string{"SRC", key}
				if key == "dev" {
					args = append(args, "+bob:owns")
				}
				if code, errs := adoptPlaceRunOn(t, getenv, adoptPlaceStopAt("file"), args...); code != adoptExitPlacing {
					t.Fatalf("the cut: %d %s", code, errs)
				}
				at := filepath.Join(dir, key)
				if err := c.change(at); err != nil {
					t.Fatal(err)
				}
				code, out, errs := adoptFrameRun(getenv, args...)
				if code != adoptExitRefused || strings.Join(adoptFrameRefused(errs), " ") != "taken" || !strings.Contains(errs, c.says) || strings.Contains(out, "is adopted") {
					t.Errorf("the second run: %d %s %s, want taken refused, %q named", code, out, errs, c.says)
				}
				if strings.Contains(errs, "from a backup") != (key != "~/alice/home") || strings.Contains(errs, "from a backup") && !strings.Contains(errs, adoptPlaceLostFile) {
					t.Errorf("%s, want the backup only for a space with a file, as the other case", errs)
				}
				if adoptKindsRead(t, dir, ".zone/spaces/dev")+adoptKindsRead(t, dir, ".zone/spaces/~alice/journal") != "" {
					t.Error("the space's file is written")
				}
				if name != "one more" {
					return
				}
				if err := os.Rename(filepath.Join(at, "secret.md"), at+"-secret"); err != nil {
					t.Fatal(err)
				}
				if key != "~/alice/home" { // which stages nothing
					code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
						if step == "lock" {
							return os.WriteFile(filepath.Join(at, "late.md"), nil, 0o600)
						}
						return nil
					}, args...)
					if code != adoptExitRefused || !strings.Contains(errs, "late.md") {
						t.Errorf("a file put there meanwhile: %d %s", code, errs)
					}
					if err := os.Remove(filepath.Join(at, "late.md")); err != nil {
						t.Fatal(err)
					}
				}
				if code, _, errs := adoptFrameRun(getenv, args...); code != 0 {
					t.Errorf("with it moved away: %d %s", code, errs)
				}
				if got := adoptPlaceHead(t, at, "HEAD^"); got != head {
					t.Errorf("%s lies on %s, want %s", key, got, head)
				}
			})
		}
	}
}

// TestAdoptRecheckUnderTheLock: what changed while the stage ran refuses
// under the settings lock (exit 3), nothing listed or in place: a space of
// the name made meanwhile, its owner removed, a folder put at its place,
// the key listed by another, or the wiki itself no longer one adopt runs in.
func TestAdoptRecheckUnderTheLock(t *testing.T) {
	for name, c := range map[string]struct{ rel, text, word string }{
		"a space made":    {".zone/spaces/dev", "members = bob:owns\n", "taken"},
		"a user removed":  {".zone/config", "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\n", "members"},
		"a folder there":  {"Dev/x.md", "x\n", "taken"},
		"listed":          {".zone/repos", "dev\twrite\t" + adoptFrameCommit + "\n", "taken"},
		"list unreadable": {".zone/repos", "dev\n", "taken"},
		"0.9.0's adopt":   {".zone/adopt.json", "{}", "format"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, getenv, _ := adoptPlaceWiki(t)
			code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
				if step == "lock" {
					adoptFrameWrite(t, dir, c.rel, c.text)
				}
				return nil
			}, "SRC", "dev", "+alice:owns")
			if code != adoptExitRefused || !slices.Contains(adoptFrameRefused(errs), c.word) {
				t.Errorf("adopt: %d %s, want %s refused", code, errs, c.word)
			}
			if _, err := os.Lstat(filepath.Join(dir, "dev")); !errors.Is(err, fs.ErrNotExist) || strings.Contains(adoptKindsRead(t, dir, ".zone/repos"), "\tadopt\t") {
				t.Errorf("dev is in place (%v) or listed by adopt", err)
			}
			_ = os.Remove(filepath.Join(dir, ".zone", "adopt.json")) // the test's own
			adoptStageLeftNothing(t, dir)
		})
	}
}

// TestAdoptDryRunLeavesACutOffAdopt: a dry run beside an adopt killed
// before its rename leaves its temp folder and line, and says that a run
// without --dry-run finishes it.
func TestAdoptDryRunLeavesACutOffAdopt(t *testing.T) {
	dir, getenv, _ := adoptPlaceWiki(t)
	killed := filepath.Join(t.TempDir(), "w")
	if code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
		if step == "list-store" {
			return adoptPlaceCopy(dir, killed)
		}
		return nil
	}, "SRC", "dev", "+alice:owns"); code != 0 {
		t.Fatalf("adopt: %d %s", code, errs)
	}
	list, stage := adoptKindsRead(t, killed, ".zone/repos"), adoptStageRepo(t, killed)
	code, _, errs := adoptFrameRun(adoptPlaceGetenv(killed), adoptFrameSource(dir), "dev", "+alice:owns", "--dry-run")
	if code != adoptExitRefused || !strings.Contains(errs, "a run without --dry-run finishes") {
		t.Errorf("the dry run: %d %s", code, errs)
	}
	if adoptKindsRead(t, killed, ".zone/repos") != list || adoptStageRepo(t, killed) != stage {
		t.Error("the dry run finished or cleared the adopt")
	}
	if err := os.Rename(filepath.Join(killed, ".zone", "tmp"), killed+"-tmp"); err != nil {
		t.Fatal(err)
	}
	code, _, errs = adoptFrameRun(adoptPlaceGetenv(killed), adoptFrameSource(dir), "dev", "+alice:owns")
	if code != adoptExitRefused || !strings.Contains(errs, "its folder isn't there") || strings.Contains(errs, "--dry-run") {
		t.Errorf("a real run with nothing left to finish: %d %s", code, errs)
	}
}

// TestAdoptBesideARunningOneLeavesItsStage: a second adopt while the first
// is staging is refused and leaves the first one's temp folder, which only
// adopt's lock says is no cut-off one's (FinishAdopts comes after it).
func TestAdoptBesideARunningOneLeavesItsStage(t *testing.T) {
	dir, getenv, head := adoptPlaceWiki(t)
	code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
		if step != "checkout" {
			return nil
		}
		stage := adoptStageRepo(t, dir)
		if code, _, errs := adoptFrameRun(getenv, "SRC", "ops", "+alice:owns"); code != adoptExitRefused || strings.Join(adoptFrameRefused(errs), " ") != "running" {
			t.Errorf("the second beside it: %d %s", code, errs)
		}
		if _, err := os.Lstat(filepath.Join(stage, ".git")); err != nil {
			t.Errorf("the first one's stage: %v", err)
		}
		return nil
	}, "SRC", "dev", "+alice:owns")
	if code != 0 {
		t.Fatalf("the first: %d %s", code, errs)
	}
	adoptPlaceDone(t, dir, "dev", head, "dev", "members = alice:owns")
}

// TestAdoptCutSpaceGoneMeanwhile: where the folder and line a second run
// was to finish go while it stages, it is refused under the lock and puts
// nothing in place: its own stage has no commit of Zonewiki's.
func TestAdoptCutSpaceGoneMeanwhile(t *testing.T) {
	dir, getenv, _ := adoptPlaceWiki(t)
	if code, errs := adoptPlaceRunOn(t, getenv, adoptPlaceStopAt("file"), "SRC", "dev", "+alice:owns"); code != adoptExitPlacing {
		t.Fatalf("the cut: %d %s", code, errs)
	}
	code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
		if step == "lock" {
			adoptFrameWrite(t, dir, ".zone/repos", "")
			return os.Rename(filepath.Join(dir, "dev"), dir+"-away")
		}
		return nil
	}, "SRC", "dev", "+alice:owns")
	if code != adoptExitRefused || !strings.Contains(errs, "changed while the adopt ran") {
		t.Errorf("the second run: %d %s", code, errs)
	}
	if _, err := os.Lstat(filepath.Join(dir, "dev")); !errors.Is(err, fs.ErrNotExist) || adoptKindsRead(t, dir, ".zone/repos")+adoptKindsRead(t, dir, ".zone/spaces/dev") != "" {
		t.Errorf("dev is there (%v), listed, or has its file", err)
	}
	adoptStageLeftNothing(t, dir)
}

// TestAdoptStoppedWithTheListUnreadable: a stop as the space is put in
// place, the list unreadable then, isn't said to have changed nothing: the
// key may be on it (exit 5).
func TestAdoptStoppedWithTheListUnreadable(t *testing.T) {
	dir, getenv, _ := adoptPlaceWiki(t)
	code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
		if step == "list-store" {
			adoptFrameWrite(t, dir, ".zone/repos", "dev\n")
			return errors.New("a test stops it")
		}
		return nil
	}, "SRC", "dev", "+alice:owns")
	if code != adoptExitPlacing || strings.Contains(errs, "nothing else in the wiki changed") {
		t.Errorf("adopt: %d %s, want exit %d", code, errs, adoptExitPlacing)
	}
}

// adoptPlaceSignalEnv: the wiki and the step TestAdoptSignalAtTheLock's
// second run of the test binary signals itself in.
const adoptPlaceSignalEnv = "ZONE_ADOPT_PLACE_SIGNAL"

// TestAdoptSignalAtTheLock: a SIGTERM before the watch ends is a stop
// (exit 4, the temp folder removed); one after it, the key listed, ends the
// run as a kill does, and never with the temp folder's cleanup, so the next
// run finishes it.
func TestAdoptSignalAtTheLock(t *testing.T) {
	if v := os.Getenv(adoptPlaceSignalEnv); v != "" {
		dir, at, _ := strings.Cut(v, "|")
		code, _ := adoptPlaceRunOn(t, adoptPlaceGetenv(dir), func(step string) error {
			if step == at {
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
				time.Sleep(10 * time.Second)
			}
			return nil
		}, "SRC", "dev", "+alice:owns")
		os.Exit(100 + code) // not reached where the signal ends the run
	}
	for _, c := range []struct {
		step string
		exit int // -1: killed
	}{{"lock", adoptExitStopped}, {"list-store", -1}, {"file", -1}} {
		t.Run(c.step, func(t *testing.T) {
			dir, getenv, head := adoptPlaceWiki(t)
			cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptSignalAtTheLock$", "-test.count=1")
			cmd.Env = append(os.Environ(), adoptPlaceSignalEnv+"="+dir+"|"+c.step)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != c.exit {
				t.Fatalf("signalled: %v %s", err, out)
			}
			if c.exit == adoptExitStopped {
				adoptStageLeftNothing(t, dir)
			}
			if code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns"); code != 0 {
				t.Fatalf("the next run: %d %s", code, errs)
			}
			adoptPlaceDone(t, dir, "dev", head, "dev", "members = alice:owns")
		})
	}
}
