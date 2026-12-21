//go:build faultpoints && unix

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// adoptFaultEnv: where the test binary, run again by
// TestAdoptSwitchKillLoop, finds the wiki whose dev it adopts.
const adoptFaultEnv = "ZONE_ADOPT_FAULT_DIR"

// TestAdoptSwitchKillLoop: killed at each of adopt's points in turn
// (ZONE_FAULT=adopt:<n>:kill: each step of the stage, the fingerprint,
// the compare, the lock, the rechecks, the journal's switch, each
// rename's two points, the list's and the space's file's, the end), then
// killed once more at its second
// point (inside the rerun), the run after those (where the second
// didn't finish it) leaves the wiki as a run
// never killed does: dev Zonewiki's repository on the same history, the
// folder as it was in the archive, no journal or stage. The loop ends
// at the first n the run passes unkilled.
func TestAdoptSwitchKillLoop(t *testing.T) {
	if dir := os.Getenv(adoptFaultEnv); dir != "" {
		code, _, errs := adoptStageRun(t, adoptFaultGetenv(dir), nil, "dev", "+alice:owns")
		os.Stderr.WriteString(errs)
		os.Exit(code)
	}
	template, _ := adoptFrameWiki(t)
	copies := adoptFaultCopies(t, template)
	ref := copies()
	if code, out, errs := adoptStageRun(t, adoptFaultGetenv(ref), nil, "dev", "+alice:owns"); code != 0 {
		t.Fatalf("unkilled: exit %d: %s %s", code, out, errs)
	}
	want := adoptFaultSnapshot(t, ref)
	for n := 1; ; n++ {
		if n > 100 {
			t.Fatal("still killed at point 100: the loop doesn't end")
		}
		dir := copies()
		at, killed := adoptFaultKill(t, dir, n)
		if !killed {
			formatFrameSame(t, want, adoptFaultSnapshot(t, dir))
			if n < 21 {
				t.Errorf("only %d points: the switch's steps aren't all points", n-1)
			}
			return
		}
		t.Logf("killed at %s", at)
		_, _ = adoptFaultKill(t, dir, 2)
		if !adoptFaultDone(t, dir) {
			if code, out, errs := adoptStageRun(t, adoptFaultGetenv(dir), nil, "dev", "+alice:owns"); code != 0 {
				t.Fatalf("killed at %s, the next run: exit %d: %s %s", at, code, out, errs)
			}
		}
		formatFrameSame(t, want, adoptFaultSnapshot(t, dir))
	}
}

// adoptFaultGetenv: the environment of a command on the wiki at dir.
func adoptFaultGetenv(dir string) func(string) string {
	return func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
}

// adoptFaultCopies: a function giving a new copy of the wiki at template
// each call, made eight at a time and aged past the fingerprint's racy
// window together (a copy's files have a new change time).
func adoptFaultCopies(t *testing.T, template string) func() string {
	var ready []string
	return func() string {
		if len(ready) == 0 {
			for range 8 {
				dir := filepath.Join(t.TempDir(), "w")
				if out, err := exec.Command("cp", "-a", template, dir).CombinedOutput(); err != nil {
					t.Fatalf("cp: %v %s", err, out)
				}
				ready = append(ready, dir)
			}
			time.Sleep(2100 * time.Millisecond)
		}
		dir := ready[0]
		ready = ready[1:]
		return dir
	}
}

// adoptFaultKill runs the test binary on the wiki at dir, killed at
// adopt's point n: the point's line and true where it was killed there,
// false where it passed fewer points and ended, exit 0.
func adoptFaultKill(t *testing.T, dir string, n int) (string, bool) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptSwitchKillLoop$", "-test.count=1")
	cmd.Env = append(os.Environ(), adoptFaultEnv+"="+dir, "ZONE_FAULT=adopt:"+strconv.Itoa(n)+":kill")
	var errs bytes.Buffer
	cmd.Stderr = &errs
	err := cmd.Run()
	_, at, found := strings.Cut(errs.String(), "fault point adopt "+strconv.Itoa(n)+" ")
	if !found {
		if err != nil {
			t.Fatalf("point %d: no fault, but ended %v: %s", n, err, errs.String())
		}
		return "", false
	}
	at, _, _ = strings.Cut(at, "\n")
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != -1 {
		t.Fatalf("point %d: not killed: %v: %s", n, err, errs.String())
	}
	return strconv.Itoa(n) + " " + at, true
}

// adoptFaultLogAt: the time of a line of .zone/spaces.log, which differs
// between two runs.
var adoptFaultLogAt = regexp.MustCompile(`"at":"[^"]*"`)

// adoptFaultSnapshot: the wiki at dir as an adopt leaves it, apart from
// what differs between two runs: every regular file with its mode and
// bytes (spaces.log's times as AT: A13's one line by the host; dev's
// commit on .zone/repos as HEAD, its date the run's), the
// archive's entry (named by the journal's date) as ARCHIVE,
// which is the archive's one entry (a second fails the test);
// of dev's repository, which a run makes anew, its history (HEAD^, the
// head's tree, Zonewiki's message) instead of its files.
func adoptFaultSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	head := adoptSwitchHead(t, filepath.Join(dir, "dev"), "HEAD")
	archive := filepath.Join(".zone", "archive", "adopted") + string(filepath.Separator)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == filepath.Join("dev", ".git") {
			return fs.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if rest, ok := strings.CutPrefix(rel, archive); ok {
			_, inner, _ := strings.Cut(rest, string(filepath.Separator))
			rel = archive + "ARCHIVE/" + inner
		}
		switch rel {
		case filepath.Join(".zone", "spaces.log"):
			b = adoptFaultLogAt.ReplaceAll(b, []byte(`"at":"AT"`))
		case filepath.Join(".zone", "repos"):
			b = bytes.ReplaceAll(b, []byte(head), []byte("HEAD"))
		}
		snap[rel] = fi.Mode().String() + " " + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if es, err := os.ReadDir(filepath.Join(dir, archive)); err != nil || len(es) != 1 {
		t.Fatalf("the archive holds %v (%v), want one entry", es, err)
	}
	out, err := exec.Command("git", "-C", filepath.Join(dir, "dev"), "log", "-1", "--format=%P %T %B").Output()
	if err != nil {
		t.Fatalf("dev's history: %v", err)
	}
	snap["dev/.git history"] = string(out)
	return snap
}

// adoptFaultDone: whether the adopt in the wiki at dir is over, its
// folder in the archive and no journal left, so that a run now would be
// a new adopt of the repository the last one made.
func adoptFaultDone(t *testing.T, dir string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, ".zone", "adopt.json"))
	if err == nil {
		return false
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".zone", "archive", "adopted"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return len(entries) > 0
}
