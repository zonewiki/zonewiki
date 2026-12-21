//go:build unix

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptSwitchRun runs zonewiki space adopt with args as a real run
// (the command's gate, which lets only --dry-run through until the
// space's file is written, passed over), atStep called at each step and
// point: its exit code, stdout and stderr.
func adoptSwitchRun(t *testing.T, getenv func(string) string, atStep func(string) error, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := adoptOptions(append(args, "--dry-run"), &out, &errs)
	if r == nil {
		t.Fatalf("%v: exit %d: %s", args, code, errs.String())
	}
	r.dryRun, r.atStep = false, atStep
	code = r.main(wiki.NewWiki(), getenv)
	return code, out.String(), errs.String()
}

// adoptSwitchWiki: adoptFrameWiki, its files older than the
// fingerprint's racy window (a file written in its last two seconds
// refuses), and the head of dev's branch.
func adoptSwitchWiki(t *testing.T) (string, func(string) string, string) {
	t.Helper()
	dir, getenv := adoptFrameWiki(t)
	head := adoptSwitchHead(t, filepath.Join(dir, "dev"), "HEAD")
	time.Sleep(2100 * time.Millisecond)
	return dir, getenv, head
}

// adoptSwitchHead: the commit rev names in the repository at dir.
func adoptSwitchHead(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", rev).Output()
	if err != nil {
		t.Fatalf("rev-parse in %s: %v", dir, err)
	}
	return strings.TrimSpace(string(out))
}

// adoptSwitchAdopted fails where dev of the wiki at dir isn't adopted as
// a run never stopped leaves it: Zonewiki's commit on head in dev, the
// folder as it was (before, its snapshot) in the archive's one entry,
// no journal or stage left.
func adoptSwitchAdopted(t *testing.T, dir, head string, before map[string]string) {
	t.Helper()
	adoptStageLeftNothing(t, dir)
	dev := filepath.Join(dir, "dev")
	if got := adoptSwitchHead(t, dev, "HEAD^"); got != head {
		t.Errorf("dev's HEAD^ is %s, want the adopted head %s", got, head)
	}
	if b, err := os.ReadFile(filepath.Join(dev, "page.md")); string(b) != "# A page\n" {
		t.Errorf("dev/page.md: %q %v", b, err)
	}
	archive := filepath.Join(dir, ".zone", "archive", "adopted")
	es, err := os.ReadDir(archive)
	if err != nil || len(es) != 1 || !strings.HasPrefix(es[0].Name(), "dev-") {
		t.Fatalf("the archive holds %v (%v), want one dev-<at>", es, err)
	}
	if fi, err := os.Stat(archive); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the archive's folder: %v %v, want 0700", fi, err)
	}
	moved := filepath.Join(archive, es[0].Name())
	after := map[string]string{}
	for p, v := range adoptStageSnapshot(t, moved) {
		after[filepath.Join(dev, strings.TrimPrefix(p, moved))] = v
	}
	delete(after, dev) // the folder itself: its entry in the archive's folder is new
	delete(before, dev)
	formatFrameSame(t, before, after)
}

// A real run without a stop: the folder goes into the archive whole, the
// staged repository into its place, journal and stage removed.
func TestAdoptSwitchAdopts(t *testing.T) {
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	code, out, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns", "--json")
	if code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	if s := adoptStageSummary(t, out); s.Result != "adopted" || !strings.HasPrefix(s.Archive, ".zone/archive/adopted/dev-") {
		t.Errorf("summary %+v", s)
	}
	adoptSwitchAdopted(t, dir, head, before)
}

// TestAdoptSwitchDirtyLeavesFolder: a file not in git refuses at the
// compare (dirty, exit 3), and the folder is left byte for byte, no
// stage or journal behind.
func TestAdoptSwitchDirtyLeavesFolder(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	formatFrameWrite(t, dir, "dev/new.md", "# Not in git\n")
	time.Sleep(2100 * time.Millisecond)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	code, _, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns")
	if code != formatExitRefused || !strings.Contains(errs, "refused: dirty:") || !strings.Contains(errs, "new.md") {
		t.Fatalf("adopt of a dirty folder: %d %s", code, errs)
	}
	formatFrameSame(t, before, adoptStageSnapshot(t, filepath.Join(dir, "dev")))
	adoptStageLeftNothing(t, dir)
}

// TestAdoptSwitchRecheckSeesChange: after the compare, before the
// settings lock, the branch moves or a file is written: the checks run
// again under the lock refuse (head; dirty), the folder is not moved,
// no stage or journal is left.
func TestAdoptSwitchRecheckSeesChange(t *testing.T) {
	cases := []struct {
		name, word string
		change     func(t *testing.T, dev string)
	}{
		{"head moved", "refused: head: the branch main moved", func(t *testing.T, dev string) {
			formatFrameWrite(t, dev, "more.md", "# More\n")
			formatFrameCommit(t, dev)
		}},
		{"file touched", "refused: dirty: the folder changed after it was compared", func(t *testing.T, dev string) {
			formatFrameWrite(t, dev, "page.md", "# A page, changed\n")
			formatFrameGit(t, dev, "add", "page.md") // the index alone: no ref moves
			time.Sleep(2100 * time.Millisecond)      // past the racy window: the fingerprint itself must see it
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv, _ := adoptSwitchWiki(t)
			dev := filepath.Join(dir, "dev")
			code, _, errs := adoptSwitchRun(t, getenv, func(step string) error {
				if step == "lock" {
					c.change(t, dev)
				}
				return nil
			}, "dev", "+alice:owns")
			if code != formatExitRefused || !strings.Contains(errs, c.word) {
				t.Fatalf("adopt: %d %s, want %q", code, errs, c.word)
			}
			if _, err := os.Stat(filepath.Join(dev, ".git", "HEAD")); err != nil {
				t.Errorf("the folder was moved: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(dir, ".zone", "archive")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("an archive is there: %v", err)
			}
			adoptStageLeftNothing(t, dir)
		})
	}
}

// TestAdoptLockNotHeldForCompare: while the compare runs another
// process's settings write doesn't wait (the settings lock is free);
// at the rechecks it is held.
func TestAdoptLockNotHeldForCompare(t *testing.T) {
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	lock := filepath.Join(dir, ".zone", "config.lock")
	seen := map[string]error{}
	code, out, errs := adoptSwitchRun(t, getenv, func(step string) error {
		if step == "fingerprint" || step == "compare" || step == "recheck" {
			unlock, err := store.LockFileNow(lock)
			if err == nil {
				unlock()
			}
			seen[step] = err
		}
		return nil
	}, "dev", "+alice:owns")
	if code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	if seen["fingerprint"] != nil || seen["compare"] != nil {
		t.Errorf("the settings lock is held for the compare: %v", seen)
	}
	if !errors.Is(seen["recheck"], store.ErrLockTaken) {
		t.Errorf("the settings lock at the rechecks: %v, want taken", seen["recheck"])
	}
	adoptSwitchAdopted(t, dir, head, before)
}

// adoptSwitchCut: a real run of dev stopped at the switch's point step
// (exit 5, the journal at switch).
func adoptSwitchCut(t *testing.T, dir string, getenv func(string) string, step string) {
	t.Helper()
	code, _, errs := adoptSwitchRun(t, getenv, func(s string) error {
		if s == step {
			return errors.New("a test stops it")
		}
		return nil
	}, "dev", "+alice:owns")
	if j, _, err := adopt.ReadJournal(dir); code != formatExitSwitch || err != nil || j.Step != adopt.JournalSwitch {
		t.Fatalf("cut at %s: %d %s, journal %+v %v", step, code, errs, j, err)
	}
}

// TestAdoptResumeRefusesOtherKey: with dev's adopt cut off in its switch
// (its folder in the archive), an adopt of another folder is refused and
// names dev; a dry run of dev is refused; a rerun of dev finishes it.
func TestAdoptResumeRefusesOtherKey(t *testing.T) {
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	formatFrameWrite(t, dir, "ops/page.md", "# Ops\n")
	formatFrameGit(t, filepath.Join(dir, "ops"), "init", "-q", "-b", "main")
	formatFrameCommit(t, filepath.Join(dir, "ops"))
	adoptSwitchCut(t, dir, getenv, "rename .zone/adopt/1/repo")
	if _, err := os.Lstat(filepath.Join(dir, "dev")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("dev is there after its rename into the archive: %v", err)
	}
	code, _, errs := adoptSwitchRun(t, getenv, nil, "ops", "+alice:owns")
	if code != formatExitRefused || !strings.Contains(errs, "an adopt of dev was cut off in its switch") {
		t.Errorf("adopt of ops beside dev's switch: %d %s", code, errs)
	}
	if code, _, errs := adoptFrameRun(getenv, "dev", "+alice:owns", "--dry-run"); code != formatExitRefused || !strings.Contains(errs, "a dry run doesn't finish") {
		t.Errorf("dry run of dev in its switch: %d %s", code, errs)
	}
	if code, out, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns"); code != 0 || !strings.Contains(out, "is finished") {
		t.Fatalf("rerun of dev: %d %s %s", code, out, errs)
	}
	adoptSwitchAdopted(t, dir, head, before)
	if _, err := os.Stat(filepath.Join(dir, "ops", ".git", "HEAD")); err != nil {
		t.Errorf("ops was touched: %v", err)
	}
}

// TestAdoptAbortRefusedInSwitch: --abort of an adopt cut off in its
// switch is refused and changes nothing; --status says switch (exit 5);
// the rerun finishes it.
func TestAdoptAbortRefusedInSwitch(t *testing.T) {
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	adoptSwitchCut(t, dir, getenv, "rename dev")
	if code, _, errs := adoptFrameRun(getenv, "--abort"); code != formatExitRefused || !strings.Contains(errs, "run zonewiki space adopt dev again") {
		t.Errorf("--abort in the switch: %d %s", code, errs)
	}
	if j, there, err := adopt.ReadJournal(dir); !there || err != nil || j.Step != adopt.JournalSwitch {
		t.Errorf("after --abort the journal: %+v %v %v", j, there, err)
	}
	if code, out, _ := adoptFrameRun(getenv, "--status", "--json"); code != formatExitSwitch || !strings.Contains(out, `"journal":"switch"`) {
		t.Errorf("--status: %d %s", code, out)
	}
	if code, out, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns"); code != 0 {
		t.Fatalf("rerun: %d %s %s", code, out, errs)
	}
	adoptSwitchAdopted(t, dir, head, before)
}

// adoptSwitchSignalEnv: where the test binary, run again by
// TestAdoptSignalInSwitchFinishes, finds the wiki it signals.
const adoptSwitchSignalEnv = "ZONE_ADOPT_SWITCH_SIGNAL_DIR"

// TestAdoptSignalInSwitchFinishes: a SIGTERM between the switch's two
// renames lets the switch finish: the run ends as an unstopped one
// does, exit 0, the folder adopted.
func TestAdoptSignalInSwitchFinishes(t *testing.T) {
	if dir := os.Getenv(adoptSwitchSignalEnv); dir != "" {
		getenv := func(k string) string {
			if k == "ZONE_DATA" {
				return dir
			}
			return ""
		}
		code, _, errs := adoptSwitchRun(t, getenv, func(s string) error {
			if s == "rename .zone/adopt/1/repo" {
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
				time.Sleep(time.Second) // the signal's cleanup is waiting now
			}
			return nil
		}, "dev", "+alice:owns")
		os.Stderr.WriteString(errs) // what the run said, the signal's words among them
		os.Exit(100 + code)
	}
	dir, _, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptSignalInSwitchFinishes$", "-test.count=1")
	cmd.Env = append(os.Environ(), adoptSwitchSignalEnv+"="+dir)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 100 || !strings.Contains(errs.String(), "finishing the switch first") {
		t.Fatalf("signalled in the switch: %v %s", err, errs.String())
	}
	adoptSwitchAdopted(t, dir, head, before)
}
