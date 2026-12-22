//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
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
			s := formatSummary{formatCounts: &formatCounts{}}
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

// A run that finds the folder's lock free says nothing of a Zonewiki to
// stop: every one that served a wiki in format 3 takes the lock, so one
// that still does is refused as running.
func TestFormatWithTheLockSaysNothingOfAServer(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "left.md", "# Left\n")
	for _, args := range [][]string{{"--dry-run"}, {"--dry-run", "--json"}, {"--json"}} {
		code, out, errs := formatStageRun(t, getenv, nil, args...)
		if code != 0 || errs != "" || !json.Valid([]byte(out)) && len(args)+len(out) > 1 && args[len(args)-1] == "--json" {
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
		git   bool // git lists the folder's link: refused as a link too, told to put the folder back
	}{
		{"the folder a dead link", deadFolder, "/.zone/spaces ", false},
		{"the folder a dead link git doesn't ignore", func(t *testing.T, dir string) {
			deadFolder(t, dir)
			formatFrameWrite(t, dir, ".gitignore", "!.zone/\n!.zone/spaces\n")
		}, "/.zone/spaces ", true},
		{"a space's file a folder", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/spaces/other/x", "")
		}, "/.zone/spaces/other ", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			c.setup(t, dir)
			code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
			if code != formatExitRefused || !strings.Contains(errs, "refused: space: "+dir+c.says) || strings.Contains(errs, "remove it") {
				t.Errorf("exit %d: %s", code, errs)
			}
			if _, link, there := strings.Cut(errs, "refused: owner: .zone/spaces is a link"); there != c.git || there && !strings.Contains(link, "put Zonewiki's own file or folder back in its place") {
				t.Errorf("the folder's link as git lists it (%v): %s", c.git, errs)
			}
		})
	}
}

// formatStillLoose: formatSwitchWiki's wiki with three entries that hold
// no file of the wiki's: an editor's swap file at the root, which git
// ignores, an empty folder there and one in .zone.
func formatStillLoose(t *testing.T) (string, func(string) string) {
	t.Helper()
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, ".gitignore", ".zone/\n*.swp\n")
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, ".a.md.swp", "s")
	for _, rel := range []string{"bare", ".zone/bare"} {
		if err := os.Mkdir(filepath.Join(dir, rel), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	return dir, getenv
}

// An entry of the root or of .zone that came or went since the renames
// were listed stops the run before the guard, though git and the look at
// .zone's files pass over it: a file git ignores, an empty folder. The
// next run lists them anew and formats the wiki.
func TestFormatStopsWhereAnEntryCameOrWent(t *testing.T) {
	gone := func(rel string) func(dir string) error {
		return func(dir string) error { return os.Remove(filepath.Join(dir, rel)) }
	}
	for _, c := range []struct {
		name, says string
		change     func(dir string) error
	}{
		{"an ignored file gone", ".a.md.swp", gone(".a.md.swp")},
		{"an empty folder gone", "bare", gone("bare")},
		{"an empty folder of .zone gone", ".zone/bare", gone(".zone/bare")},
		{"an ignored file come", "b.swp", func(dir string) error { return os.WriteFile(filepath.Join(dir, "b.swp"), nil, 0o666) }},
		{"an empty folder of .zone come", ".zone/new", func(dir string) error { return os.Mkdir(filepath.Join(dir, ".zone/new"), 0o777) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatStillLoose(t)
			code, _, errs := formatStageRun(t, getenv, func(step string) error {
				if step == "guard" {
					return c.change(dir)
				}
				return nil
			})
			if code != formatExitStaged || !strings.Contains(errs, "stopped: running: the wiki changed while it was formatted ("+c.says+")") {
				t.Fatalf("exit %d: %s", code, errs)
			}
			if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
				t.Fatalf("the next run: exit %d: %s", code, errs)
			}
			formatSwitchFormatted(t, dir)
		})
	}
}

// An entry that held no file of the wiki's and goes away once the switch
// began is passed over, said by name, by the run itself and by one that
// takes the switch on; about.json doesn't name its rename, and the staged
// folder of its name stays where it was put, however often the switch is
// taken on.
func TestFormatPassesOverAnEntryThatHeldNoFile(t *testing.T) {
	rels := []string{".a.md.swp", "bare", ".zone/bare"}
	for _, resumed := range []bool{false, true} {
		dir, getenv := formatStillLoose(t)
		remove := func() error {
			var errs []error
			for _, rel := range rels {
				errs = append(errs, os.Remove(filepath.Join(dir, rel)))
			}
			return errors.Join(errs...)
		}
		code, _, errs := formatStageRun(t, getenv, func(step string) error {
			switch {
			case step == "tombstone" && !resumed:
				return remove()
			case step == "tombstone" || step == "repos list":
				return errors.New("cut off")
			}
			return nil
		})
		said := errs
		if code != formatExitSwitch {
			t.Fatalf("resumed %v: exit %d: %s", resumed, code, errs)
		}
		if resumed {
			if err := remove(); err != nil {
				t.Fatal(err)
			}
			if code, _, said = formatStageRun(t, getenv, formatSwitchStopAt("repos list")); code != formatExitSwitch {
				t.Fatalf("taken on: exit %d: %s", code, said)
			}
		}
		for _, rel := range rels {
			if !strings.Contains(said, rel+" went away") {
				t.Errorf("resumed %v: %s isn't said to be passed over: %s", resumed, rel, said)
			}
		}
		if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Fatalf("resumed %v: the last run: exit %d: %s", resumed, code, errs)
		}
		formatSwitchFormatted(t, dir)
		if _, err := os.Lstat(filepath.Join(dir, ".zone/bare")); err != nil {
			t.Errorf("resumed %v: the staged folder: %v", resumed, err)
		}
		if about := formatStillRead(t, dir, formatSwitchArchive+"/about.json"); strings.Contains(about, "bare\"") && strings.Contains(about, "/tree/bare") || strings.Contains(about, ".swp") || !strings.Contains(about, "/tree/a.md") {
			t.Errorf("resumed %v: about.json: %s", resumed, about)
		}
	}
}

// An ignored folder named as a space's new one goes away, is passed over,
// and the space's folder takes its place: a run after a kill then never
// takes that one for the old and archives it.
func TestFormatResumeKeepsASpaceWhereALooseEntryWas(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, ".gitignore", ".zone/\n/dev/\n")
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, "dev/build.o", "o")
	if code, _, errs := formatStageRun(t, getenv, func(step string) error {
		switch step {
		case "tombstone":
			return os.RemoveAll(filepath.Join(dir, "dev"))
		case "repos list":
			return errors.New("cut off")
		}
		return nil
	}); code != formatExitSwitch || !strings.Contains(errs, ": dev went away") {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("taken on: exit %d: %s", code, errs)
	}
	formatSwitchFormatted(t, dir)
}

// An entry that held files of the wiki's and goes away once the switch
// began stops it, with a way on: put back, or, as its files are staged
// already, an empty folder in its place. For the old history no empty one
// is ever advised.
func TestFormatEntryGoneInTheSwitchSaysTheWayOn(t *testing.T) {
	for _, c := range []struct {
		rel   string
		empty bool // an empty folder in its place is a way on
	}{{"a.md", true}, {".zone/usage", true}, {".git", false}} {
		dir, getenv := formatSwitchWiki(t, false)
		p, away := filepath.Join(dir, c.rel), filepath.Join(t.TempDir(), "away")
		code, _, errs := formatStageRun(t, getenv, func(step string) error {
			if step == "tombstone" {
				return os.Rename(p, away)
			}
			return nil
		})
		if code != formatExitSwitch || !strings.Contains(errs, p+" went away") || !strings.Contains(errs, "put it back") || strings.Contains(errs, "make an empty folder") != c.empty ||
			strings.Contains(errs, "look for it in a backup first") != c.empty {
			t.Fatalf("%s: exit %d: %s", c.rel, code, errs)
		}
		var err error
		if c.empty {
			err = os.Mkdir(p, 0o777)
		} else {
			err = os.Rename(away, p)
		}
		if err != nil {
			t.Fatal(err)
		}
		if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Fatalf("%s: the next run: exit %d: %s", c.rel, code, errs)
		}
		if got := formatStillRead(t, dir, "main/a.md"); got != "# A\n" {
			t.Errorf("%s: main/a.md %q", c.rel, got)
		}
		if got := formatStillRead(t, dir, ".zone/usage/counts.json"); got != "{}\n" {
			t.Errorf("%s: .zone/usage/counts.json %q", c.rel, got)
		}
	}
}

// A folder git can't open holds what git status only warns of, its exit
// 0: the run stops, before the leftovers are committed and before the
// guard alike, never taking it for a wiki that didn't change.
func TestFormatStopsWhereGitOnlyWarns(t *testing.T) {
	shut := filepath.Join(t.TempDir(), "shut")
	if err := os.Mkdir(shut, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadDir(shut); err == nil {
		t.Skip("this user opens every folder (root with its capabilities)")
	}
	for _, at := range []string{"leftovers", "guard"} {
		dir, getenv := formatSwitchWiki(t, false)
		secret := filepath.Join(dir, "secret")
		t.Cleanup(func() { _ = os.Chmod(secret, 0o777) })
		code, _, errs := formatStageRun(t, getenv, func(step string) error {
			if step == at {
				formatFrameWrite(t, dir, "secret/p.md", "# P\n")
				return os.Chmod(secret, 0)
			}
			return nil
		})
		if code != formatExitStaged || !strings.Contains(errs, "stopped: git: ") || !strings.Contains(errs, "secret/") {
			t.Errorf("%s: exit %d: %s", at, code, errs)
		}
	}
}

// A page that comes between the plan and the commit of what was left
// uncommitted, in a folder of no space the plan has, stops the run: it
// would be in the archive alone, unsaid. What the plan knew to be
// uncommitted (a file made, one removed) doesn't, nor a write's temp file
// that git isn't told to leave out yet.
func TestFormatStopsOnAFileThePlanDoesntKnow(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, "gone.md", "# Gone\n")
	formatFrameCommit(t, dir)
	if err := os.Remove(filepath.Join(dir, "gone.md")); err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, "left.md", "# Left\n")
	formatFrameWrite(t, dir, ".git/info/exclude", "")
	formatFrameWrite(t, dir, ".left.md.tmp-12", "# Le")
	code, _, errs := formatStageRun(t, getenv, func(step string) error {
		if step == "leftovers" {
			formatFrameWrite(t, dir, "spaces/newone/p.md", "# P\n")
		}
		return nil
	})
	if code != formatExitStaged || !strings.Contains(errs, "stopped: running: the wiki changed while it was formatted (spaces/newone/p.md)") {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if err := os.RemoveAll(filepath.Join(dir, "spaces/newone")); err != nil {
		t.Fatal(err)
	}
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, "later.md", "# Later\n")
	formatFrameWrite(t, dir, ".git/info/exclude", "")
	if err := os.Remove(filepath.Join(dir, "left.md")); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("with what the plan knew left uncommitted: exit %d: %s", code, errs)
	}
	if got := formatStillRead(t, dir, "main/later.md"); got != "# Later\n" {
		t.Errorf("main/later.md %q", got)
	}
}

// A run that takes a switch on counted nothing: --json leaves the counts
// out rather than say 0, and the words point to the archive's tree/ for
// the files no space's repository holds.
func TestFormatResumeSaysNoCounts(t *testing.T) {
	for _, args := range [][]string{{"--json"}, nil} {
		dir, getenv := formatStillLoose(t)
		if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("tombstone")); code != formatExitSwitch {
			t.Fatalf("exit %d: %s", code, errs)
		}
		code, out, errs := formatStageRun(t, getenv, nil, args...)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errs)
		}
		if args == nil {
			if !strings.Contains(out, formatSwitchArchive+"/tree/") || !strings.Contains(out, "git ignores") {
				t.Errorf("the words don't point to the archive's tree: %s", out)
			}
			continue
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || got["result"] != "formatted" {
			t.Fatalf("%s (%v)", out, err)
		}
		for _, count := range []string{"ignored", "pages", "links_rewritten", "links_left", "watches_dropped", "bytes_staged"} {
			if n, there := got[count]; there {
				t.Errorf("%s: %v, which the run didn't count", count, n)
			}
		}
		if got := formatStillRead(t, dir, formatSwitchArchive+"/tree/.a.md.swp"); got != "s" {
			t.Errorf("the ignored file in the archive: %q", got)
		}
	}
}

// The changes a stop names are the first formatShownMax, the rest counted.
func TestFormatStopCountsTheChangesItDoesntName(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	code, _, errs := formatStageRun(t, getenv, func(step string) error {
		for i := range formatShownMax + 3 {
			if step == "guard" {
				formatFrameWrite(t, dir, "n"+strconv.Itoa(100+i)+".md", "# N\n")
			}
		}
		return nil
	})
	if code != formatExitStaged || !strings.Contains(errs, "n119.md and 3 more)") || strings.Contains(errs, "n120.md") {
		t.Errorf("exit %d: %s", code, errs)
	}
}

// .zone that can't be looked at refuses the run where it is seen first,
// and stops it where it is looked at again before the switch.
func TestFormatZoneThatCantBeSeen(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	var errs strings.Builder
	r, _ := formatOptions(nil, io.Discard, &errs)
	wk := wiki.NewWiki()
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		t.Fatal(err)
	}
	_ = wk.Store.TakeFolder(c) // as main does
	r.data = t.TempDir()       // no .zone in it
	if code := r.stageMain(wk); code != formatExitRefused || !strings.Contains(errs.String(), "refused: owner: the .zone files can't be looked at (") {
		t.Errorf("first: exit %d: %s", code, errs.String())
	}
	zone := filepath.Join(dir, ".zone")
	code, _, again := formatStageRun(t, getenv, func(step string) error {
		if step == "guard" {
			return os.Rename(zone, zone+"-away")
		}
		return nil
	})
	if code != formatExitStaged || !strings.Contains(again, "stopped: ") || !strings.Contains(again, "the .zone files can't be looked at again before the switch (") {
		t.Errorf("again: exit %d: %s", code, again)
	}
}

// The files git ignores that can't be listed refuse the run; those of a
// folder git can't open are said, and refuse nothing.
func TestFormatIgnoredFilesThatCantBeListed(t *testing.T) {
	_, getenv := formatFrameWiki(t)
	answer := func(code int) func(*formatSystem) {
		return func(sys *formatSystem) {
			was := sys.git
			sys.git = func(dir string, args ...string) store.GitResult {
				res := was(dir, args...)
				if slices.Contains(args, "--ignored") {
					res.Code, res.Stderr = code, "could not open directory 'v/'"
				}
				return res
			}
		}
	}
	if code, _, errs := formatFrameRun(t, getenv, answer(128), "--dry-run"); code != formatExitRefused || !strings.Contains(errs, "refused: git: the files git ignores can't be listed: could not open directory 'v/'") {
		t.Errorf("failed: exit %d: %s", code, errs)
	}
	if code, _, errs := formatFrameRun(t, getenv, answer(0), "--dry-run"); code != 0 || !strings.Contains(errs, "not all the files git ignores could be listed, which are left in the archive alone: could not open directory 'v/'") {
		t.Errorf("warned: exit %d: %s", code, errs)
	}
}

// A staged watch file that can't be read when it is to name the first
// commits stops the run before the switch.
func TestFormatStopsWhereAStagedMarkCantNameTheFirstCommit(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, ".zone/watch/alice.json", `{"watch": {}, "seen": {"spaces/dev/b": {"at": 11, "sha": "o2"}}}`)
	code, _, errs := formatStageRun(t, getenv, func(step string) error {
		if step == "shas" {
			formatFrameWrite(t, dir, ".zone/"+store.FormatStageDirName+"/state/watch/alice.json", "{")
		}
		return nil
	})
	if code != formatExitStaged || !strings.Contains(errs, "stopped: state: the staged .zone files can't name the spaces' first commits (") || !strings.Contains(errs, "alice.json") {
		t.Errorf("exit %d: %s", code, errs)
	}
}

// No refusal ever advises removing .zone or something of the wiki's in
// it: .zone a link git lists, a take-back's kept files, a .zone/format
// no Zonewiki wrote, a journal past the stage in format 3.
func TestFormatNeverAdvisesRemovingZone(t *testing.T) {
	for _, c := range []struct {
		name, says string
		setup      func(t *testing.T, dir string)
	}{
		{".zone a link", "refused: owner: .zone is a link", func(t *testing.T, dir string) {
			zone, away := filepath.Join(dir, ".zone"), filepath.Join(t.TempDir(), "zone")
			if err := errors.Join(os.Rename(zone, away), os.Symlink(away, zone)); err != nil {
				t.Fatal(err)
			}
		}},
		{"files kept aside", "refused: aside: ", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/aside/kept-1/a.md", "# A\n")
		}},
		{".zone/format saying 3", "refused: format: ", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, store.FormatFileName, "3\n")
		}},
		{"a journal past the stage", "refused: format: ", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, ".zone/"+store.FormatJournalName, `{"from":3,"to":4,"step":"switch"}`)
		}},
	} {
		dir, getenv := formatFrameWiki(t)
		c.setup(t, dir)
		if code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run"); code != formatExitRefused || !strings.Contains(errs, c.says) || strings.Contains(errs, "remove") {
			t.Errorf("%s: exit %d: %s", c.name, code, errs)
		}
	}
}

// formatStillTaken: formatSwitchWiki's wiki with a folder dev/ at the root
// that git ignores, named as the space dev's new one.
func formatStillTaken(t *testing.T) string {
	t.Helper()
	dir, _ := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, ".gitignore", ".zone/\n/dev/\n*.swp\n")
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, "dev/build.o", "o")
	formatFrameWrite(t, dir, ".a.md.swp", "s")
	return dir
}

// The staged repository of a space lost in the switch, at any of its
// points, with a kill there or without, with the folder of its name git
// ignores still there, gone, or made again: the run and the next one stop,
// exit 5, never "formatted" with another folder in the space's place.
func TestFormatLostStagedRepoNeverFormatted(t *testing.T) {
	template := formatStillTaken(t)
	const last = "repos list"
	var steps []string
	_, getenv := formatSwitchCopy(t, template)
	if code, _, errs := formatStageRun(t, getenv, func(step string) error {
		if (len(steps) > 0 && steps[len(steps)-1] != last || step == "tombstone") && !strings.HasSuffix(step, " made)") {
			steps = append(steps, step)
		}
		return nil
	}); code != 0 || steps[len(steps)-1] != last {
		t.Fatalf("exit %d, %v: %s", code, steps, errs)
	}
	lose := func(t *testing.T, dir, dev string) {
		staged := filepath.Join(dir, ".zone", store.FormatStageDirName, "new/dev")
		_, err := os.Lstat(staged)
		put := errors.Is(err, fs.ErrNotExist) // the switch has put it at dev/
		if err := os.RemoveAll(staged); err != nil {
			t.Fatal(err)
		}
		if put || dev != "there" {
			if err := os.RemoveAll(filepath.Join(dir, "dev")); err != nil {
				t.Fatal(err)
			}
		}
		if dev == "made again" && put {
			formatFrameWrite(t, dir, "dev/build.o", "o")
		}
	}
	for _, step := range steps {
		for _, kill := range []bool{false, true} {
			taken := "gone"
			if kill {
				taken = "made again"
			}
			for _, dev := range []string{"there", taken} {
				dir, getenv := formatSwitchCopy(t, template)
				again := dev == "made again"
				code, _, errs := formatStageRun(t, getenv, func(at string) error {
					if at == step {
						lose(t, dir, dev)
						if kill {
							return errors.New("cut off")
						}
					} else if _, err := os.Lstat(filepath.Join(dir, "dev")); again && at == last && errors.Is(err, fs.ErrNotExist) {
						formatFrameWrite(t, dir, "dev/build.o", "o")
					}
					return nil
				})
				for run := range 2 {
					if code != formatExitSwitch {
						t.Errorf("lost at %q, kill %v, dev %s, run %d: exit %d: %s", step, kill, dev, run, code, errs)
						break
					}
					if again && run == 0 {
						if _, err := os.Lstat(filepath.Join(dir, "dev")); errors.Is(err, fs.ErrNotExist) {
							formatFrameWrite(t, dir, "dev/build.o", "o")
						}
					}
					code, _, errs = formatStageRun(t, getenv, nil)
				}
			}
		}
	}
}

// Killed at the switch's points after the entries that held no file of the
// wiki's went away, the journal's removal among them (a step of the stage
// has its name too): the next run formats the wiki, each space's repository
// at its place, none in the archive, and the entry passed over stays out
// of about.json.
func TestFormatKilledAfterAnEntryWasPassedOver(t *testing.T) {
	template := formatStillTaken(t)
	for _, step := range []string{"journal switch", "rename .zone/config", "rename .zone/format-stage/new/dev", "rename .zone/format-stage/new/main", "index", "repos list", "about", "done", "unstage", "journal"} {
		dir, getenv := formatSwitchCopy(t, template)
		switched := false
		code, _, errs := formatStageRun(t, getenv, func(at string) error {
			if at == "tombstone" {
				switched = true
				return errors.Join(os.RemoveAll(filepath.Join(dir, "dev")), os.Remove(filepath.Join(dir, ".a.md.swp")))
			}
			if switched && at == step {
				return errors.New("cut off")
			}
			return nil
		})
		if code != formatExitSwitch {
			t.Errorf("%s: exit %d: %s", step, code, errs)
			continue
		}
		code, out, errs := formatStageRun(t, getenv, nil)
		if code != 0 {
			t.Errorf("%s: the next run: exit %d: %s", step, code, errs)
			continue
		}
		if !strings.Contains(out, "went away before the switch moved them, so they are not there: ") || !strings.Contains(out, ".a.md.swp") || !strings.Contains(out, "dev") {
			t.Errorf("%s: the words don't say what the archive lacks: %s", step, out)
		}
		formatSwitchFormatted(t, dir)
		if _, err := os.Lstat(filepath.Join(dir, formatSwitchArchive, "tree/dev")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: dev in the archive (%v)", step, err)
		}
		if about := formatStillRead(t, dir, formatSwitchArchive+"/about.json"); strings.Contains(about, "/tree/dev\"") || strings.Contains(about, ".swp") || !strings.Contains(about, "new/dev") {
			t.Errorf("%s: about.json: %s", step, about)
		}
	}
}

// A run that passed an entry over doesn't say that the archive holds it.
func TestFormatDoesntSayAPassedOverFileIsArchived(t *testing.T) {
	dir, getenv := formatSwitchCopy(t, formatStillTaken(t))
	code, out, errs := formatStageRun(t, getenv, func(step string) error {
		if step == "tombstone" {
			return os.RemoveAll(filepath.Join(dir, "dev"))
		}
		return nil
	})
	if code != 0 || strings.Contains(out, "build.o") || !strings.Contains(out, ".a.md.swp left in the archive alone") {
		t.Errorf("exit %d: %s %s", code, out, errs)
	}
}

// A tracked file gone from the disk that git is told not to look at is
// refused, by the dry run too, naming the way out, which leads on.
func TestFormatRefusesAGoneFileGitDoesntLookAt(t *testing.T) {
	for _, marks := range [][]string{{"--assume-unchanged"}, {"--skip-worktree"}, {"--assume-unchanged", "--skip-worktree"}} {
		dir, getenv := formatFrameWiki(t)
		formatFrameWrite(t, dir, "x.md", "# X\n")
		formatFrameCommit(t, dir)
		for _, mark := range marks {
			formatFrameGit(t, dir, "update-index", mark, "x.md")
		}
		if code, _, errs := formatStageRun(t, getenv, nil, "--dry-run"); code != 0 {
			t.Fatalf("%v, the file there: exit %d: %s", marks, code, errs)
		}
		if err := os.Remove(filepath.Join(dir, "x.md")); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"--dry-run"}, nil} {
			code, _, errs := formatStageRun(t, getenv, nil, args...)
			if code != formatExitRefused || !strings.Contains(errs, "refused: git: x.md is gone") || !strings.Contains(errs, "git update-index --no-assume-unchanged FILE") || !strings.Contains(errs, "git update-index --no-skip-worktree FILE") {
				t.Fatalf("%v %v: exit %d: %s", marks, args, code, errs)
			}
		}
		formatFrameGit(t, dir, "update-index", "--no-assume-unchanged", "x.md")
		formatFrameGit(t, dir, "update-index", "--no-skip-worktree", "x.md")
		if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Errorf("%v: the way out: exit %d: %s", marks, code, errs)
		}
	}
}

// What git warns of is said with a way on, whatever it is: here a
// .gitattributes that is a link, which git doesn't follow.
func TestFormatGitWarningSaysTheWayOn(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "attrs", "*.md text\n")
	if err := os.Symlink("attrs", filepath.Join(dir, ".gitattributes")); err != nil {
		t.Fatal(err)
	}
	formatFrameCommit(t, dir)
	formatFrameWrite(t, dir, "a.md", "# A, changed\n")
	if code, _, errs := formatStageRun(t, getenv, nil); code != formatExitStaged || !strings.Contains(errs, ".gitattributes") || !strings.Contains(errs, "mend what it names") {
		t.Errorf("exit %d: %s", code, errs)
	}
}

// The run's own commit of what was left uncommitted may change which files
// there are: a tracked folder replaced by a link, a folder renamed in case
// alone where git folds it. The stop names that cause too, and the next
// run goes on.
func TestFormatOwnCommitChangingTheFilesSaysSo(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, dir string) error{
		"a folder now a link": func(t *testing.T, dir string) error {
			return errors.Join(os.Rename(filepath.Join(dir, "d"), filepath.Join(dir, "e")), os.Symlink("e", filepath.Join(dir, "d")))
		},
		"a folder in another case": func(t *testing.T, dir string) error {
			formatFrameGit(t, dir, "config", "core.ignorecase", "true")
			return os.Rename(filepath.Join(dir, "d"), filepath.Join(dir, "D"))
		},
	} {
		dir, getenv := formatFrameWiki(t)
		formatFrameWrite(t, dir, "d/p.md", "# P\n")
		formatFrameCommit(t, dir)
		if err := change(t, dir); err != nil {
			t.Fatal(err)
		}
		if code, _, errs := formatStageRun(t, getenv, nil); code != formatExitStaged || !strings.Contains(errs, "stopped: running: ") || !strings.Contains(errs, "the run's own commit") {
			t.Errorf("%s: exit %d: %s", name, code, errs)
		}
		if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Errorf("%s: the next run: exit %d: %s", name, code, errs)
		}
	}
}

// A folder with a git repository of its own is refused without being told
// to be removed: its pages and history are in it alone.
func TestFormatNeverAdvisesRemovingANestedRepository(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "nest/n.md", "# N\n")
	formatFrameGit(t, filepath.Join(dir, "nest"), "init", "-q")
	formatFrameCommit(t, filepath.Join(dir, "nest"))
	formatFrameWrite(t, dir, "sub/s.md", "# S\n")
	formatFrameGit(t, filepath.Join(dir, "sub"), "init", "-q")
	formatFrameCommit(t, filepath.Join(dir, "sub"))
	formatFrameGit(t, dir, "add", "sub") // as a submodule: git tracks its commit
	formatFrameWrite(t, dir, "bare", "x")
	formatFrameGit(t, dir, "add", "bare")
	if err := os.Remove(filepath.Join(dir, "bare")); err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, "bare/x.md", "# X\n")
	code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
	if code != formatExitRefused || strings.Contains(errs, "remove") || strings.Contains(errs, "a pipe") {
		t.Errorf("exit %d: %s", code, errs)
	}
	for _, name := range []string{"nest/", "sub", "bare"} {
		if !strings.Contains(errs, "refused: special: "+name+" is a folder") {
			t.Errorf("%s isn't refused: %s", name, errs)
		}
	}
}

// Past the first refused files of a kind the rest are counted, .zone's
// apart: what it says of the others, to remove them, is never said of
// .zone's.
func TestFormatCountsZonesFilesApart(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	for i := range formatShownMax + 2 {
		for _, name := range []string{"!early%02d", ".zone/link%02d", "late%02d"} {
			if err := os.Symlink("/nowhere/at/all", filepath.Join(dir, fmt.Sprintf(name, i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	formatFrameGit(t, dir, "add", "-f", ".zone/link*")
	formatFrameCommit(t, dir)
	code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
	if code != formatExitRefused {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{
		"refused: owner: .zone/link19 is a link that leaves the wiki or leads nowhere: put Zonewiki's own file",
		"refused: owner: and 2 more files of .zone, each of which is a link that leaves the wiki or leads nowhere: put Zonewiki's own file",
		fmt.Sprintf("refused: owner: and %d more files that is a link", formatShownMax+4),
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("not said: %q in %s", want, errs)
		}
	}
	for _, line := range strings.Split(errs, "\n") {
		if strings.Contains(line, ".zone") && strings.Contains(line, "remove") {
			t.Errorf("a file of .zone is told to be removed: %s", line)
		}
	}
}

// A folder git has files in, replaced by a file: refused in words that say
// so, never to give the files to Zonewiki's user or to remove them; once
// the change is committed the run goes on.
func TestFormatSaysAFolderReplacedByAFile(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "d/p.md", "# P\n")
	formatFrameCommit(t, dir)
	if err := os.RemoveAll(filepath.Join(dir, "d")); err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, "d", "a file\n")
	code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
	if code != formatExitRefused || !strings.Contains(errs, "refused: owner: d/p.md is in git, but a file is where its folder was: commit that change") || strings.Contains(errs, "remove") {
		t.Errorf("exit %d: %s", code, errs)
	}
	formatFrameCommit(t, dir)
	if code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run"); code != 0 {
		t.Errorf("committed: exit %d: %s", code, errs)
	}
}

// An entry of the staged .zone lost in the switch, at any of its points,
// with a kill there or without, while something else is made at its place:
// the run and the next one stop, exit 5, naming it, never "formatted" with
// other settings or files than the format's.
func TestFormatLostStagedStateNeverFormatted(t *testing.T) {
	template, _ := formatSwitchWiki(t, false)
	const last = "repos list"
	var steps []string
	_, getenv := formatSwitchCopy(t, template)
	if code, _, errs := formatStageRun(t, getenv, func(step string) error {
		if (len(steps) > 0 && steps[len(steps)-1] != last || step == "tombstone") && !strings.HasSuffix(step, " made)") {
			steps = append(steps, step)
		}
		return nil
	}); code != 0 || steps[len(steps)-1] != last {
		t.Fatalf("exit %d, %v: %s", code, steps, errs)
	}
	for _, c := range []struct{ name, file string }{{"config", "config"}, {"usage", "usage/counts.json"}} {
		for _, step := range steps {
			for _, kill := range []bool{false, true} {
				dir, getenv := formatSwitchCopy(t, template)
				live, staged := filepath.Join(dir, ".zone", c.name), filepath.Join(dir, ".zone", store.FormatStageDirName, "state", c.name)
				lost := false
				other := func() { // something else at its place, once the old one is moved away
					if _, err := os.Lstat(live); lost && errors.Is(err, fs.ErrNotExist) {
						formatFrameWrite(t, dir, ".zone/"+c.file, "{\"other\": 1}\n")
					}
				}
				code, _, errs := formatStageRun(t, getenv, func(at string) error {
					if at == step {
						if _, err := os.Lstat(staged); errors.Is(err, fs.ErrNotExist) { // put in place already
							if err := os.RemoveAll(live); err != nil {
								t.Fatal(err)
							}
						}
						if err := os.RemoveAll(staged); err != nil {
							t.Fatal(err)
						}
						lost = true
					}
					other()
					if kill && at == step {
						return errors.New("cut off")
					}
					return nil
				})
				for run := range 2 {
					if code != formatExitSwitch {
						t.Errorf("%s lost at %q, kill %v, run %d: exit %d: %s", c.name, step, kill, run, code, errs)
						break
					}
					code, _, errs = formatStageRun(t, getenv, func(string) error { other(); return nil })
				}
				if code == formatExitSwitch && !strings.Contains(errs, live+" isn't what the format staged") {
					t.Errorf("%s lost at %q, kill %v: the words: %s", c.name, step, kill, errs)
				}
			}
		}
	}
}

// A run that takes the switch on after the list of the repositories was
// written, and after a command left a lock file in a folder of .zone, still
// finds the staged .zone in place.
func TestFormatResumeAfterTheReposList(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	formatFrameWrite(t, dir, ".zone/"+store.ReposListName, "# none\n")
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("about")); code != formatExitSwitch {
		t.Fatalf("exit %d: %s", code, errs)
	}
	formatFrameWrite(t, dir, ".zone/usage/counts.json.lock", "")
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Errorf("exit %d: %s", code, errs)
	}
	formatSwitchFormatted(t, dir)
}

// A run as another user than the folder's never takes a switch on: it is
// refused before anything moves or git runs; the folder's own user's
// finishes it.
func TestFormatResumeRefusesAnotherUsersFolder(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("giving a folder away and back takes root")
	}
	dir, getenv := formatSwitchWiki(t, false)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("rename a.md")); code != formatExitSwitch {
		t.Fatalf("exit %d: %s", code, errs)
	}
	before := formatStageSnapshot(t, dir)
	if err := os.Lchown(dir, 54321, -1); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Lchown(dir, 0, -1) })
	if code, _, errs := formatStageRun(t, getenv, nil); code != formatExitRefused || !strings.Contains(errs, "refused: owner: ") {
		t.Errorf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	if err := os.Lchown(dir, 0, -1); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Errorf("the folder's own user's run: exit %d: %s", code, errs)
	}
	formatSwitchFormatted(t, dir)
}

// git failing in a space's repository that is there says nothing of the
// repository: the stop says what git says and to run again, not that the
// stage lost it nor to restore the snapshot; the next run ends the switch.
func TestFormatGitFailingAfterTheRenamesSaysSo(t *testing.T) {
	dir, getenv := formatSwitchWiki(t, false)
	if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt("repos list")); code != formatExitSwitch {
		t.Fatalf("exit %d: %s", code, errs)
	}
	code, _, errs := formatFrameRun(t, getenv, func(sys *formatSystem) {
		sys.git = func(string, ...string) store.GitResult {
			return store.GitResult{Code: 128, Stderr: "fatal: detected dubious ownership"}
		}
	})
	if code != formatExitSwitch || !strings.Contains(errs, "dubious ownership") || !strings.Contains(errs, "mend what it names") || strings.Contains(errs, "lost it") || strings.Contains(errs, "estore the snapshot") {
		t.Errorf("exit %d: %s", code, errs)
	}
	if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Errorf("the next run: exit %d: %s", code, errs)
	}
	formatSwitchFormatted(t, dir)
}
