//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// formatStillRead: the file rel of dir, "" where it isn't there.
func formatStillRead(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// The new .zone is in the stage before any repository is made, naming
// the old history's commits (a watch file's seen, the tasks-checked
// mark), as the wiki on the stage could be opened then; once the
// repositories are made both name each space's first commit, and so in
// the formatted wiki.
func TestFormatStateBeforeRepos(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, ".zone/watch/alice.json", `{"watch": {}, "seen": {"spaces/dev/b": {"at": 11, "sha": "o2"}}}`)
	formatFrameWrite(t, dir, ".zone/tasks-checked", "2 users=true head="+string(head))
	seen := func(rel string) shared.SeenAt {
		var w shared.Watched
		if err := json.Unmarshal([]byte(formatStillRead(t, dir, rel)), &w); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
		return w.Seen["dev/b"]
	}
	stage := ".zone/" + store.FormatStageDirName
	var first string
	at := func(step string) error {
		switch step {
		case "repos":
			if n := len(formatStageRepos(t, dir)); n != 0 {
				t.Errorf("%d repositories before the step that makes them", n)
			}
			if got := seen(stage + "/state/watch/alice.json"); got != (shared.SeenAt{At: 11, Sha: "o2"}) {
				t.Errorf("seen before the repositories %+v, want the old commit", got)
			}
			if got := formatStillRead(t, dir, stage+"/state/tasks-checked"); got != "2 users=true head="+string(head) {
				t.Errorf("tasks-checked before the repositories %q, want the old head's", got)
			}
		case "verified":
			repos := formatStageRepos(t, dir)
			first = repos["dev"][0]
			if got := formatStillRead(t, dir, stage+"/state/tasks-checked"); !strings.Contains(got, first+"@dev\n") || !strings.Contains(got, repos["main"][0]+"@main\n") {
				t.Errorf("tasks-checked %q, want each first commit", got)
			}
		}
		return nil
	}
	if code, _, errs := formatStageRun(t, getenv, at); code != 0 || first == "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if got := seen(".zone/watch/alice.json"); got != (shared.SeenAt{At: 11, Sha: first}) {
		t.Errorf("seen %+v, want dev's first commit %s", got, first)
	}
}

// The stage's files are checked against the old head's before a
// repository is made of them: one gone and one more stop the run there.
func TestFormatStageFilesCheckedBeforeRepos(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	before := formatStageSnapshot(t, dir)
	at := func(step string) error {
		switch step {
		case "state":
			dev := filepath.Join(dir, ".zone", store.FormatStageDirName, "new", "dev")
			return errors.Join(os.Remove(filepath.Join(dev, "b.md")), os.WriteFile(filepath.Join(dev, "c.md"), nil, 0o666))
		case "repos":
			t.Error("the repositories begun on a stage that doesn't hold the old head's files")
		}
		return nil
	}
	code, _, errs := formatStageRun(t, getenv, at)
	if code != formatExitStaged || !strings.Contains(errs, "stopped: verify: ") || !strings.Contains(errs, "1 missing (dev/b.md), 1 more (dev/c.md)") {
		t.Fatalf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
}

// A file git ignores is in no space's repository: the dry run and the
// run name it (the first formatShownMax, the rest counted), never what is
// in .zone, and the run leaves it in the archive's tree.
func TestFormatSaysIgnoredFiles(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, ".gitignore", ".zone/\n*.mp4\n")
	formatFrameCommit(t, dir)
	const more = 3
	for i := range formatShownMax + more {
		formatFrameWrite(t, dir, "_assets/v"+strconv.Itoa(100+i)+".mp4", "V")
	}
	for _, args := range [][]string{{"--dry-run"}, {"--dry-run", "--json"}, nil} {
		code, out, errs := formatStageRun(t, getenv, nil, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errs)
		}
		if len(args) == 2 {
			var s formatSummary
			if err := json.Unmarshal([]byte(out), &s); err != nil || s.Ignored != formatShownMax+more || len(s.IgnoredNamed) != formatShownMax || s.IgnoredNamed[0] != "_assets/v100.mp4" {
				t.Errorf("--json: %d ignored, named %v (%v)", s.Ignored, s.IgnoredNamed, err)
			}
			continue
		}
		if !strings.Contains(out, "_assets/v100.mp4 left in the archive alone: git ignores it") || strings.Contains(out, "v120.mp4") ||
			!strings.Contains(out, "and 3 more files left in the archive alone: git ignores them") || strings.Contains(out, ".zone/config") {
			t.Errorf("%v: %s", args, out)
		}
	}
	if got := formatStillRead(t, dir, formatSwitchArchive+"/tree/_assets/v122.mp4"); got != "V" {
		t.Errorf("the ignored file in the archive: %q", got)
	}
}

// A wiki that changes while it is formatted (a Zonewiki that takes no
// lock still serves it) stops the run before the guard, exit 4: a page
// saved or committed, a settings, draft or other .zone file changed, made
// or removed, before the state is copied too. What came stays where it
// was put, and the wiki keeps its format. The index and a lock file
// alone don't stop it.
func TestFormatStopsOnAWikiThatChanged(t *testing.T) {
	write := func(rel, text string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { formatFrameWrite(t, dir, rel, text) }
	}
	for _, c := range []struct {
		name, step, says string
		change           func(t *testing.T, dir string)
	}{
		{"a page saved", "guard", "a.md", write("a.md", "# A, saved\n")},
		{"a page made while the files are staged", "repos", "new.md", write("new.md", "# New\n")},
		{"a page committed", "guard", "its history", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, "a.md", "# A, saved\n")
			formatFrameCommit(t, dir)
		}},
		{"a settings file changed", "guard", ".zone/config", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/config", formatStillRead(t, dir, ".zone/config")+"# x\n")
		}},
		{"a settings file changed before it is staged", "files", ".zone/config", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/config", formatStillRead(t, dir, ".zone/config")+"# x\n")
		}},
		{"a draft left", "guard", ".zone/drafts/alice/a.json", write(".zone/drafts/alice/a.json", "{}")},
		{"a file of .zone gone", "guard", ".zone/usage/counts.json", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, ".zone/usage/counts.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"the index and a lock", "guard", "", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/index/search.gob", "y")
			formatFrameWrite(t, dir, ".zone/spaces/.dev.lock", "")
			formatFrameWrite(t, dir, ".zone/x.lock", "")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatSwitchWiki(t, false)
			var changed map[string]string
			code, _, errs := formatStageRun(t, getenv, func(step string) error {
				if step == c.step {
					c.change(t, dir)
					changed = formatStageSnapshot(t, dir)
				}
				return nil
			})
			if c.says == "" {
				if code != 0 {
					t.Fatalf("exit %d: %s", code, errs)
				}
				formatSwitchFormatted(t, dir)
				return
			}
			if code != formatExitStaged || !strings.Contains(errs, "stopped: running: the wiki changed while it was formatted") || !strings.Contains(errs, c.says) {
				t.Fatalf("exit %d: %s", code, errs)
			}
			if got := formatStillRead(t, dir, store.OldFormatFileName); got != "3\n" {
				t.Errorf("the wiki's format says %q", got)
			}
			after := formatStageSnapshot(t, dir)
			for p, what := range changed {
				if own := filepath.Join(dir, ".zone", "format-"); !strings.HasPrefix(p, own) && !strings.Contains(p, "/.git/") && after[p] != what {
					t.Errorf("%s: %s, want %s", p, after[p], what)
				}
			}
			for _, rel := range []string{store.FormatStageDirName, store.FormatJournalName} {
				if _, err := os.Lstat(filepath.Join(dir, ".zone", rel)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf(".zone/%s is still there (%v)", rel, err)
				}
			}
		})
	}
}

// What git can't answer before the switch stops the run: never read as a
// wiki that didn't change.
func TestFormatStopsWhereAChangeCantBeTold(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	at := func(step string) error {
		if step == "guard" {
			return os.Rename(filepath.Join(dir, ".git", "HEAD"), filepath.Join(dir, ".git", "HEAD.gone"))
		}
		return nil
	}
	if code, _, errs := formatStageRun(t, getenv, at); code != formatExitStaged || !strings.Contains(errs, "stopped: git: ") {
		t.Errorf("exit %d: %s", code, errs)
	}
	if got := formatStillRead(t, dir, store.OldFormatFileName); got != "3\n" {
		t.Errorf("the wiki's format says %q", got)
	}
}

// The journal names the format the wiki had, and so does the archive's
// about.json, from a run that takes the switch on too.
func TestFormatJournalNamesTheOldFormat(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	r, _ := formatOptions(nil, os.Stdout, os.Stderr)
	r.data, r.format, r.stop = dir, 2, &transferStop{ctx: t.Context()}
	if _, err := r.writeJournal("h"); err != nil {
		t.Fatal(err)
	}
	if got := formatStillRead(t, dir, ".zone/"+store.FormatJournalName); !strings.HasPrefix(got, `{"from":2,"to":4,`) {
		t.Errorf("the journal of a wiki in format 2: %s", got)
	}
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("tombstone")); code != formatExitSwitch {
		t.Fatalf("exit %d: %s", code, errs)
	}
	p := filepath.Join(dir, ".zone", store.FormatJournalName)
	if err := os.WriteFile(p, []byte(strings.Replace(formatStillRead(t, dir, ".zone/"+store.FormatJournalName), `"from":3`, `"from":2`, 1)), 0o666); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if got := formatStillRead(t, dir, formatSwitchArchive+"/about.json"); !strings.Contains(got, `"from": 2,`) {
		t.Errorf("about.json: %s", got)
	}
}

// Before it changes anything a run says that the Zonewiki serving the
// wiki must be stopped, as one of 0.8 or older can't be seen: on the
// first line of stderr, in a dry run and with --json too. Not where there
// is nothing to do.
func TestFormatSaysStopTheServerFirst(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "left.md", "# Left\n")
	for _, args := range [][]string{{"--dry-run"}, {"--dry-run", "--json"}, {"--json"}} {
		code, out, errs := formatStageRun(t, getenv, nil, args...)
		if code != 0 || !strings.HasPrefix(errs, "zonewiki format: stop the Zonewiki that serves "+dir+" first") || !json.Valid([]byte(out)) && len(args)+len(out) > 1 && args[len(args)-1] == "--json" {
			t.Errorf("%v: exit %d: %s %s", args, code, out, errs)
		}
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 || errs != "" {
		t.Errorf("formatted already: exit %d: %s", code, errs)
	}
}

// .zone/spaces a link that leads nowhere holds every space's list on the
// other side: refused, never told to be removed, whether git ignores
// .zone or not; nor is a space's file that is no file.
func TestFormatNeverAdvisesRemovingTheSpacesFiles(t *testing.T) {
	deadFolder := func(t *testing.T, dir string) {
		p := filepath.Join(dir, ".zone", "spaces")
		if err := errors.Join(os.Rename(p, filepath.Join(dir, ".zone", "gone")), os.Symlink("nowhere", p)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, dir string)
		says  string
	}{
		{"the folder a dead link", deadFolder, "/.zone/spaces "},
		{"the folder a dead link git doesn't ignore", func(t *testing.T, dir string) {
			deadFolder(t, dir)
			formatFrameWrite(t, dir, ".gitignore", "!.zone/\n!.zone/spaces\n")
		}, "/.zone/spaces "},
		{"a space's file a folder", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/spaces/other/x", "")
		}, "/.zone/spaces/other "},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			c.setup(t, dir)
			code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
			if code != formatExitRefused || !strings.Contains(errs, "refused: space: "+dir+c.says) || strings.Contains(errs, "remove it") {
				t.Errorf("exit %d: %s", code, errs)
			}
		})
	}
}
