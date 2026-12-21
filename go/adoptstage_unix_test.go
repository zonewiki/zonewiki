//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	"zonewiki/internal/reformat"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptStageSnapshot: every entry of dir, .git's too, with its kind,
// mode, size, mtime and bytes: what a stage must leave as it was.
func adoptStageSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		entry := fmt.Sprintf("%v %d %d", fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			entry += " " + string(b)
		}
		snap[p] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// adoptStageLeftNothing fails where a stage or adopt's journal is left
// in the wiki at dir.
func adoptStageLeftNothing(t *testing.T, dir string) {
	t.Helper()
	for _, p := range []string{adopt.JournalPath(dir), filepath.Join(store.StateDirIn(dir), "adopt", "1"), adopt.StageDir(dir, 2)} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is left: %v", p, err)
		}
	}
}

// adoptStageRun runs zonewiki space adopt with args, atStep called at
// each step of the stage: its exit code, stdout and stderr.
func adoptStageRun(t *testing.T, getenv func(string) string, atStep func(string) error, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := adoptOptions(args, &out, &errs)
	if r == nil {
		t.Fatalf("%v: exit %d: %s", args, code, errs.String())
	}
	r.atStep = atStep
	code = r.main(wiki.NewWiki(), getenv)
	return code, out.String(), errs.String()
}

// adoptStageSummary: the --json summary out says.
func adoptStageSummary(t *testing.T, out string) adoptSummary {
	t.Helper()
	var s adoptSummary
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("summary %q: %v", out, err)
	}
	return s
}

// TestAdoptStageLeavesFolder: a dry run stages and commits, then
// leaves the folder byte for byte and mtime for mtime as it was, and no
// stage or journal behind.
func TestAdoptStageLeavesFolder(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	if code, out, errs := adoptFrameRun(getenv, "dev", "--dry-run"); code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	if after := adoptStageSnapshot(t, filepath.Join(dir, "dev")); !mapsEqual(before, after) {
		t.Error("the stage changed the folder")
	}
	adoptStageLeftNothing(t, dir)
}

// mapsEqual: a and b hold the same keys and values.
func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// TestAdoptStageSameSha: a stage cut off before (its journal at stage,
// for the same key) is removed and staged again at its date under a
// new number (a git the cut-off run left can't write into it), so twice
// the same date gives the same sha of Zonewiki's commit; a stage of
// another key is refused.
func TestAdoptStageSameSha(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	cutOff := func(key string) {
		t.Helper()
		j := adopt.Journal{Key: key, Folder: key, N: 1, Step: adopt.JournalStage, At: 1700000000, Branch: "main"}
		if err := errors.Join(os.MkdirAll(adopt.StageDir(dir, 1), 0o700), adopt.WriteJournal(dir, j)); err != nil {
			t.Fatal(err)
		}
	}
	var shas []string
	for range 2 {
		cutOff("dev")
		var date []byte
		code, out, errs := adoptStageRun(t, getenv, func(step string) error {
			var err error
			if step == "staged" {
				date, err = exec.Command("git", "-C", filepath.Join(adopt.StageDir(dir, 2), "repo"), "log", "-1", "--format=%at %ct").Output()
			}
			return err
		}, "dev", "--dry-run", "--json")
		if code != 0 || string(date) != "1700000000 1700000000\n" {
			t.Fatalf("adopt: %d %s %s, dated %q", code, out, errs, date)
		}
		shas = append(shas, adoptStageSummary(t, out).Adopted)
		adoptStageLeftNothing(t, dir)
	}
	if shas[0] != shas[1] || len(shas[0]) != 40 {
		t.Errorf("two stages at one date: %v, want one sha", shas)
	}
	cutOff("garden")
	if code, _, errs := adoptFrameRun(getenv, "dev", "--dry-run"); code != 3 || !strings.Contains(errs, "refused: format: an adopt of garden was cut off") {
		t.Errorf("adopt beside another's stage: %d %s", code, errs)
	}
}

// TestAdoptStageConfigOnlyZonewiki: the staged repository's config holds
// only what git init and Zonewiki wrote (no remote, no hooks folder, no
// template), whatever the folder's; Zonewiki's commit is on the
// folder's head, by Zonewiki, its key in the trailer.
func TestAdoptStageConfigOnlyZonewiki(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	var config, hooks, log string
	at := func(step string) error {
		if step == "staged" {
			repo := filepath.Join(adopt.StageDir(dir, 1), "repo")
			out, err := exec.Command("git", "--git-dir="+filepath.Join(repo, ".git"), "config", "--local", "--name-only", "--list").Output()
			config = string(out)
			_, herr := os.Lstat(filepath.Join(repo, ".git", "hooks"))
			hooks = fmt.Sprint(herr)
			lout, _ := exec.Command("git", "--git-dir="+filepath.Join(repo, ".git"), "log", "--format=%an <%ae>%n%B%n%P", "-1").Output()
			log = string(lout)
			return err
		}
		return nil
	}
	if code, out, errs := adoptStageRun(t, getenv, at, "dev", "--dry-run"); code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	for key := range strings.FieldsSeq(config) {
		if !slices.Contains([]string{"core.repositoryformatversion", "core.filemode", "core.bare", "core.logallrefupdates", "core.ignorecase",
			"core.precomposeunicode", "core.symlinks", "core.autocrlf", "user.email", "user.name"}, key) {
			t.Errorf("the staged config holds %s", key)
		}
	}
	if !strings.Contains(config, "core.autocrlf") || !strings.Contains(hooks, "no such file") {
		t.Errorf("staged config %q, hooks folder %s", config, hooks)
	}
	if !strings.HasPrefix(log, "Zonewiki <zonewiki@localhost>\nAdopt this folder as a space\n\nZone-Space: dev\n") {
		t.Errorf("Zonewiki's commit: %q", log)
	}
}

// TestAdoptStageNeverRunsFolderConfig: the folder's hooks (.git/hooks
// and a core.hooksPath), fsmonitor, a filter and an include, and the
// host's init.templateDir with hooks, each writing a marker: a stage
// (run past A1, whose config row would refuse the folder's keys) leaves
// no marker. And no git opens the folder's repository at all: its
// config names an extension no git knows, so any git that opens it
// fails and the stage stops. A hook named by config
// (hook.<name>.command) is 8a2's.
func TestAdoptStageNeverRunsFolderConfig(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	head, headErr := exec.Command("git", "-C", filepath.Join(dir, "dev"), "rev-parse", "HEAD").Output()
	marks := t.TempDir()
	hook := func(name string) string { return "#!/bin/sh\ntouch " + filepath.Join(marks, name) + "\n" }
	host := t.TempDir()
	for rel, text := range map[string]string{
		"dev/.git/hooks/pre-commit": hook("pre-commit"), "dev/.git/hooks/post-commit": hook("post-commit"),
		"dev/.git/hooks/post-checkout": hook("post-checkout"), "dev/.git/hooks/reference-transaction": hook("ref"),
		"dev/.git/info/attributes": "* filter=x\n", "dev/.git/extra.config": "[core]\n\tfsmonitor = " + filepath.Join(host, "fsmonitor") + "\n",
	} {
		formatFrameWrite(t, dir, rel, text)
	}
	for rel, text := range map[string]string{
		"hooks/pre-commit": hook("pre-commit-host"), "templates/hooks/post-commit": hook("template-post-commit"),
		"templates/hooks/pre-commit": hook("template-pre-commit"), "templates/hooks/post-checkout": hook("template-post-checkout"),
		"fsmonitor": hook("fsmonitor"), "clean": hook("clean"),
		"gitconfig": "[init]\n\ttemplateDir = " + filepath.Join(host, "templates") + "\n",
	} {
		formatFrameWrite(t, host, rel, text)
	}
	for _, p := range []string{"dev/.git/hooks/pre-commit", "dev/.git/hooks/post-commit", "dev/.git/hooks/post-checkout", "dev/.git/hooks/reference-transaction"} {
		if err := os.Chmod(filepath.Join(dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"hooks/pre-commit", "templates/hooks/post-commit", "templates/hooks/pre-commit", "templates/hooks/post-checkout", "fsmonitor", "clean"} {
		if err := os.Chmod(filepath.Join(host, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	formatFrameWrite(t, dir, "dev/.git/config", "[core]\n\trepositoryformatversion = 1\n\tbare = false\n\thooksPath = "+filepath.Join(host, "hooks")+
		"\n\tfsmonitor = "+filepath.Join(host, "fsmonitor")+"\n[filter \"x\"]\n\tclean = "+filepath.Join(host, "clean")+"\n\tsmudge = "+filepath.Join(host, "clean")+
		"\n[include]\n\tpath = extra.config\n[extensions]\n\tzonewikiNever = true\n")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(host, "gitconfig"))
	var out, errs bytes.Buffer
	r, _ := adoptOptions([]string{"dev", "--dry-run"}, &out, &errs)
	r.started, r.data = time.Now(), getenv("ZONE_DATA")
	found, refused := adopt.Check(r.data, filepath.Join(r.data, "dev"))
	if !slices.ContainsFunc(refused, func(f reformat.Refusal) bool { return f.Word == "config" }) {
		t.Fatalf("A1 doesn't refuse the folder's config: %v", refused)
	}
	if err := exec.Command("git", "-C", filepath.Join(r.data, "dev"), "rev-parse", "HEAD").Run(); err == nil {
		t.Fatal("git opens the folder's repository despite its unknown extension")
	}
	r.found, r.key = found, "dev"
	r.found.Branch, r.found.Head = "main", strings.TrimSpace(string(head)) // what A1 found had it passed
	if err := errors.Join(headErr, r.newJournal(nil)); err != nil {
		t.Fatal(err)
	}
	if code := r.stageMain(); code != 0 {
		t.Fatalf("stage: %d %s %s", code, out.String(), errs.String())
	}
	if left, _ := os.ReadDir(marks); len(left) > 0 {
		t.Errorf("the stage ran the folder's or the host's commands: %v", left)
	}
}

// TestAdoptStageRefusals: one case a row of design-8 4.2, each refused
// with its word (exit 3), and the stage removed. The tree, special and
// submodules rows are asked of the history's head, which the folder's
// files (removed here) no longer show.
func TestAdoptStageRefusals(t *testing.T) {
	cases := map[string]struct {
		word string
		make func(t *testing.T, dev string)
	}{
		"a gitlink": {"submodules", func(t *testing.T, dev string) {
			formatFrameGit(t, dev, "update-index", "--add", "--cacheinfo", "160000,"+adoptFrameCommit+",sub")
			formatFrameGit(t, dev, "commit", "-q", "-m", "sub")
		}},
		"a symlink": {"special", func(t *testing.T, dev string) {
			adoptStageCommitGone(t, dev, func(p string) error { return os.Symlink("page.md", p) }, "link.md")
		}},
		"the tasks' folder": {"tree", func(t *testing.T, dev string) {
			adoptStageCommitGone(t, dev, func(p string) error { return os.WriteFile(p, nil, 0o666) }, "_TASKS")
		}},
		"case twins": {"collision", func(t *testing.T, dev string) {
			formatFrameWrite(t, dev, "Notes/a.md", "a\n")
			formatFrameWrite(t, dev, "notes/b.md", "b\n")
			formatFrameCommit(t, dev)
		}},
		"an lfs filter": {"filters", func(t *testing.T, dev string) {
			formatFrameWrite(t, dev, "media/.gitattributes", "*.bin filter=lfs diff=lfs\n")
			formatFrameCommit(t, dev)
		}},
		"a zone author": {"authors", func(t *testing.T, dev string) {
			formatFrameWrite(t, dev, "b.md", "b\n")
			formatFrameGit(t, dev, "add", "-A")
			formatFrameGit(t, dev, "commit", "-q", "-m", "b", "--author", "alice <alice@zone>")
			formatFrameWrite(t, dev, "c.md", "c\n")
			formatFrameCommit(t, dev)
		}},
		"a damaged object": {"git", func(t *testing.T, dev string) {
			formatFrameWrite(t, dev, "d.md", "damaged\n")
			formatFrameCommit(t, dev)
			out, err := exec.Command("git", "-C", dev, "rev-parse", "HEAD:d.md").Output()
			id := strings.TrimSpace(string(out))
			p := filepath.Join(dev, ".git", "objects", id[:2], id[2:])
			if err := errors.Join(err, os.Chmod(p, 0o644), os.WriteFile(p, []byte("x\x9cnot zlib"), 0o444)); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, getenv := adoptFrameWiki(t)
			c.make(t, filepath.Join(dir, "dev"))
			code, _, errs := adoptFrameRun(getenv, "dev", "--dry-run")
			if code != 3 || !slices.Contains(adoptFrameRefused(errs), c.word) {
				t.Errorf("adopt: %d %s, want refused %s", code, errs, c.word)
			}
			adoptStageLeftNothing(t, dir)
		})
	}
}

// adoptStageCommitGone: the entry rel, made by make in the repository
// dev, committed and then removed from the folder (kept in the head).
func adoptStageCommitGone(t *testing.T, dev string, make func(p string) error, rel string) {
	t.Helper()
	p := filepath.Join(dev, rel)
	if err := make(p); err != nil {
		t.Fatal(err)
	}
	formatFrameCommit(t, dev)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
}

// TestAdoptStageStopLeavesFolder: a stop at each step of the stage
// (exit 4) removes the stage and the journal and leaves the folder as it
// was; a run after it passes. (The kill at each point, which leaves the
// stage for the next run, is the fault build's
// TestAdoptKillLoopLeavesFolder.)
func TestAdoptStageStopLeavesFolder(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	for _, step := range []string{"journal", "stage", "skeleton", "init", "fetch", "checks", "checkout", "commit", "staged"} {
		code, _, errs := adoptStageRun(t, getenv, func(s string) error {
			if s == step {
				return errors.New("a test stops it")
			}
			return nil
		}, "dev", "--dry-run")
		if code != formatExitStaged || !strings.Contains(errs, "stopped: a test stops it: the stage is removed, the folder as it was") {
			t.Errorf("stopped at %s: %d %s", step, code, errs)
		}
		adoptStageLeftNothing(t, dir)
		if after := adoptStageSnapshot(t, filepath.Join(dir, "dev")); !mapsEqual(before, after) {
			t.Errorf("stopped at %s: the folder changed", step)
		}
	}
	if code, out, errs := adoptFrameRun(getenv, "dev", "--dry-run"); code != 0 {
		t.Errorf("after the stops: %d %s %s", code, out, errs)
	}
}

// TestAdoptAbortRemovesStage: --abort of an adopt cut off in its stage
// removes the stage and the journal (exit 0) and leaves the folder.
func TestAdoptAbortRemovesStage(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	var j adopt.Journal
	code, _, errs := adoptStageRun(t, getenv, func(s string) error {
		if s == "checks" {
			var err error
			j, _, err = adopt.ReadJournal(dir)
			return err
		}
		return nil
	}, "dev", "--dry-run")
	if code != 0 || j.Key != "dev" {
		t.Fatalf("adopt: %d %s %v", code, errs, j)
	}
	if err := errors.Join(adopt.WriteJournal(dir, j), os.MkdirAll(filepath.Join(adopt.StageDir(dir, j.N), "repo"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := adoptFrameRun(getenv, "--abort"); code != 0 || !strings.Contains(out, "removed") {
		t.Errorf("--abort: %d %s %s", code, out, errs)
	}
	adoptStageLeftNothing(t, dir)
}

// adoptSignalEnv: where the test binary, run again by
// TestAdoptSignalBeforeSwitch, finds the wiki whose stage it signals.
const adoptSignalEnv = "ZONE_ADOPT_SIGNAL_DIR"

// TestAdoptSignalBeforeSwitch: a SIGTERM during the stage (its fetch)
// ends the run with exit 4, the stage and journal removed and the
// folder as it was.
func TestAdoptSignalBeforeSwitch(t *testing.T) {
	if dir := os.Getenv(adoptSignalEnv); dir != "" {
		getenv := func(k string) string {
			if k == "ZONE_DATA" {
				return dir
			}
			return ""
		}
		code, _, _ := adoptStageRun(t, getenv, func(s string) error {
			if s == "fetch" {
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
				time.Sleep(10 * time.Second)
			}
			return nil
		}, "dev", "--dry-run")
		os.Exit(100 + code) // not reached where the signal ends the run
	}
	dir, _ := adoptFrameWiki(t)
	before := adoptStageSnapshot(t, filepath.Join(dir, "dev"))
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptSignalBeforeSwitch$", "-test.count=1")
	cmd.Env = append(os.Environ(), adoptSignalEnv+"="+dir)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != formatExitStaged {
		t.Fatalf("signalled: %v %s", err, errs.String())
	}
	adoptStageLeftNothing(t, dir)
	if after := adoptStageSnapshot(t, filepath.Join(dir, "dev")); !mapsEqual(before, after) {
		t.Error("the signal's stop changed the folder")
	}
}

// TestAdoptAndFormatExcludeEachOther: a format refuses while an adopt
// holds adopt's lock (its stage open); a format holds that lock at every
// step it runs, so an adopt then is refused.
func TestAdoptAndFormatExcludeEachOther(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	unlock, err := store.LockFileNow(adopt.LockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	code, _, errs := formatStageRun(t, getenv, nil, "--dry-run")
	unlock()
	if code != formatExitRefused || !strings.Contains(errs, "refused: running: an adopt runs") {
		t.Errorf("format beside an adopt: %d %s", code, errs)
	}
	steps := 0
	code, out, errs := formatStageRun(t, getenv, func(step string) error {
		steps++
		if _, err := store.LockFileNow(adopt.LockPath(dir)); !errors.Is(err, store.ErrLockTaken) {
			t.Errorf("at the format's %s adopt's lock: %v, want taken", step, err)
		}
		if code, _, errs := adoptFrameRun(getenv, "--status"); code != formatExitRefused {
			t.Errorf("adopt at the format's %s: %d %s, want refused", step, code, errs)
		}
		return nil
	}, "--dry-run")
	if code != 0 || steps == 0 {
		t.Fatalf("format: %d (%d steps) %s %s", code, steps, out, errs)
	}
}
