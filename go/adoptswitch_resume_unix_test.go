//go:build unix

package main

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptResumeStillCut fails where dev's adopt in the wiki at dir is no
// longer cut off in its switch as adoptSwitchCut left it at the point
// step: the journal at switch, the staged repository there, dev there
// where the point comes before dev's rename.
func adoptResumeStillCut(t *testing.T, dir, step string) {
	t.Helper()
	if j, there, err := adopt.ReadJournal(dir); !there || err != nil || j.Step != adopt.JournalSwitch {
		t.Errorf("the journal: %+v %v %v, want it at switch", j, there, err)
	}
	if _, err := os.Stat(filepath.Join(adopt.StageDir(dir, 1), "repo", ".git")); err != nil {
		t.Errorf("the staged repository: %v", err)
	}
	_, err := os.Lstat(filepath.Join(dir, "dev"))
	if step == "rename dev" && err != nil || step != "rename dev" && !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dev after the cut at %s: %v", step, err)
	}
}

// TestAdoptResumeRechecksRegistry: alice, whom the space's entries name,
// is removed from the wiki between the cut and the rerun: the rerun is
// refused under its settings lock (members), the adopt stays cut off in
// its switch and says so; with alice back the rerun finishes it.
func TestAdoptResumeRechecksRegistry(t *testing.T) {
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	const step = "rename .zone/adopt/1/repo"
	adoptSwitchCut(t, dir, getenv, step)
	config := filepath.Join(dir, ".zone", "config")
	saved, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	_, bob, _ := strings.Cut(string(saved), "[user bob]")
	if err := os.WriteFile(config, []byte("[user bob]"+bob), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns")
	if code != formatExitRefused || !strings.Contains(errs, "refused: members:") || !strings.Contains(errs, "stays cut off in its switch") {
		t.Fatalf("rerun without alice: %d %s", code, errs)
	}
	adoptResumeStillCut(t, dir, step)
	if err := os.WriteFile(config, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns"); code != 0 {
		t.Fatalf("rerun with alice back: %d %s %s", code, out, errs)
	}
	adoptSwitchAdopted(t, dir, head, before)
}

// TestAdoptResumeTakesJournalWords: a rerun of an adopt cut off in its
// switch with other entries or another title is refused, both named, and
// changes nothing; one with none takes the journal's and finishes it.
func TestAdoptResumeTakesJournalWords(t *testing.T) {
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	const step = "rename dev"
	adoptSwitchCut(t, dir, getenv, step)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"dev", "+bob:owns"}, "refused: members: the adopt of dev was cut off in its switch with the entries +alice:owns, not +bob:owns"},
		{[]string{"dev", "+alice:owns", "--title", "Other"}, `refused: name: the adopt of dev was cut off in its switch with the title "", not "Other"`},
	} {
		if code, _, errs := adoptSwitchRun(t, getenv, nil, c.args...); code != formatExitRefused || !strings.Contains(errs, c.want) {
			t.Errorf("rerun %v: %d %s, want %q", c.args, code, errs, c.want)
		}
		adoptResumeStillCut(t, dir, step)
	}
	if code, out, errs := adoptSwitchRun(t, getenv, nil, "dev"); code != 0 {
		t.Fatalf("rerun without entries: %d %s %s", code, out, errs)
	}
	adoptSwitchAdopted(t, dir, head, before)
}

// TestAdoptSwitchRacyRefusedFirst: a file of the folder written just
// before the first fingerprint, with its committed bytes (which the
// compare would pass), refuses there: dirty, naming it, the compare and
// the rechecks never reached, nothing left.
func TestAdoptSwitchRacyRefusedFirst(t *testing.T) {
	dir, getenv, _ := adoptSwitchWiki(t)
	var steps []string
	code, _, errs := adoptSwitchRun(t, getenv, func(s string) error {
		if s == "fingerprint" {
			formatFrameWrite(t, dir, "dev/page.md", "# A page\n")
		}
		steps = append(steps, s)
		return nil
	}, "dev", "+alice:owns")
	if code != formatExitRefused || !strings.Contains(errs, "refused: dirty:") || !strings.Contains(errs, "page.md") {
		t.Fatalf("adopt with a racy file: %d %s", code, errs)
	}
	if slices.Contains(steps, "compare") || slices.Contains(steps, "recheck") {
		t.Errorf("the steps reached: %v, want none past the fingerprint", steps)
	}
	adoptStageLeftNothing(t, dir)
}

// TestAdoptSwitchArchiveTakenRefused: the archive's entry of this adopt
// made after the compare refuses at the rechecks (taken); the folder is
// not moved, nothing is left.
func TestAdoptSwitchArchiveTakenRefused(t *testing.T) {
	dir, getenv, _ := adoptSwitchWiki(t)
	code, _, errs := adoptSwitchRun(t, getenv, func(s string) error {
		if s == "lock" {
			j, _, err := adopt.ReadJournal(dir)
			if err != nil {
				return err
			}
			formatFrameWrite(t, dir, filepath.Join(filepath.FromSlash(adopt.ArchivePath("dev", j.At)), "x"), "taken\n")
		}
		return nil
	}, "dev", "+alice:owns")
	if code != formatExitRefused || !strings.Contains(errs, "refused: taken: the archive's entry") {
		t.Fatalf("adopt with its archive's entry taken: %d %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(dir, "dev", ".git", "HEAD")); err != nil {
		t.Errorf("the folder was moved: %v", err)
	}
	adoptStageLeftNothing(t, dir)
}

// adoptResumeSignalEnv: where the test binary, run again by
// TestAdoptSignalInResumeChangesNothing, finds the wiki it resumes.
const adoptResumeSignalEnv = "ZONE_ADOPT_RESUME_SIGNAL_DIR"

// TestAdoptSignalInResumeChangesNothing: a SIGTERM while a resume waits
// for the settings lock (held here, with a format's lock, so that the
// run says it waits) ends it, exit 5, nothing changed; with the locks let
// go a rerun finishes it.
func TestAdoptSignalInResumeChangesNothing(t *testing.T) {
	if dir := os.Getenv(adoptResumeSignalEnv); dir != "" {
		r, code := adoptOptions([]string{"dev", "+alice:owns", "--dry-run"}, os.Stdout, os.Stderr)
		if r == nil {
			os.Exit(100 + code)
		}
		r.dryRun = false
		os.Exit(100 + r.main(wiki.NewWiki(), func(k string) string {
			if k == "ZONE_DATA" {
				return dir
			}
			return ""
		}))
	}
	dir, getenv, head := adoptSwitchWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	const step = "rename .zone/adopt/1/repo"
	adoptSwitchCut(t, dir, getenv, step)
	var unlocks []func()
	for _, name := range []string{"format.lock", "config.lock"} {
		unlock, err := store.LockFileNow(filepath.Join(dir, ".zone", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		unlocks = append(unlocks, unlock)
	}
	cut := adoptStageSnapshot(t, dir)
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptSignalInResumeChangesNothing$", "-test.count=1")
	cmd.Env = append(os.Environ(), adoptResumeSignalEnv+"="+dir)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 1)
	go func() {
		var text strings.Builder
		lines := bufio.NewScanner(pipe)
		for lines.Scan() {
			text.WriteString(lines.Text() + "\n")
			if strings.Contains(lines.Text(), "waiting for a running format") {
				said <- text.String()
				rest, _ := io.ReadAll(pipe)
				said <- string(rest)
				return
			}
		}
		said <- text.String()
		said <- ""
	}()
	var errs string
	select {
	case errs = <-said:
	case <-time.After(2 * time.Minute):
		_ = cmd.Process.Kill()
		t.Fatal("the resume never said it waits")
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	errs += <-said
	err = cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != formatExitSwitch || !strings.Contains(errs, "still cut off in its switch") {
		t.Fatalf("signalled while the resume waits: %v %s", err, errs)
	}
	formatFrameSame(t, cut, adoptStageSnapshot(t, dir))
	adoptResumeStillCut(t, dir, step)
	for _, unlock := range unlocks {
		unlock()
	}
	if code, out, errs := adoptSwitchRun(t, getenv, nil, "dev", "+alice:owns"); code != 0 {
		t.Fatalf("rerun: %d %s %s", code, out, errs)
	}
	adoptSwitchAdopted(t, dir, head, before)
}
