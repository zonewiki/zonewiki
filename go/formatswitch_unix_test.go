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
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"

	"zonewiki/internal/history"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatSwitchArchive: where the switch keeps the wiki as it was,
// relative to the wiki's folder.
const formatSwitchArchive = ".zone/archive/before-format-4"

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
// 4, its guard at the root, each space's repository at its key, the stage and the journal gone.
func formatSwitchFormatted(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, store.FormatFileName))
	if err != nil || string(b) != "4\n" {
		t.Errorf("format file %q (%v)", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, store.OldFormatFileName)); err != nil || string(b) != "4\n" {
		t.Errorf("the guard %q (%v)", b, err)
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

// The guard comes first in the switch, then the format file, then the
// journal's switch: stopped before the guard the run is a stop before the
// switch (exit 4, the wiki as it was); stopped after it (the root says 4,
// no .zone/format yet) or after the format file, the journal still says
// stage, --status says 5, --abort is refused, a start sends it to
// zonewiki format, and the next run takes the switch on.
func TestFormatGuardThenTombstoneThenJournalSwitch(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	before := formatStageSnapshot(t, dir)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("guard")); code != formatExitStaged {
		t.Fatalf("at the guard: exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	for step, format := range map[string]string{"tombstone": "", "journal switch": "4\n"} {
		t.Run(step, func(t *testing.T) {
			dir, getenv := formatSwitchCopy(t, dir)
			code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt(step))
			if code != formatExitSwitch || !strings.Contains(errs, "run zonewiki format") {
				t.Fatalf("exit %d: %s", code, errs)
			}
			guard, _ := os.ReadFile(filepath.Join(dir, store.OldFormatFileName))
			b, _ := os.ReadFile(filepath.Join(dir, store.FormatFileName))
			j, _ := os.ReadFile(filepath.Join(dir, ".zone/format-journal.json"))
			if string(guard) != "4\n" || string(b) != format || !strings.Contains(string(j), `"step":"stage"`) {
				t.Errorf("guard %q, format file %q, journal %s", guard, b, j)
			}
			cut := formatStageSnapshot(t, dir)
			if code, out, _ := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch {
				t.Errorf("--status: exit %d: %s", code, out)
			}
			if code, _, errs := formatFrameRun(t, getenv, nil, "--abort"); code != formatExitRefused || !strings.Contains(errs, "in its switch") {
				t.Errorf("--abort: exit %d: %s", code, errs)
			}
			if err := store.FormatRefusalIn(dir); err == nil || !strings.Contains(err.Error(), "run zonewiki format again") {
				t.Errorf("a start: %v", err)
			}
			formatFrameSame(t, cut, formatStageSnapshot(t, dir))
			if code, out, errs := formatStageRun(t, getenv, nil, "--json"); code != 0 || !strings.Contains(out, `"result":"formatted"`) {
				t.Fatalf("resume: exit %d: %s %s", code, out, errs)
			}
			formatSwitchFormatted(t, dir)
			formatSwitchOldFormatKept(t, dir)
		})
	}
}

// formatSwitchOldFormatKept fails unless the archive holds the wiki's old
// .zone-format and about.json names the root as where it was.
func formatSwitchOldFormatKept(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, formatSwitchArchive, "tree", store.OldFormatFileName))
	if err != nil || string(b) != "3\n" {
		t.Errorf("the archive's old format file: %q (%v), want 3", b, err)
	}
	rs := formatSwitchAbout(t, dir)
	if want := (formatRename{store.OldFormatFileName, formatSwitchArchive + "/tree/" + store.OldFormatFileName}); len(rs) < 2 || rs[1] != want {
		t.Errorf("about.json's renames %v, want %v right after .git's", rs, want)
	}
}

// formatSwitchAbout: the renames about.json lists.
func formatSwitchAbout(t *testing.T, dir string) []formatRename {
	t.Helper()
	var about formatAbout
	b, err := os.ReadFile(filepath.Join(dir, formatSwitchArchive, "about.json"))
	if err == nil {
		err = json.Unmarshal(b, &about)
	}
	if err != nil {
		t.Fatal(err)
	}
	return about.Renames
}

// From the guard on nothing is taken back: a guard or a format file that
// can't be written stops the run in the switch (exit 5), the stage and
// the journal kept, nothing moved, the old format file in the stage; once
// that is mended, the next run ends the switch.
func TestFormatSwitchBeginsWithTheGuard(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process writes past a folder's mode")
	}
	template, _ := formatSwitchWiki(t, true)
	for _, c := range []struct{ step, locked, guard string }{{"guard", ".", "3\n"}, {"tombstone", ".zone", "4\n"}} {
		t.Run(c.step, func(t *testing.T) {
			dir, getenv := formatSwitchCopy(t, template)
			locked := filepath.Join(dir, c.locked)
			defer os.Chmod(locked, 0o755) //nolint:errcheck // for TempDir's cleanup
			code, _, errs := formatStageRun(t, getenv, func(step string) error {
				if step == c.step {
					return os.Chmod(locked, 0o555)
				}
				return nil
			})
			if err := os.Chmod(locked, 0o755); err != nil {
				t.Fatal(err)
			}
			if code != formatExitSwitch || !strings.Contains(errs, "run zonewiki format again") {
				t.Fatalf("exit %d: %s", code, errs)
			}
			if b, err := os.ReadFile(filepath.Join(dir, store.OldFormatFileName)); err != nil || string(b) != c.guard {
				t.Errorf("the root says %q (%v), want %q", b, err, c.guard)
			}
			for _, rel := range []string{".git", "a.md", ".zone/format-journal.json", ".zone/format-stage/new/main/a.md", ".zone/format-stage/root/.zone-format"} {
				if _, err := os.Lstat(filepath.Join(dir, rel)); err != nil {
					t.Errorf("%s: %v", rel, err)
				}
			}
			if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
				t.Fatalf("the next run: exit %d: %s %s", code, out, errs)
			}
			formatSwitchFormatted(t, dir)
			formatSwitchOldFormatKept(t, dir)
		})
	}
}

// A run that takes the switch on writes the format file as the journal
// says it: "4 unnamed" for a wiki that had no user.
func TestFormatResumeWritesUnnamedByTheJournal(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("tombstone")); code != formatExitSwitch {
		t.Fatalf("at the tombstone: exit %d: %s", code, errs)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".zone/format-journal.json"))
	if err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, ".zone/format-journal.json", strings.Replace(string(b), "{", `{"unnamed":true,`, 1))
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("resume: exit %d: %s %s", code, out, errs)
	}
	if b, err := os.ReadFile(filepath.Join(dir, store.FormatFileName)); err != nil || string(b) != "4 unnamed\n" {
		t.Errorf("format file %q (%v), want 4 unnamed", b, err)
	}
}

// A guard's write a kill cut off leaves a temp file at the root of a
// wiki still in format 3: the next run takes it away, never into the old
// history, the archive's tree or main/.
func TestFormatGuardTempIsNoFileOfTheWikis(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	const temp = "..zone-format.tmp-7"
	formatFrameWrite(t, dir, temp, "4")
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	for _, rel := range []string{temp, "main/" + temp, formatSwitchArchive + "/tree/" + temp} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is there (%v)", rel, err)
		}
	}
	if out, err := exec.Command("git", "--git-dir", filepath.Join(dir, formatSwitchArchive, "git"), "ls-tree", "-r", "--name-only", "HEAD").Output(); err != nil || strings.Contains(string(out), temp) {
		t.Errorf("the old history's files %s (%v)", out, err)
	}
}

// An old .zone-format made a link while the stage was built (one there
// before is refused by the check) stops the run before the switch: the
// guard is never written through it, into the file it names.
func TestFormatLinkedOldFormatFileStops(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	other := filepath.Join(t.TempDir(), "fmt.txt")
	if err := os.WriteFile(other, []byte("3\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	linked := false
	code, _, errs := formatStageRun(t, getenv, func(string) error {
		if !linked {
			linked = true
			formatFrameLink(t, dir, other)
		}
		return nil
	})
	if code != formatExitStaged || !strings.Contains(errs, ".zone-format is no regular file") {
		t.Errorf("exit %d: %s", code, errs)
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "3\n" {
		t.Errorf("fmt.txt %q (%v)", b, err)
	}
}

// formatSwitchOldStart: what a start of Zonewiki 0.8 or older that the
// guard has refuse leaves in dir: an empty _assets/, made before it reads
// the format, and nothing else (v0.8.0's OpenFolder, StartFromSettings).
func formatSwitchOldStart(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(filepath.Join(dir, "_assets"), 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
}

// formatSwitchRenamed: whether the switch in dir is past its renames (its
// journal says done, or is gone), so that no run looks at them again.
func formatSwitchRenamed(t *testing.T, dir string) bool {
	t.Helper()
	p, err := store.ReadFormatProgress(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p.Format == store.ReposFormat && (p.Journal == store.FormatJournalDone || p.Journal == store.FormatJournalNone)
}

// An older Zonewiki started on a switch cut off after _assets/ moved makes
// an empty one at the root before it refuses: the next run removes that
// and goes on, the archive's uploads whole. One that holds something
// stops the run each time, that one named to look at, never the
// archive's, and both left as they are.
func TestFormatResumeAfterARefusedOlderStart(t *testing.T) {
	template, _ := formatSwitchWiki(t, false)
	formatFrameWrite(t, template, "_assets/pic.png", "PIC")
	formatFrameCommit(t, template)
	archived := filepath.Join(formatSwitchArchive, "tree", "_assets")
	kept := func(t *testing.T, dir string) {
		t.Helper()
		if b, err := os.ReadFile(filepath.Join(dir, archived, "pic.png")); err != nil || string(b) != "PIC" {
			t.Errorf("the archive's upload %q (%v)", b, err)
		}
	}
	for _, step := range []string{"rename a.md", "about"} {
		t.Run(step, func(t *testing.T) {
			dir, getenv := formatSwitchCopy(t, template)
			if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt(step)); code != formatExitSwitch {
				t.Fatalf("exit %d: %s", code, errs)
			}
			kept(t, dir)
			formatSwitchOldStart(t, dir)
			formatFrameWrite(t, dir, "_assets/new.png", "NEW")
			for range 2 {
				code, _, errs := formatStageRun(t, getenv, nil)
				if code != formatExitSwitch || !strings.Contains(errs, filepath.Join(dir, "_assets")+" is none of") || strings.Contains(errs, archived+" is none of") {
					t.Fatalf("an _assets/ that holds a file: exit %d: %s", code, errs)
				}
			}
			kept(t, dir)
			if err := os.Remove(filepath.Join(dir, "_assets", "new.png")); err != nil {
				t.Fatalf("the file in the root's _assets/: %v", err)
			}
			if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
				t.Fatalf("resume: exit %d: %s %s", code, out, errs)
			}
			formatSwitchFormatted(t, dir)
			kept(t, dir)
			if _, err := os.Lstat(filepath.Join(dir, "_assets")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the empty _assets/ is still there (%v)", err)
			}
		})
	}
}

// Going back by hand, as the spec says it (docs/spec/deployment.md, Going
// back), with its own commands, typed into a shell: an empty _assets/ a
// refused older start left removed (rmdir), the renames of about.json
// undone last first over what is there (mkdir -p, mv -fT, the paths
// quoted, else ~ is the home folder), the empty folders of the users'
// spaces removed before an old ~, and .zone/format removed, leave the
// old wiki, its uploads in their place, its .zone-format saying 3 over the
// guard, its history's status clean.
func TestFormatGoingBackByHand(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, "_assets/pic.png", "PIC")
	formatFrameWrite(t, dir, "~/note.md", "# Note\n")
	formatFrameCommit(t, dir)
	before := formatSwitchSnapshot(t, dir)
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	formatSwitchOldStart(t, dir)
	home := t.TempDir()
	byHand := func(line string) {
		t.Helper()
		cmd := exec.Command("sh", "-c", line)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "HOME="+home)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", line, err, out)
		}
	}
	byHand("rmdir _assets")
	for _, rn := range slices.Backward(formatSwitchAbout(t, dir)) {
		if rn.From == "~" { // the user's own; the spaces' folders are away by then
			byHand("find '~' -type d -empty -delete")
		}
		byHand("mkdir -p '" + filepath.Dir(rn.From) + "'")
		byHand("mv -fT '" + rn.To + "' '" + rn.From + "'")
	}
	byHand("rm " + store.FormatFileName)
	after := formatSwitchSnapshot(t, dir)
	for rel, was := range before {
		if rel != "." && rel != ".git" && rel != ".zone" && !strings.HasPrefix(rel, ".zone/index") && after[rel] != was {
			t.Errorf("%s: %q, was %q", rel, after[rel], was)
		}
	}
	if out, err := exec.Command("git", "-C", dir, "status", "--porcelain").CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("git status: %v %s", err, out)
	}
	if n, err := store.ReadFormatIn(dir); err != nil || n != store.TabsFormat {
		t.Errorf("format %d (%v), want %d", n, err, store.TabsFormat)
	}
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

// formatSwitchGuardFirst fails where something of the wiki in dir has
// moved (the archive is there) or .zone/format is written while the root
// file doesn't say 4: an older Zonewiki would serve it half switched.
func formatSwitchGuardFirst(t *testing.T, dir, at string) {
	t.Helper()
	begun := false
	for _, rel := range []string{formatSwitchArchive, store.FormatFileName} {
		_, err := os.Lstat(filepath.Join(dir, rel))
		begun = begun || !errors.Is(err, fs.ErrNotExist)
	}
	if b, err := os.ReadFile(filepath.Join(dir, store.OldFormatFileName)); begun && (err != nil || string(b) != "4\n") {
		t.Errorf("at %s: the root says %q (%v), want 4", at, b, err)
	}
}

// A run stopped at each point of the switch and run again ends as a run
// never stopped: the same files, modes, first commits and archive. At
// each the root says 4 once anything has moved, so no older Zonewiki
// ever serves a folder half switched.
func TestFormatKillAtEveryPointOfTheSwitch(t *testing.T) {
	template, _ := formatSwitchWiki(t, true)
	ref, getenv := formatSwitchCopy(t, template)
	var steps []string
	if code, out, errs := formatStageRun(t, getenv, func(step string) error {
		if step == "guard" || len(steps) > 0 {
			steps = append(steps, step)
		}
		return nil
	}); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	want := formatSwitchSnapshot(t, ref)
	if len(steps) < 30 || !slices.Contains(steps, "rename .zone/config") { // each rename two points; .zone's entries both ways
		t.Fatalf("only %d points: %v", len(steps), steps)
	}
	for i, step := range steps[1:] { // the guard's own is before the switch
		dir, getenv := formatSwitchCopy(t, template)
		at := -1 // the guard's; "journal" is a step of the stage's too
		if code, _, errs := formatStageRun(t, getenv, func(s string) error {
			if s == "guard" || at >= 0 {
				at++
			}
			if at == i+1 {
				return errors.New("stopped by the test at " + s)
			}
			return nil
		}); code != formatExitSwitch {
			t.Fatalf("at %s: exit %d: %s", step, code, errs)
		}
		formatSwitchGuardFirst(t, dir, step)
		if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Fatalf("after %s: exit %d: %s %s", step, code, out, errs)
		}
		formatFrameSame(t, want, formatSwitchSnapshot(t, dir))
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
// lost (no format file and no guard, the journal there) it is refused with the words
// that finish it, not "start Zonewiki"; with its journal lost (format 4,
// the stage still there) refused, not "already formatted"; a dry run on
// it refused (exit 3), and so is one whose format file and journal are
// both lost. Nothing is changed by any of them.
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
	for _, c := range []struct {
		lost []string
		says string
	}{
		{[]string{store.FormatFileName, store.OldFormatFileName}, "write 4 into"},
		{[]string{".zone/format-journal.json"}, "journal"},
		{[]string{store.FormatFileName, ".zone/format-journal.json"}, "write 4 into"},
	} {
		lost, getenv := formatSwitchCopy(t, dir)
		for _, rel := range c.lost {
			if err := os.Remove(filepath.Join(lost, rel)); err != nil {
				t.Fatal(err)
			}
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
	rs := []formatRename{{"~", ".zone/archive/before-format-4/tree/~"}, {".zone/format-stage/new/~/alice/home", "~/alice/home"}}
	for _, rel := range []string{".zone/archive/before-format-4/tree/~/x", ".zone/format-stage/new/~/alice/home/a.md"} {
		formatFrameWrite(t, dir, rel, "x")
	}
	if err := os.MkdirAll(filepath.Join(dir, "~/alice"), 0o777); err != nil {
		t.Fatal(err)
	}
	r := &formatRun{data: dir}
	for i := range rs {
		if err := r.switchRename(&formatJournal{Renames: rs}, i); err != nil {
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
	s := formatSummary{Result: "formatted", formatCounts: &formatCounts{}, NoshareDropped: []string{"spaces/gone/x"}, NoshareMoved: map[string][]string{"spaces/~": {"~/alice/home", "~/bob/home"}},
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

// An entry of the root or of .zone whose name a run that takes the switch
// on would refuse (a backslash) is refused before anything is staged, by a
// dry run too; one that came since stops the run before the guard, the
// wiki as it was, never after it.
func TestFormatNameNoResumeTakesStopsBeforeTheGuard(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, ".gitignore", ".zone/\n*.swp\n")
	formatFrameCommit(t, dir)
	for _, rel := range []string{`x\y.swp`, `.zone/x\y`} {
		before := formatStageSnapshot(t, dir)
		code, _, errs := formatStageRun(t, getenv, func(step string) error {
			switch step {
			case "files":
				formatFrameWrite(t, dir, rel, "s")
				before[filepath.Join(dir, rel)] = formatStageSnapshot(t, dir)[filepath.Join(dir, rel)]
			case "tombstone":
				return errors.New("cut off")
			}
			return nil
		})
		if code != formatExitStaged || !strings.Contains(errs, `x\y`) || !strings.Contains(errs, "rename it") {
			t.Fatalf("%s come since: exit %d: %s", rel, code, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
		for _, args := range [][]string{{"--dry-run"}, nil} {
			code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("tombstone"), args...)
			if code != formatExitRefused || !strings.Contains(errs, "refused: special: "+rel) || !strings.Contains(errs, "rename it") {
				t.Errorf("%s %v: exit %d: %s", rel, args, code, errs)
			}
		}
		if err := os.Remove(filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
}

// The minute --max-time keeps for the switch is asked for again once the
// stage is synced, right before the switch begins.
func TestFormatSwitchNeedsAMinuteAfterTheSync(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	before := formatStageSnapshot(t, dir)
	var out, errs bytes.Buffer
	r, _ := formatOptions([]string{"--max-time", "10m"}, &out, &errs)
	r.atStep = func(step string) error {
		if step == "guard" {
			r.started = time.Now().Add(-9*time.Minute - 30*time.Second)
		}
		return nil
	}
	if code := r.main(wiki.NewWiki(), getenv); code != formatExitStaged || !strings.Contains(errs.String(), "stopped: max-time:") {
		t.Errorf("exit %d: %s", code, errs.String())
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
}
