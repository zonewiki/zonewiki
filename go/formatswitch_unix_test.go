//go:build unix

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/people"

	"zonewiki/internal/history"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatSwitchArchive: where the switch keeps the wiki in format 3,
// relative to the wiki's folder.
const formatSwitchArchive = ".zone/archive/format-3"

// formatSwitchWiki: formatFrameWiki with more in .zone: a kept file in
// a folder of its own (usage/), what a start clears (tmp/) and the
// search index the switch removes; with fixed the journal of a stage cut
// off at formatStageAt, so every run makes the same first commits.
func formatSwitchWiki(t *testing.T, fixed bool) (string, func(string) string) {
	t.Helper()
	dir, getenv := formatFrameWiki(t)
	for rel, text := range map[string]string{".zone/usage/counts.json": "{}\n", ".zone/tmp/t": "t\n", ".zone/index/search.gob": "x"} {
		formatFrameWrite(t, dir, rel, text)
	}
	if fixed {
		formatStageCutOff(t, dir)
	}
	return dir, getenv
}

// formatSwitchCopy: a copy of the wiki in from (cp -a), its folder and
// environment.
func formatSwitchCopy(t *testing.T, from string) (string, func(string) string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "w")
	if out, err := exec.Command("cp", "-a", from, dir).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	return dir, func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
}

// formatSwitchSnapshot: formatStageSnapshot by paths relative to dir,
// each repository (a .git, the archive's git) by its head's sha, its
// work tree's status against it and its own files that hold no times
// (formatSwitchGitKept), not the rest: git's index and logs hold times.
func formatSwitchSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	for p, what := range formatStageSnapshot(t, dir) {
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		archived := rel == formatSwitchArchive+"/git" || strings.HasPrefix(rel, formatSwitchArchive+"/git/")
		inGit := archived || rel == ".git" || strings.HasSuffix(rel, "/.git") || strings.Contains(rel, "/.git/") || strings.HasPrefix(rel, ".git/")
		switch {
		case !inGit:
			snap[rel] = what
		case rel == formatSwitchArchive+"/git" || rel == ".git" || strings.HasSuffix(rel, "/.git"):
			snap[rel] = formatSwitchGitState(t, p, !archived)
		case formatSwitchGitKept(rel):
			snap[rel] = what
		}
	}
	return snap
}

// formatSwitchGitKept: whether rel, a file in a repository's git
// folder, is one a snapshot compares: its config, HEAD and
// info/exclude, which hold no times.
func formatSwitchGitKept(rel string) bool {
	for _, name := range []string{"config", "HEAD", "info/exclude"} {
		if strings.HasSuffix(rel, "/.git/"+name) || rel == ".git/"+name || rel == formatSwitchArchive+"/git/"+name {
			return true
		}
	}
	return false
}

// formatSwitchGitState: the repository at gitDir by its head's sha and,
// with tree, its work tree's status against it (git status), so a file
// changed or left out of a commit shows.
func formatSwitchGitState(t *testing.T, gitDir string, tree bool) string {
	t.Helper()
	out, err := exec.Command("git", "--git-dir", gitDir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("rev-parse in %s: %v", gitDir, err)
	}
	state := "head " + strings.TrimSpace(string(out))
	if tree {
		status, err := exec.Command("git", "-C", filepath.Dir(gitDir), "status", "--porcelain", "--ignored", "--untracked-files=all").Output()
		if err != nil {
			t.Fatalf("status in %s: %v", gitDir, err)
		}
		state += " status " + string(status)
	}
	return state
}

// formatSwitchStopAt: an atStep that stops the run at step.
func formatSwitchStopAt(step string) func(string) error {
	return func(s string) error {
		if s == step {
			return errors.New("stopped by the test at " + s)
		}
		return nil
	}
}

// formatSwitchFormatted fails unless dir holds a formatted wiki: format
// 4, each space's repository at its key, the stage and the journal gone.
func formatSwitchFormatted(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, store.FormatFileName))
	if err != nil || string(b) != "4\n" {
		t.Errorf("format file %q (%v)", b, err)
	}
	for _, rel := range []string{"main/a.md", "main/.git", "dev/b.md", "dev/.git", "~/alice/home/.git", ".zone/config", ".zone/usage/counts.json"} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	for _, rel := range []string{".zone/format-stage", ".zone/format-journal.json", ".zone/index", ".zone/tmp", "a.md", "spaces", ".git"} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there (%v)", rel, err)
		}
	}
}

// A real run switches: the spaces' repositories at their keys, the new
// .zone in place (the settings file owner-only, the last-change table
// where its reader looks: formatSwitchLastChange), the old .git, tree and .zone in the archive, the
// search index removed, about.json saying the renames; .zone keeps its
// mode, the archive is owner-only. The summary says formatted.
func TestFormatSwitchLaysOutTheWiki(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	if err := os.Chmod(filepath.Join(dir, ".zone"), 0o751); err != nil {
		t.Fatal(err)
	}
	code, out, errs := formatStageRun(t, getenv, nil, "--json")
	if code != 0 || !strings.Contains(out, `"result":"formatted"`) {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	formatSwitchFormatted(t, dir)
	for _, rel := range []string{"git/HEAD", "tree/a.md", "tree/spaces/dev/b.md", "tree/.gitignore", "state/config", "state/tmp/t", "state/usage/counts.json", "about.json"} {
		if _, err := os.Lstat(filepath.Join(dir, formatSwitchArchive, rel)); err != nil {
			t.Errorf("archive: %s: %v", rel, err)
		}
	}
	formatSwitchLastChange(t, dir)
	for rel, want := range map[string]fs.FileMode{".zone": 0o751, ".zone/config": 0o600, ".zone/last-change/main.json": 0o600, ".zone/archive": 0o700, formatSwitchArchive: 0o700, formatSwitchArchive + "/tree": 0o700, formatSwitchArchive + "/state": 0o700, formatSwitchArchive + "/about.json": 0o600} {
		if st, err := os.Stat(filepath.Join(dir, rel)); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: mode %v (%v), want %v", rel, st.Mode().Perm(), err, want)
		}
	}
	var about struct {
		Head    string `json:"head"`
		Renames []struct{ From, To string }
	}
	b, _ := os.ReadFile(filepath.Join(dir, formatSwitchArchive, "about.json"))
	if err := json.Unmarshal(b, &about); err != nil || about.Head == "" || len(about.Renames) < 8 {
		t.Errorf("about.json %s (%v)", b, err)
	}
}

// formatSwitchLastChange fails unless the switch put main's last-change
// table where its reader looks (.zone/last-change/main.json, a
// history.LastChangeTable) bound to main's first commit, a row for a.md.
func formatSwitchLastChange(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".zone", history.LastChangeDir, "main.json"))
	var table history.LastChangeTable
	if err == nil {
		err = json.Unmarshal(b, &table)
	}
	root, rerr := exec.Command("git", "-C", filepath.Join(dir, "main"), "rev-list", "--max-parents=0", "HEAD").Output()
	if err != nil || rerr != nil || table.Root != strings.TrimSpace(string(root)) || table.Pages["a.md"].Sha == "" {
		t.Errorf("last-change table %s (%v, %v), main's first commit %s", b, err, rerr, root)
	}
}

// Nothing of the old wiki is deleted: each of its files is in the
// archive, its bytes the same (by hash): its tree's under tree/, its
// .zone's under state/, its .git's under git/ (git's own files there,
// as git left them), the old root's format file with its tree; but the
// search index and the run's locks.
func TestFormatNothingDeletedArchiveByHash(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	before := formatStageSnapshot(t, dir)
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	for p, was := range before {
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		var in string
		switch {
		case rel == "." || rel == ".zone" || strings.HasPrefix(rel, ".zone/index"):
			continue
		case rel == ".git" || strings.HasPrefix(rel, ".git/"):
			in = "git" + strings.TrimPrefix(rel, ".git")
		case strings.HasPrefix(rel, ".zone/"):
			in = "state/" + strings.TrimPrefix(rel, ".zone/")
		default:
			in = "tree/" + rel
		}
		now, ok := formatStageSnapshot(t, filepath.Join(dir, formatSwitchArchive, in))[filepath.Join(dir, formatSwitchArchive, in)]
		if !ok || !strings.HasPrefix(rel, ".git/") && now != was {
			t.Errorf("%s: not in the archive as it was (%s): %q, now %q", rel, in, was, now)
		}
	}
}

// The archive's git is the old repository whole: git fsck passes on it,
// and its head is the old head.
func TestFormatArchiveGitFsck(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	gitDir := filepath.Join(dir, formatSwitchArchive, "git")
	if out, err := exec.Command("git", "--git-dir", gitDir, "fsck", "--full").CombinedOutput(); err != nil {
		t.Errorf("fsck: %v %s", err, out)
	}
	now, err := exec.Command("git", "--git-dir", gitDir, "rev-parse", "HEAD").Output()
	if err != nil || string(now) != string(head) {
		t.Errorf("archived head %s (%v), was %s", now, err, head)
	}
}

// The tombstone comes before the journal says switch: stopped before it
// the run is a stop before the switch (exit 4, the wiki as it was);
// stopped after it, before the journal says switch, the format file says
// 4 (no release serves the folder), --status says 5, and the next run
// takes the switch on from the verified stage.
func TestFormatTombstoneBeforeJournalSwitch(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	before := formatStageSnapshot(t, dir)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("tombstone")); code != formatExitStaged {
		t.Fatalf("at the tombstone: exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("journal switch"))
	if code != formatExitSwitch || !strings.Contains(errs, "run zonewiki format") {
		t.Fatalf("before the journal's switch: exit %d: %s", code, errs)
	}
	b, _ := os.ReadFile(filepath.Join(dir, store.FormatFileName))
	j, _ := os.ReadFile(filepath.Join(dir, ".zone/format-journal.json"))
	if string(b) != "4\n" || !strings.Contains(string(j), `"step":"stage"`) {
		t.Errorf("format file %q, journal %s", b, j)
	}
	if code, out, _ := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch {
		t.Errorf("--status: exit %d: %s", code, out)
	}
	if code, out, errs := formatStageRun(t, getenv, nil, "--json"); code != 0 || !strings.Contains(out, `"result":"formatted"`) {
		t.Fatalf("resume: exit %d: %s %s", code, out, errs)
	}
	formatSwitchFormatted(t, dir)
}

// A run stopped in the switch is taken on by the next: a pair whose
// source is gone and target there is done; both there is done where the
// source is what a later pair put there (the new .zone/config over the
// archived old one), and stops (exit 5, both named) only where the
// target is no item of the journal's: a folder someone made at a key.
func TestFormatResumeBothThereStopsOnlyOnForeign(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("about")); code != formatExitSwitch {
		t.Fatalf("at about: exit %d: %s", code, errs)
	}
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("resume after every rename: exit %d: %s %s", code, out, errs)
	}
	formatSwitchFormatted(t, dir)

	dir, getenv = formatSwitchWiki(t, false)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("rename .zone/format-stage/new/dev")); code != formatExitSwitch {
		t.Fatalf("at dev: exit %d: %s", code, errs)
	}
	formatFrameWrite(t, dir, "dev/x.md", "someone's\n")
	code, _, errs := formatStageRun(t, getenv, nil)
	if code != formatExitSwitch || !strings.Contains(errs, "both there") || !strings.Contains(errs, filepath.Join(dir, "dev")) {
		t.Fatalf("a foreign dev: exit %d: %s", code, errs)
	}
	if err := os.RemoveAll(filepath.Join(dir, "dev")); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("resume: exit %d: %s %s", code, out, errs)
	}
	formatSwitchFormatted(t, dir)
}

// A run stopped before each rename of P10 (each of the old .zone's
// entries to the archive, each staged one into place) and run again ends
// as a run never stopped: the same files, modes, first commits and
// archive.
func TestFormatKillInsideP10EveryPair(t *testing.T) {
	template, _ := formatSwitchWiki(t, true)
	ref, getenv := formatSwitchCopy(t, template)
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	want := formatSwitchSnapshot(t, ref)
	var about struct{ Renames []struct{ From, To string } }
	b, _ := os.ReadFile(filepath.Join(ref, formatSwitchArchive, "about.json"))
	if err := json.Unmarshal(b, &about); err != nil {
		t.Fatal(err)
	}
	pairs := 0
	for _, rn := range about.Renames {
		if !strings.HasPrefix(rn.From, ".zone/") {
			continue
		}
		pairs++
		dir, getenv := formatSwitchCopy(t, template)
		if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("rename "+rn.From)); code != formatExitSwitch {
			t.Fatalf("at %s: exit %d: %s", rn.From, code, errs)
		}
		if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Fatalf("after %s: exit %d: %s %s", rn.From, code, out, errs)
		}
		got := formatSwitchSnapshot(t, dir)
		formatFrameSame(t, want, got)
	}
	if pairs < 8 { // config, spaces, tmp, usage, … each both ways
		t.Errorf("only %d pairs in P10: %v", pairs, about.Renames)
	}
}

// On a wiki in a format a newer Zonewiki wrote, --abort is refused in
// the newer format's words (exit 3), never as this release's switch to
// finish, and removes nothing: its stage and journal are the newer
// Zonewiki's, if they are anyone's.
func TestFormatAbortRefusesANewerFormat(t *testing.T) {
	dir := t.TempDir()
	formatFrameWrite(t, dir, store.FormatFileName, "5\n")
	formatFrameWrite(t, dir, ".zone/format-journal.json", `{"from":4,"to":5,"step":"stage","at":`+formatStageAt+`}`)
	formatFrameWrite(t, dir, ".zone/format-stage/new/main/a.md", "x")
	before := adoptStageSnapshot(t, dir)
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	code, out, errs := formatFrameRun(t, getenv, nil, "--abort")
	if code != formatExitRefused || !strings.Contains(errs, "format 5, which a newer Zonewiki wrote") || strings.Contains(errs, "in its switch") {
		t.Errorf("--abort: exit %d: %s %s", code, out, errs)
	}
	formatFrameSame(t, before, adoptStageSnapshot(t, dir))
}

// --abort removes a stage cut off and its journal (exit 0), says so
// where there is none, and is refused (exit 3, nothing changed) once the
// switch began: there is no way back by the command then.
func TestFormatAbortRefusedAfterSwitch(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	before := formatStageSnapshot(t, dir)
	if code, out, errs := formatFrameRun(t, getenv, nil, "--abort"); code != 0 || !strings.Contains(out, "nothing to abort") {
		t.Errorf("no journal: exit %d: %s %s", code, out, errs)
	}
	formatFrameWrite(t, dir, ".zone/format-journal.json", `{"from":3,"to":4,"step":"stage","at":`+formatStageAt+`}`)
	formatFrameWrite(t, dir, ".zone/format-stage/new/main/a.md", "x")
	if code, out, errs := formatFrameRun(t, getenv, nil, "--abort"); code != 0 || !strings.Contains(out, "aborted") {
		t.Errorf("a stage: exit %d: %s %s", code, out, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	if code, _, errs := formatFrameRun(t, getenv, nil, "--abort", "--dry-run"); code != formatExitUsage {
		t.Errorf("--abort --dry-run: exit %d: %s", code, errs)
	}
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("rename .git")); code != formatExitSwitch {
		t.Fatalf("at .git: exit %d: %s", code, errs)
	}
	cut := formatStageSnapshot(t, dir)
	if code, _, errs := formatFrameRun(t, getenv, nil, "--abort"); code != formatExitRefused || !strings.Contains(errs, "refused: format:") {
		t.Errorf("in the switch: exit %d: %s", code, errs)
	}
	formatFrameSame(t, cut, formatStageSnapshot(t, dir))
}

// --max-time that leaves less than a minute for the switch stops before
// it (exit 4, the wiki as it was).
func TestFormatSwitchNeedsAMinute(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	before := formatStageSnapshot(t, dir)
	if code, _, errs := formatStageRun(t, getenv, nil, "--max-time", "50s"); code != formatExitStaged || !strings.Contains(errs, "stopped: max-time:") {
		t.Errorf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
}

// formatSwitchSignalEnv: where the test binary, run again by
// TestFormatSignalInSwitchFinishes, finds its wiki and step.
const formatSwitchSignalEnv = "ZONE_FORMAT_SWITCH_SIGNAL_TEST"

// A SIGTERM in the switch (the format the test binary again, held at a
// rename) doesn't stop it: the switch is finished first, said so, exit
// 0, the wiki formatted.
func TestFormatSignalInSwitchFinishes(t *testing.T) {
	if env := os.Getenv(formatSwitchSignalEnv); env != "" {
		dir, step, _ := strings.Cut(env, "\n")
		getenv := func(k string) string {
			if k == "ZONE_DATA" {
				return dir
			}
			return ""
		}
		r, _ := formatOptions(nil, io.Discard, os.Stderr)
		r.atStep = func(s string) error {
			if s == step {
				fmt.Println("at", s)
				time.Sleep(2 * time.Second)
			}
			return nil
		}
		os.Exit(r.main(wiki.NewWiki(), getenv))
	}
	dir, _ := formatSwitchWiki(t, false)
	step := "rename .zone/format-stage/new/dev"
	cmd := exec.Command(os.Args[0], "-test.run=^TestFormatSignalInSwitchFinishes$")
	cmd.Env = append(os.Environ(), formatSwitchSignalEnv+"="+dir+"\n"+step)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "at "+step+"\n" {
		_ = cmd.Process.Kill()
		t.Fatalf("the run didn't reach its step: %q %s", line, errs.String())
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil || !strings.Contains(errs.String(), "finishing the switch first") {
		t.Errorf("ended %v: %s", err, errs.String())
	}
	formatSwitchFormatted(t, dir)
}

// A wiki in format 3 whose journal says switch or done, or with an
// archive of format 3 there, is none a format left: the run refuses
// (exit 3), the wiki unchanged.
func TestFormatThreeAfterSwitchRefused(t *testing.T) {
	for _, c := range []struct{ rel, text string }{
		{".zone/format-journal.json", `{"step":"switch"}`},
		{".zone/format-journal.json", `{"step":"done"}`},
		{formatSwitchArchive + "/about.json", "{}"},
	} {
		dir, getenv := formatFrameWiki(t)
		formatFrameWrite(t, dir, c.rel, c.text)
		before := formatSwitchSnapshot(t, dir)
		if code, out, errs := formatStageRun(t, getenv, nil); code != formatExitRefused || !strings.Contains(out+errs, "refused: format:") {
			t.Errorf("%s %s: exit %d: %s %s", c.rel, c.text, code, out, errs)
		}
		if after := formatSwitchSnapshot(t, dir); !maps.Equal(before, after) {
			t.Errorf("%s: the wiki changed", c.rel)
		}
	}
}

// formatSwitchMainIn: zonewiki format with args on the wiki in dir, as a
// process runs it (stdout and stderr its own); its exit code. For a test
// binary run again (the fault matrix's build reaches the wiki through it).
func formatSwitchMainIn(dir string, args ...string) int {
	return formatMain(wiki.NewWiki(), args, func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}, os.Stdout, os.Stderr)
}

// A settings command run on a format cut off between P9 and P10 (the
// spaces' repositories at their keys, the old .zone not yet archived) is
// refused with words that say to resume the format, and writes nothing:
// a space it added to the old .zone would go to the archive with it. So
// is one on a copy whose journal was lost (store.FormatCutOffIn). The
// user commands that write other files of .zone than the settings file
// (an invite's or a reset's link, a removal's note) are refused alike,
// and so is an export, which would copy a half-switched folder.
func TestFormatCutOffRefusesSettingsCommands(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, true)
	config, err := os.ReadFile(filepath.Join(dir, ".zone/config"))
	if err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, ".zone/config", string(config)+"\n[user bob]\npassword = "+people.HashPassword("password")+"\n") // as 0.9's user add
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("rename .zone/config")); code != formatExitSwitch {
		t.Fatalf("at .zone/config: exit %d: %s", code, errs)
	}
	cut := formatStageSnapshot(t, dir)
	var errs bytes.Buffer
	if code := spaceMain(wiki.NewWiki(), []string{"add", "x", "+alice:owns"}, getenv, io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), "run zonewiki format again") {
		t.Errorf("space add: exit %d: %s", code, errs.String())
	}
	for _, args := range [][]string{{"invite", "carol"}, {"reset", "alice"}, {"remove", "bob"}} {
		errs.Reset()
		if code := userMain(wiki.NewWiki(), args, getenv, strings.NewReader(""), io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), "run zonewiki format again") {
			t.Errorf("user %s: exit %d: %s", args[0], code, errs.String())
		}
	}
	errs.Reset()
	if code := exportMain(wiki.NewWiki(), []string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, getenv, io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), "run zonewiki format again") {
		t.Errorf("export: exit %d: %s", code, errs.String())
	}
	formatFrameSame(t, cut, formatStageSnapshot(t, dir))
	lost, lostEnv := formatSwitchCopy(t, dir)
	if err := os.Remove(filepath.Join(lost, ".zone/format-journal.json")); err != nil {
		t.Fatal(err)
	}
	before := formatStageSnapshot(t, lost)
	errs.Reset()
	if code := spaceMain(wiki.NewWiki(), []string{"add", "x", "+alice:owns"}, lostEnv, io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), "restore the snapshot") {
		t.Errorf("space add, the journal lost: exit %d: %s", code, errs.String())
	}
	formatFrameSame(t, before, formatStageSnapshot(t, lost))
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("resume: exit %d: %s %s", code, out, errs)
	}
	formatSwitchFormatted(t, dir)
}

// A switch cut off is never read as another state: with its tombstone
// lost (no format file, the journal there) it is refused with the words
// that finish it, not "start Zonewiki"; with its journal lost (format 4,
// the stage still there) refused, not "already formatted"; a dry run on
// it refused (exit 3). Nothing is changed by any of them.
func TestFormatCutOffNeverReadAsAnother(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, true)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("rename .zone/config")); code != formatExitSwitch {
		t.Fatalf("at .zone/config: exit %d: %s", code, errs)
	}
	cut := formatStageSnapshot(t, dir)
	if code, out, errs := formatStageRun(t, getenv, nil, "--dry-run"); code != formatExitRefused || !strings.Contains(errs, "cut off in its switch") {
		t.Errorf("dry run: exit %d: %s %s", code, out, errs)
	}
	formatFrameSame(t, cut, formatStageSnapshot(t, dir))
	for _, c := range []struct{ lost, says string }{
		{store.FormatFileName, "write 4 into"},
		{".zone/format-journal.json", "journal"},
	} {
		lost, getenv := formatSwitchCopy(t, dir)
		if err := os.Remove(filepath.Join(lost, c.lost)); err != nil {
			t.Fatal(err)
		}
		before := formatStageSnapshot(t, lost)
		code, out, errs := formatStageRun(t, getenv, nil)
		if code != formatExitRefused || !strings.Contains(errs, c.says) || strings.Contains(errs, "start Zonewiki") {
			t.Errorf("%s lost: exit %d: %s %s", c.lost, code, out, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, lost))
	}
}

// A kill between a rename's MkdirAll and its rename leaves the folder
// made where an earlier rename's source was ("~", archived, then
// "~/alice" made for a staged "~/alice/home"): the resume takes the
// earlier rename as done (the folder empty, made by the later one) and
// finishes the later one, rather than stop on "both there" every time.
func TestFormatResumeAfterFolderMadeForALaterRename(t *testing.T) {
	dir := t.TempDir()
	rs := []formatRename{{"~", ".zone/archive/format-3/tree/~"}, {".zone/format-stage/new/~/alice/home", "~/alice/home"}}
	for _, rel := range []string{".zone/archive/format-3/tree/~/x", ".zone/format-stage/new/~/alice/home/a.md"} {
		formatFrameWrite(t, dir, rel, "x")
	}
	if err := os.MkdirAll(filepath.Join(dir, "~/alice"), 0o777); err != nil {
		t.Fatal(err)
	}
	r := &formatRun{data: dir}
	for i := range rs {
		if err := r.switchRename(rs, i); err != nil {
			t.Fatalf("rename %d: %v", i, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "~/alice/home/a.md")); err != nil {
		t.Error(err)
	}
}

// A journal the resume can't take on stops it with exit 5 and changes
// nothing: its renames unreadable, listing no renames, or naming a path outside the
// wiki's folder (empty, absolute, with ..), which a bug or a hand edit
// would put there.
func TestFormatResumeRefusesABadJournal(t *testing.T) {
	template, _ := formatSwitchWiki(t, true)
	if code, _, errs := formatStageRun(t, func(k string) string {
		if k == "ZONE_DATA" {
			return template
		}
		return ""
	}, formatSwitchStopAt("rename .zone/config")); code != formatExitSwitch {
		t.Fatalf("at .zone/config: exit %d: %s", code, errs)
	}
	b, err := os.ReadFile(filepath.Join(template, ".zone/format-journal.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, journal string }{
		{"unreadable", `{"step":"switch","renames":5}`},
		{"no renames", strings.Replace(string(b), `"renames":[`, `"renames":[],"x":[`, 1)},
		{"empty from", strings.Replace(string(b), `"from":".zone/config"`, `"from":""`, 1)},
		{"absolute to", strings.Replace(string(b), `"from":".zone/config"`, `"from":"/tmp"`, 1)},
		{"dotdot", strings.Replace(string(b), `"from":".zone/config"`, `"from":"../x"`, 1)},
		{"inner dotdot", strings.Replace(string(b), `"from":".zone/config"`, `"from":".zone/../../x"`, 1)},
		{"the folder", strings.Replace(string(b), `"from":".zone/config"`, `"from":"."`, 1)},
	} {
		if c.journal == string(b) {
			t.Fatalf("%s: the journal unchanged: %s", c.name, b)
		}
		dir, getenv := formatSwitchCopy(t, template)
		formatFrameWrite(t, dir, ".zone/format-journal.json", c.journal)
		before := formatStageSnapshot(t, dir)
		if code, out, errs := formatStageRun(t, getenv, nil); code != formatExitSwitch || !strings.Contains(errs, "can't be taken on") {
			t.Errorf("%s: exit %d: %s %s", c.name, code, out, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
}

// --abort whose stage can't be removed says so and exits 1, never
// "aborted: the wiki is as it was" with the stage still there.
func TestFormatAbortSaysAStageLeft(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, true)
	formatFrameWrite(t, dir, ".zone/format-stage/new/main/a.md", "x")
	code, out, errs := formatFrameRun(t, getenv, func(sys *formatSystem) {
		sys.removeAll = func(string) error { return errors.New("denied by the test") }
	}, "--abort")
	if code != formatExitFailed || strings.Contains(out, "as it was") || !strings.Contains(errs, "denied by the test") {
		t.Errorf("exit %d: %s %s", code, out, errs)
	}
}

// The summary says each noshare entry dropped or written anew and each
// draft left in the archive alone, a line each as text and by its key
// in --json.
func TestFormatSummarySaysNoshareAndDrafts(t *testing.T) {
	s := formatSummary{Result: "formatted", NoshareDropped: []string{"spaces/gone/x"}, NoshareMoved: map[string][]string{"spaces/~": {"~/alice/home", "~/bob/home"}},
		DraftsArchived: []string{"drafts/alice/old.json"}}
	var out bytes.Buffer
	(&formatRun{stdout: &out}).sayLines(s)
	for _, line := range []string{"  noshare spaces/gone/x dropped: ", "  noshare spaces/~ -> ~/alice/home, ~/bob/home\n", "  draft drafts/alice/old.json left in the archive alone"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("no %q in %q", line, out.String())
		}
	}
	b, err := json.Marshal(s)
	for _, key := range []string{`"noshare_dropped":["spaces/gone/x"]`, `"noshare_moved":{"spaces/~":["~/alice/home","~/bob/home"]}`, `"drafts_archived":["drafts/alice/old.json"]`} {
		if err != nil || !bytes.Contains(b, []byte(key)) {
			t.Errorf("no %s in %s (%v)", key, b, err)
		}
	}
}

// A stop before the switch whose stage can't be removed says the stage
// is left, by its path, and that it can be removed by hand; never that it
// is removed.
func TestFormatStoppedSaysAStageLeft(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	var out, errs bytes.Buffer
	r, code := formatOptions(nil, &out, &errs)
	if r == nil {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	r.atStep = func(s string) error {
		if s == "verified" {
			return formatStop("signal", "stopped at %s", s)
		}
		return nil
	}
	r.sys.removeAll = func(string) error { return errors.New("denied by the test") }
	code = r.main(wiki.NewWiki(), getenv)
	stage := filepath.Join(dir, ".zone", store.FormatStageDirName)
	if code != formatExitStaged || strings.Contains(out.String()+errs.String(), "the stage is removed") || !strings.Contains(out.String(), "the stage "+stage+" is left: remove it by hand") {
		t.Errorf("exit %d: %s %s", code, out.String(), errs.String())
	}
}

// A staged state file that doesn't parse (the settings file, a JSON
// file) refuses the switch: the run stops before the tombstone (exit 4)
// and the wiki is as it was, rather than move in a file every command
// would then fail on.
func TestFormatStagedStateParsesBeforeTheSwitch(t *testing.T) {
	for _, c := range []struct{ name, text string }{
		{"usage/counts.json", "{"},
		{"config", "no-such-key-of-zonewiki = 1\n"},
	} {
		dir, getenv := formatSwitchWiki(t, false)
		before := formatStageSnapshot(t, dir)
		spoil := func(step string) error {
			if step == "verified" {
				return os.WriteFile(filepath.Join(dir, ".zone", store.FormatStageDirName, "state", filepath.FromSlash(c.name)), []byte(c.text), 0o600)
			}
			return nil
		}
		code, out, errs := formatStageRun(t, getenv, spoil)
		if code != formatExitStaged || !strings.Contains(errs, c.name) {
			t.Errorf("%s: exit %d: %s %s", c.name, code, out, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
}
