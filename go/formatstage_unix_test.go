//go:build unix

package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatStageAt: the at a journal a cut-off stage left says, which the
// next stage keeps: its first commits' date.
const formatStageAt = "1700000000"

// formatStageRun runs zonewiki format with args, atStep called at each
// step of the stage (nil: none); its exit code, stdout and stderr.
func formatStageRun(t *testing.T, getenv func(string) string, atStep func(string) error, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := formatOptions(args, &out, &errs)
	if r == nil {
		t.Fatalf("%v: exit %d: %s", args, code, errs.String())
	}
	r.atStep = atStep
	code = r.main(wiki.NewWiki(), getenv)
	return code, out.String(), errs.String()
}

// formatStageCutOff writes the journal a stage cut off leaves, at
// formatStageAt.
func formatStageCutOff(t *testing.T, dir string) {
	t.Helper()
	formatFrameWrite(t, dir, ".zone/format-journal.json", `{"from":3,"to":4,"step":"stage","at":`+formatStageAt+`}`)
}

// formatStageSnapshot: every entry under dir, .git and .zone too, by its
// mode and its content (a link's target), but the lock files at the top
// of .zone (the run's own locks) and the folders' times: the wiki byte
// for byte.
func formatStageSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Dir(p) == filepath.Join(dir, ".zone") && strings.HasSuffix(p, ".lock") {
			return nil
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		what := ""
		switch {
		case st.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			what = fmt.Sprintf("%x", sha256.Sum256(b))
		case st.Mode()&fs.ModeSymlink != 0:
			what, _ = os.Readlink(p)
		}
		snap[p] = fmt.Sprint(st.Mode(), " ", what)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// formatStageRepos: each repository in the stage by its key (its folder
// under .zone/format-stage/new), with its first commit's sha, author, date and
// message, as git log says them.
func formatStageRepos(t *testing.T, dir string) map[string][]string {
	t.Helper()
	repos := map[string][]string{}
	top := filepath.Join(dir, ".zone", store.FormatStageDirName, "new")
	err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != ".git" {
			return err
		}
		out, err := exec.Command("git", "-C", filepath.Dir(p), "log", "--format=%H%x00%an <%ae> %cn <%ce>%x00%at %ct%x00%B").Output()
		if err != nil {
			t.Fatalf("git log in %s: %v", p, err)
		}
		key, _ := filepath.Rel(top, filepath.Dir(p))
		repos[filepath.ToSlash(key)] = strings.Split(strings.TrimSpace(string(out)), "\x00")
		return fs.SkipDir
	})
	if err != nil {
		t.Fatal(err)
	}
	return repos
}

// formatStageFiles: the files of the repository of key in the stage, as
// its head has them.
func formatStageFiles(t *testing.T, dir, key string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(dir, ".zone", store.FormatStageDirName, "new", key), "ls-tree", "-r", "--name-only", "HEAD").Output()
	if err != nil {
		t.Fatalf("ls-tree %s: %v", key, err)
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

// formatStageAtVerified: an atStep that hands the stage's repositories,
// once verified, to seen.
func formatStageAtVerified(t *testing.T, dir string, seen func(map[string][]string)) func(string) error {
	return func(step string) error {
		if step == "verified" {
			seen(formatStageRepos(t, dir))
		}
		return nil
	}
}

// Two stages of the same wiki, the second after the first was cut off
// (its journal's at kept), make the same first commits: the same shas.
func TestFormatStageSameShasTwice(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	var runs []map[string][]string
	for range 2 {
		formatStageCutOff(t, dir)
		code, _, errs := formatStageRun(t, getenv, formatStageAtVerified(t, dir, func(r map[string][]string) { runs = append(runs, r) }), "--dry-run")
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errs)
		}
	}
	if len(runs) != 2 || len(runs[0]) != 3 { // main, dev, ~/alice/home
		t.Fatalf("repos %v", runs)
	}
	for key, first := range runs[0] {
		if first[0] != runs[1][key][0] || first[2] != formatStageAt+" "+formatStageAt {
			t.Errorf("%s: %v, then %v", key, first, runs[1][key])
		}
	}
}

// Two spaces with the same files, and two with none, each get a
// repository of their own sha: the key in the message tells them apart.
func TestFormatNoTwoReposShareSha(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	for _, name := range []string{"garden", "empty1", "empty2"} {
		formatFrameSpace(t, dir, name)
	}
	formatFrameWrite(t, dir, "spaces/garden/b.md", "# B\n")
	formatFrameCommit(t, dir)
	var repos map[string][]string
	var devFiles, gardenFiles string
	seen := func(r map[string][]string) {
		repos, devFiles, gardenFiles = r, formatStageFiles(t, dir, "dev"), formatStageFiles(t, dir, "garden")
	}
	if code, _, errs := formatStageRun(t, getenv, formatStageAtVerified(t, dir, seen), "--dry-run"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	shas := map[string]string{}
	for key, r := range repos {
		if other, ok := shas[r[0]]; ok {
			t.Errorf("%s and %s share %s", key, other, r[0])
		}
		shas[r[0]] = key
	}
	if len(repos) != 6 || devFiles != ".gitignore b.md" || devFiles != gardenFiles {
		t.Errorf("repos %v", repos)
	}
}

// A space with no file yet gets its repository: an empty .gitignore its
// one file, its history started as any other's.
func TestFormatEmptySpaceGetsRepo(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameSpace(t, dir, "garden")
	var files, mainFiles string
	at := func(step string) error {
		if step == "verified" {
			files, mainFiles = formatStageFiles(t, dir, "garden"), formatStageFiles(t, dir, "main")
		}
		return nil
	}
	if code, _, errs := formatStageRun(t, getenv, at, "--dry-run"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if files != ".gitignore" || mainFiles != ".gitignore a.md" { // the old top's .gitignore main's; the root's format file in no repo
		t.Errorf("garden %q, main %q", files, mainFiles)
	}
}

// The stage is verified against the old head's files (git ls-tree), not
// its own walk: a file gone from the stage before its repository is made
// stops the run, exit 4, the wiki as it was.
func TestFormatVerifyAgainstLsFiles(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	before := formatStageSnapshot(t, dir)
	at := func(step string) error {
		if step == "repos" {
			return os.Remove(filepath.Join(dir, ".zone", store.FormatStageDirName, "new", "dev", "b.md"))
		}
		return nil
	}
	code, _, errs := formatStageRun(t, getenv, at)
	if code != formatExitStaged || !strings.Contains(errs, "stopped: verify:") || !strings.Contains(errs, "1 missing (dev/b.md)") {
		t.Fatalf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
}

// A stop at each step before the switch (a signal, --max-time, an error)
// removes the stage and the journal and exits 4: the wiki byte for byte as
// it was. With files left uncommitted, P1's commit of them stays, one,
// in Zonewiki's words, the files as they were. A watch file the state
// can't carry over stops it too, said with its word.
func TestFormatStopBeforeSwitchLeavesWikiAsWas(t *testing.T) {
	for _, step := range []string{"leftovers", "journal", "files", "state", "repos", "repo dev", "shas", "last-change", "verify", "verified"} {
		dir, getenv := formatFrameWiki(t)
		before := formatStageSnapshot(t, dir)
		at := func(s string) error {
			if s == step {
				return formatStop("signal", "stopped at %s", s)
			}
			return nil
		}
		code, out, errs := formatStageRun(t, getenv, at, "--json")
		if code != formatExitStaged || !strings.Contains(errs, "stopped: signal: stopped at "+step) || !strings.Contains(out, `"result":"stopped"`) {
			t.Errorf("%s: exit %d: %s %s", step, code, out, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
	dir, getenv := formatFrameWiki(t)
	before := formatStageSnapshot(t, dir)
	if code, _, errs := formatStageRun(t, getenv, nil, "--max-time", "1ns"); code != formatExitStaged || !strings.Contains(errs, "stopped: max-time:") {
		t.Errorf("max-time: exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	formatFrameWrite(t, dir, "left.md", "# Left\n")
	before = formatStageSnapshot(t, dir)
	atFiles := func(s string) error {
		if s == "files" {
			return formatStop("signal", "stopped at %s", s)
		}
		return nil
	}
	if code, out, errs := formatStageRun(t, getenv, atFiles); code != formatExitStaged || !strings.Contains(out+errs, "plus one commit of the files left uncommitted") {
		t.Errorf("leftovers: exit %d: %s %s", code, out, errs)
	}
	after := formatStageSnapshot(t, dir)
	for p, was := range before {
		if !strings.Contains(p, string(filepath.Separator)+".git") && after[p] != was {
			t.Errorf("leftovers: %s changed", p)
		}
	}
	out, err := exec.Command("git", "-C", dir, "log", "--format=%s %an", "-2").Output()
	if err != nil || string(out) != commitwords.SavedBeforeFormat.Say("1")+" Zonewiki\nx T\n" {
		t.Errorf("P1's commit: %q %v", out, err)
	}
	if st, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output(); err != nil || len(st) != 0 {
		t.Errorf("left uncommitted after P1: %q %v", st, err)
	}
	formatFrameWrite(t, dir, ".zone/watch/alice.json", "{not json")
	before = formatStageSnapshot(t, dir)
	if code, _, errs := formatStageRun(t, getenv, nil); code != formatExitStaged || !strings.Contains(errs, "stopped: state:") || !strings.Contains(errs, "watch/alice.json") {
		t.Errorf("a watch file not carried: exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
}

// A wiki an import didn't finish in is part of one: the format stops before
// it switches, in the start's words, and the wiki stays format 3.
func TestFormatStopsOnAnUnfinishedImport(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, store.ImportDirName+"/spaces/dev/late.md", "# Late\n")
	code, _, errs := formatStageRun(t, getenv, nil)
	if code == 0 || !strings.Contains(errs, "an import didn't finish in "+dir) || !strings.Contains(errs, "Run zonewiki import again") {
		t.Errorf("exit %d: %s", code, errs)
	}
	if b, err := os.ReadFile(filepath.Join(dir, store.OldFormatFileName)); err != nil || strings.TrimSpace(string(b)) != "3" {
		t.Errorf("the format file %q (%v), want 3", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main")); !os.IsNotExist(err) {
		t.Errorf("a main/ was laid out (%v)", err)
	}
}

// A dry run stages the whole wiki (each space's repository, the new
// .zone's files, a page's links rewritten), reports and removes the stage
// and its journal: the wiki byte for byte as it was. A real run formats
// it: the same files in place (formatSwitchFormatted).
func TestFormatDryRunStagesAndRemoves(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "a.md", "# A\n\n[[spaces/dev/b]]\n")
	formatFrameWrite(t, dir, ".zone/usage/counts.json", "{}")
	formatFrameCommit(t, dir)
	before := formatStageSnapshot(t, dir)
	var staged map[string]string
	at := func(step string) error {
		if step != "verified" {
			return nil
		}
		staged = map[string]string{}
		for _, rel := range []string{"new/main/a.md", "new/dev/b.md", "state/config", "state/format.lock", "state/format-journal.json", "new/main/.zone-format"} {
			b, err := os.ReadFile(filepath.Join(dir, ".zone", store.FormatStageDirName, filepath.FromSlash(rel)))
			if err == nil {
				staged[rel] = string(b)
			}
		}
		return nil
	}
	code, out, errs := formatStageRun(t, getenv, at, "--dry-run", "--json")
	if code != 0 || !strings.Contains(out, `"result":"dry-run"`) || !strings.Contains(out, `"links_rewritten":1`) {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	if len(staged) != 3 || staged["new/main/a.md"] != "# A\n\n[[/dev/b]]\n" || staged["new/dev/b.md"] != "# B\n" || !strings.Contains(staged["state/config"], "[user alice]") {
		t.Errorf("staged %q", staged)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	code, out, errs = formatStageRun(t, getenv, nil)
	if code != 0 || !strings.Contains(out, "formatted:") {
		t.Errorf("real run: exit %d: %s %s", code, out, errs)
	}
	formatSwitchFormatted(t, dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "main", "a.md")); string(b) != staged["new/main/a.md"] {
		t.Errorf("main/a.md is %q, the stage had %q", b, staged["new/main/a.md"])
	}
}

// Each repository's first commit is Zonewiki's, at the journal's at, and
// its message names its own key alone: no other repository's path.
func TestFormatCommitNamesOnlyItsRepo(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatStageCutOff(t, dir)
	var repos map[string][]string
	if code, _, errs := formatStageRun(t, getenv, formatStageAtVerified(t, dir, func(r map[string][]string) { repos = r }), "--dry-run"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, key := range []string{"main", "dev"} {
		r := repos[key]
		want := commitwords.SpaceHistoryStarted.Say() + "\n\n" + "Zone-Space: " + key
		if len(r) != 4 || r[1] != "Zonewiki <zonewiki@localhost> Zonewiki <zonewiki@localhost>" || r[2] != formatStageAt+" "+formatStageAt || r[3] != want {
			t.Errorf("%s: %q", key, r)
		}
	}
}

// Two old files the plan lays out to one new path stop the stage, exit
// 4, rather than the second silently taking the first's place: a page is
// made with O_EXCL as any other file.
func TestFormatTwoFilesToOnePathStop(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	before := formatStageSnapshot(t, dir)
	at := func(step string) error {
		if step != "files" {
			return nil
		}
		formatFrameWrite(t, filepath.Join(dir, ".zone", store.FormatStageDirName, "new"), "dev/b.md", "# Another B\n")
		return nil
	}
	code, _, errs := formatStageRun(t, getenv, at)
	if code != formatExitStaged || !strings.Contains(errs, "stopped: stage: spaces/dev/b.md can't be staged") {
		t.Fatalf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
}

// P1 writes the exclude rules before it commits what was left, as the
// start does: .zone's files (the settings' password hashes) never go
// into the history (the archive's), its .gitignore line and the exclude
// both gone.
func TestFormatLeftoversKeepStateOut(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, ".gitignore", "")
	formatFrameWrite(t, dir, ".git/info/exclude", "")
	code, _, errs := formatStageRun(t, getenv, nil)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	out, err := exec.Command("git", "--git-dir", filepath.Join(dir, ".zone", formatSwitchArchive[len(".zone/"):], "git"), "ls-tree", "-r", "--name-only", "HEAD").Output()
	if err != nil || strings.Contains(string(out), ".zone/") || !strings.Contains(string(out), ".gitignore") {
		t.Errorf("the head holds %q (%v)", out, err)
	}
}

// Where the exclude rules aren't written (.git a gitdir file, which
// history.ExcludeState leaves alone, as root too) and .gitignore lacks
// .zone, P1 stops before it commits: .zone's files left uncommitted are
// never taken into the history, a dry run stops the same, and the head
// is the one before.
func TestFormatLeftoversStateRefused(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, ".gitignore", "")
	gitdir := filepath.Join(t.TempDir(), "git")
	if err := os.Rename(filepath.Join(dir, ".git"), gitdir); err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, ".git", "gitdir: "+gitdir+"\n")
	formatFrameWrite(t, gitdir, "info/exclude", "")
	head := func() string {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	was := head()
	for _, args := range [][]string{{"--dry-run"}, nil} {
		code, _, errs := formatStageRun(t, getenv, nil, args...)
		if code != formatExitStaged || !strings.Contains(errs, "stopped: state:") || !strings.Contains(errs, ".zone/") {
			t.Errorf("%v: exit %d: %s", args, code, errs)
		}
		if now := head(); now != was {
			t.Errorf("%v: the head moved: %s", args, now)
		}
	}
}

// formatStageSignalEnv: where the test binary, run again by
// TestFormatSignalBeforeSwitchLeavesWikiAsWas, finds its wiki and step.
const formatStageSignalEnv = "ZONE_FORMAT_SIGNAL_TEST"

// A real SIGTERM or SIGHUP partway through the stage (the format the
// test binary again, held at a step) removes the stage and the journal,
// exits 4 and says so: the wiki byte for byte as it was. A SIGHUP the
// run was started with ignored (nohup) doesn't stop it: it formats.
func TestFormatSignalBeforeSwitchLeavesWikiAsWas(t *testing.T) {
	if env := os.Getenv(formatStageSignalEnv); env != "" {
		dir, step, _ := strings.Cut(env, "\n")
		step, nohup := strings.CutSuffix(step, "\nnohup")
		hold := time.Minute
		if nohup {
			signal.Ignore(syscall.SIGHUP)
			hold = time.Second // the SIGHUP's time to stop it, were it caught
		}
		getenv := func(k string) string {
			if k == "ZONE_DATA" {
				return dir
			}
			return ""
		}
		r, _ := formatOptions(nil, io.Discard, os.Stderr) // the signal's words where the test reads them
		r.atStep = func(s string) error {
			if s == step {
				fmt.Println("at", s)
				time.Sleep(hold)
			}
			return nil
		}
		if code := r.main(wiki.NewWiki(), getenv); !nohup || code != 0 {
			t.Fatalf("not stopped: exit %d", code)
		}
		return
	}
	for _, c := range []struct {
		step  string
		sig   syscall.Signal
		nohup bool
	}{{"repos", syscall.SIGTERM, false}, {"state", syscall.SIGTERM, false}, {"verified", syscall.SIGHUP, false}, {"verified", syscall.SIGHUP, true}} {
		dir, _ := formatFrameWiki(t)
		formatFrameWrite(t, dir, ".zone/usage/counts.json", "{}")
		before := formatStageSnapshot(t, dir)
		cmd := exec.Command(os.Args[0], "-test.run=^TestFormatSignalBeforeSwitchLeavesWikiAsWas$")
		env := formatStageSignalEnv + "=" + dir + "\n" + c.step
		if c.nohup {
			env += "\nnohup"
		}
		cmd.Env = append(os.Environ(), env)
		var errs bytes.Buffer
		cmd.Stderr = &errs
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(out).ReadString('\n')
		if line != "at "+c.step+"\n" {
			_ = cmd.Process.Kill()
			t.Fatalf("%s: the run didn't reach its step: %q %s", c.step, line, errs.String())
		}
		if _, err := os.Stat(filepath.Join(dir, ".zone", store.FormatStageDirName, "new", "dev")); err != nil {
			t.Errorf("%s: no stage to remove: %v", c.step, err)
		}
		_ = cmd.Process.Signal(c.sig)
		err = cmd.Wait()
		if c.nohup {
			if err != nil {
				t.Errorf("nohup: ended %v: %s", err, errs.String())
			}
			formatSwitchFormatted(t, dir)
			continue
		}
		if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != formatExitStaged || !strings.Contains(errs.String(), "stopped: signal: the format was stopped before the switch: the stage is removed, the wiki is as it was") {
			t.Errorf("%s: ended %v: %s", c.step, err, errs.String())
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
}

// A task file's texts and a registry's pins are staged as the new layout
// reads them (reformat.TasksFile), each in its space's repository: a
// task's notes link to its own space's page from that space's top, a pin
// of a renamed space's list names it by its new name.
func TestFormatStageRewritesTasksAndRegistries(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "spaces/dev/_tasks/tasks.json", `[{"id":"t1","title":"T","description":"see [[spaces/dev/b]]"}]`)
	formatFrameWrite(t, dir, "_tasks/lists.json", `{"lists": [], "pinned": ["dev/todo"]}`)
	formatFrameCommit(t, dir)
	staged := map[string]string{}
	atStep := func(step string) error {
		if step == "verified" {
			for _, rel := range []string{"tools/_tasks/tasks.json", "main/_tasks/lists.json"} {
				b, err := os.ReadFile(filepath.Join(dir, ".zone", store.FormatStageDirName, "new", filepath.FromSlash(rel)))
				if err != nil {
					t.Error(err)
				}
				staged[rel] = string(b)
			}
		}
		return nil
	}
	if code, _, errs := formatStageRun(t, getenv, atStep, "--dry-run", "--rename", "dev=tools"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if got := staged["tools/_tasks/tasks.json"]; !strings.Contains(got, `"see [[b]]"`) {
		t.Errorf("the staged task file: %s", got)
	}
	if got := staged["main/_tasks/lists.json"]; !strings.Contains(got, `"tools/todo"`) || strings.Contains(got, `"dev/todo"`) {
		t.Errorf("the staged registry: %s", got)
	}
}

// Under umask 022, and under 077 (which only a chmod after the create
// widens back), the stage's new .zone keeps each copied file's and
// folder's mode exactly, as the live wiki left it: its secrets (config,
// grants, the spaces' member lists, secret_key) owner-only, a narrower
// file narrow, usage/counts.json one a host may read, state/ as .zone.
// A file State writes (a watch file, a draft re-keyed to its page's new
// name, its new folders) is owner-only.
func TestFormatStageStateModes(t *testing.T) {
	for _, umask := range []int{0o022, 0o077} {
		t.Run(fmt.Sprintf("umask %03o", umask), func(t *testing.T) { formatStageStateModesUnder(t, umask) })
	}
}

// formatStageStateModesUnder: TestFormatStageStateModes, the live wiki
// made under umask 022 and the format run under umask.
func formatStageStateModesUnder(t *testing.T, umask int) {
	defer syscall.Umask(syscall.Umask(0o022))
	dir, getenv := formatFrameWiki(t)
	for rel, text := range map[string]string{"grants": "{}", "secret_key": "key", "removed-users": "bob\n", "usage/counts.json": "{}",
		"drafts/alice/spaces/dev/b.json": `{"content":"unsaved","at":"` + time.Now().UTC().Format(time.RFC3339) + `"}`, "watch/alice.json": `{"watch": {"spaces/dev/b": 1}}`} {
		formatFrameWrite(t, dir, ".zone/"+rel, text)
	}
	for rel, mode := range map[string]fs.FileMode{"grants": 0o600, "secret_key": 0o600, "removed-users": 0o400, "usage/counts.json": 0o644,
		"drafts": 0o700, "drafts/alice": 0o700, "drafts/alice/spaces": 0o700, "drafts/alice/spaces/dev": 0o700, "drafts/alice/spaces/dev/b.json": 0o600} {
		if err := os.Chmod(filepath.Join(dir, ".zone", filepath.FromSlash(rel)), mode); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]fs.FileMode{}
	for _, rel := range []string{".", "config", "spaces", "spaces/dev", "grants", "secret_key", "removed-users", "usage", "usage/counts.json", "watch",
		"drafts", "drafts/alice"} {
		st, err := os.Stat(filepath.Join(dir, ".zone", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		want[rel] = st.Mode()
	}
	if want["config"] != 0o600 || want["spaces/dev"] != 0o600 || want["usage/counts.json"] != 0o644 || want["."] != fs.ModeDir|0o755 {
		t.Fatalf("the live wiki's modes: %v", want)
	}
	want["watch/alice.json"] = 0o600                                                    // State writes it, from a 0o644 one
	want["drafts/alice/dev"], want["drafts/alice/dev/b.json"] = fs.ModeDir|0o700, 0o600 // re-keyed by State
	state := filepath.Join(dir, ".zone", store.FormatStageDirName, "state")
	got := map[string]fs.FileMode{}
	atStep := func(step string) error {
		if step == "verified" {
			for rel := range want {
				if st, err := os.Stat(filepath.Join(state, filepath.FromSlash(rel))); err != nil {
					t.Error(err)
				} else {
					got[rel] = st.Mode()
				}
			}
		}
		return nil
	}
	syscall.Umask(umask)
	code, _, errs := formatStageRun(t, getenv, atStep, "--dry-run")
	syscall.Umask(0o022)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for rel, mode := range want {
		if got[rel] != mode {
			t.Errorf("%s: %v, want %v", rel, got[rel], mode)
		}
	}
}

// A folder of the old .zone whose every file goes to the archive alone
// or under a new name (a draft re-keyed: drafts/alice/spaces/dev/b.json
// to drafts/alice/dev/b.json) is left out of the stage's new .zone,
// rather than kept empty; a folder empty in the old .zone too stays.
func TestFormatStageLeavesNoFolderArchivedEmpty(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, ".zone/drafts/alice/spaces/dev/b.json", `{"content":"unsaved","at":"`+time.Now().UTC().Format(time.RFC3339)+`"}`)
	if err := os.MkdirAll(filepath.Join(dir, ".zone/empty/inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, ".zone", store.FormatStageDirName, "state")
	atStep := func(step string) error {
		if step != "verified" {
			return nil
		}
		for rel, there := range map[string]bool{"drafts/alice/dev/b.json": true, "drafts/alice/spaces": false, "empty/inner": true} {
			if _, err := os.Lstat(filepath.Join(state, filepath.FromSlash(rel))); (err == nil) != there {
				t.Errorf("%s: there %v, want %v (%v)", rel, err == nil, there, err)
			}
		}
		return nil
	}
	if code, _, errs := formatStageRun(t, getenv, atStep, "--dry-run"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

// Before the switch every file and folder of the stage is synced, once it
// is whole, where the wiki syncs what it writes: a repository's HEAD,
// config, refs and objects, which git leaves unsynced, and the last-change
// table among them.
func TestFormatSyncsTheWholeStage(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	stage := filepath.Join(dir, ".zone", store.FormatStageDirName)
	synced := map[string]int{}
	n := 0
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	atomicfile.SyncFile = func(f *os.File) error {
		n++
		synced[f.Name()] = n
		return nil
	}
	seen := 0
	var unsynced []string
	code, _, errs := formatStageRun(t, getenv, func(step string) error {
		switch step {
		case "verified":
			clear(synced)
		case "guard":
			return filepath.WalkDir(stage, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.Type()&fs.ModeSymlink != 0 {
					return err
				}
				seen++
				if synced[p] == 0 {
					rel, _ := filepath.Rel(stage, p)
					unsynced = append(unsynced, rel)
				}
				if synced[p] > synced[filepath.Dir(p)] && !d.IsDir() {
					t.Errorf("%s is synced after its folder", p)
				}
				return nil
			})
		}
		return nil
	})
	if code != 0 || seen == 0 {
		t.Fatalf("exit %d, %d seen: %s", code, seen, errs)
	}
	if len(unsynced) > 0 {
		t.Errorf("%d not synced before the switch: %s", len(unsynced), strings.Join(unsynced, " "))
	}
}

// A file git tracks is in its space's first commit though .gitignore
// names it; one git ignores and doesn't track, beside it, comes into no
// space and stays in the archive.
func TestFormatTakesATrackedFileGitIgnores(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, ".gitignore", ".zone/\n*.mp4\n")
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, "big.mp4", "BIG")
	formatFrameGit(t, dir, "add", "-f", "big.mp4")
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, "other.mp4", "OTHER")
	if code, _, errs := formatStageRun(t, getenv, nil, "--dry-run"); code != 0 {
		t.Fatalf("dry run: exit %d: %s", code, errs)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	out, err := exec.Command("git", "-C", filepath.Join(dir, "main"), "ls-files").Output()
	if err != nil || string(out) != ".gitignore\na.md\nbig.mp4\n" {
		t.Errorf("main's files %q (%v)", out, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "main/other.mp4")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the untracked file in main: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, formatSwitchArchive, "tree/other.mp4")); err != nil || string(b) != "OTHER" {
		t.Errorf("the untracked file in the archive: %q (%v)", b, err)
	}
}

// A link that leads out of its space once each has its own folder is
// named in the summary (the first formatShownMax, the rest counted) and
// copied as it is; one that stays in its space isn't named.
func TestFormatNamesLinksOutOfTheirSpace(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "_assets/x.png", "X")
	for i := range formatShownMax + 2 {
		if err := os.Symlink("../../_assets/x.png", filepath.Join(dir, "spaces/dev", "l"+strconv.Itoa(100+i)+".png")); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Symlink("b.md", filepath.Join(dir, "spaces/dev/in.md")), os.Symlink("_assets/x.png", filepath.Join(dir, "y.png"))); err != nil {
		t.Fatal(err)
	}
	formatFrameCommit(t, dir)
	code, out, errs := formatStageRun(t, getenv, nil, "--dry-run", "--json")
	s := formatSummary{formatCounts: &formatCounts{}}
	if err := json.Unmarshal([]byte(out), &s); err != nil || code != 0 || s.LinksOut != formatShownMax+2 || len(s.LinksOutNamed) != formatShownMax || s.LinksOutNamed[0] != "spaces/dev/l100.png" {
		t.Errorf("exit %d (%v): %s %s", code, err, out, errs)
	}
	code, out, errs = formatStageRun(t, getenv, nil)
	if code != 0 || !strings.Contains(out, "spaces/dev/l100.png is a link that") || !strings.Contains(out, "and 2 more links that") ||
		strings.Contains(out, "l120.png") || strings.Contains(out, "in.md") || strings.Contains(out, "y.png is") {
		t.Errorf("exit %d: %s %s", code, out, errs)
	}
	if to, err := os.Readlink(filepath.Join(dir, "dev/l100.png")); err != nil || to != "../../_assets/x.png" {
		t.Errorf("the link leads to %q (%v)", to, err)
	}
}
