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
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki"
)

// adoptStageSnapshot: every entry of dir, .git's too, with its kind,
// mode, size, mtime, change time, link count and bytes: what a run must
// leave as it was. A file linked elsewhere and the link removed again, as a
// stage's is before a run ends, shows in its change time alone.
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
		changed, _, _ := storage.FileStampNumbers(fi)
		entry := fmt.Sprintf("%v %d %d %d", fi.Mode(), fi.Size(), fi.ModTime().UnixNano(), changed)
		if fi.Mode().IsRegular() {
			entry += fmt.Sprintf(" %d links", fi.Sys().(*syscall.Stat_t).Nlink)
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

// adoptStageLeftNothing fails where a temp folder is left in the wiki at
// dir.
func adoptStageLeftNothing(t *testing.T, dir string) {
	t.Helper()
	if es, err := os.ReadDir(filepath.Join(dir, ".zone", "tmp")); len(es) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".zone/tmp holds %v (%v), want nothing", es, err)
	}
}

// adoptStageRepo: the staged repository of the run going on in the wiki at
// dir, in its one temp folder.
func adoptStageRepo(t *testing.T, dir string) string {
	t.Helper()
	tmps, err := filepath.Glob(filepath.Join(dir, ".zone", "tmp", "adopt-*"))
	if err != nil || len(tmps) != 1 {
		t.Fatalf("adopt's temp folders: %v %v, want one", tmps, err)
	}
	return filepath.Join(tmps[0], "store")
}

// adoptStageRun runs zonewiki space adopt with args, atStep called at
// each step of the stage: its exit code, stdout and stderr.
func adoptStageRun(t *testing.T, getenv func(string) string, atStep func(string) error, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := adoptOptions(adoptFrameArgs(getenv, args), &out, &errs)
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
// leaves the source byte for byte and mtime for mtime as it was, and no
// temp folder behind.
func TestAdoptStageLeavesFolder(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	before := adoptStageSnapshot(t, adoptFrameSource(dir))
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run"); code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	if after := adoptStageSnapshot(t, adoptFrameSource(dir)); !mapsEqual(before, after) {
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

// TestAdoptStageConfigOnlyZonewiki: the staged repository's config holds
// only what git init and Zonewiki wrote (no remote, no hooks folder, no
// template), whatever the folder's; Zonewiki's commit is on the
// folder's head, by Zonewiki, its key in the trailer.
func TestAdoptStageConfigOnlyZonewiki(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	adoptFrameWrite(t, dir, "../dev/.git/config", "[core]\n\tbare = false\n[filter \"x\"]\n\tclean = false\n[remote \"origin\"]\n\turl = /nowhere\n")
	var config, hooks, log string
	at := func(step string) error {
		if step == "staged" {
			repo := adoptStageRepo(t, dir)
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
	if code, out, errs := adoptStageRun(t, getenv, at, "SRC", "dev", "+alice:owns"); code != 0 {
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
// and a core.hooksPath), fsmonitor, a filter and an include, each
// writing a marker: a dry run passes and leaves no marker. (The host's
// init.templateDir can't be set here: gitrepo copies the environment when
// the package starts. TestAdoptStageConfigOnlyZonewiki guards Init's
// --template=: no hooks folder.) And no git opens the folder's repository at all: its
// config names an extension no git knows, so any git that opens it
// fails and the stage stops. A hook named by config
// (hook.<name>.command) is 8a2's.
func TestAdoptStageNeverRunsFolderConfig(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	marks := t.TempDir()
	hook := func(name string) string { return "#!/bin/sh\ntouch " + filepath.Join(marks, name) + "\n" }
	host := t.TempDir()
	for rel, text := range map[string]string{
		"../dev/.git/hooks/pre-commit": hook("pre-commit"), "../dev/.git/hooks/post-commit": hook("post-commit"),
		"../dev/.git/hooks/post-checkout": hook("post-checkout"), "../dev/.git/hooks/reference-transaction": hook("ref"),
		"../dev/.git/info/attributes": "* filter=x\n", "../dev/.git/extra.config": "[core]\n\tfsmonitor = " + filepath.Join(host, "fsmonitor") + "\n",
	} {
		adoptFrameWrite(t, dir, rel, text)
	}
	for rel, text := range map[string]string{
		"hooks/pre-commit": hook("pre-commit-host"), "fsmonitor": hook("fsmonitor"), "clean": hook("clean"),
	} {
		adoptFrameWrite(t, host, rel, text)
	}
	for _, p := range []string{"../dev/.git/hooks/pre-commit", "../dev/.git/hooks/post-commit", "../dev/.git/hooks/post-checkout", "../dev/.git/hooks/reference-transaction"} {
		if err := os.Chmod(filepath.Join(dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"hooks/pre-commit", "fsmonitor", "clean"} {
		if err := os.Chmod(filepath.Join(host, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	adoptFrameWrite(t, dir, "../dev/.git/config", "[core]\n\trepositoryformatversion = 1\n\tbare = false\n\thooksPath = "+filepath.Join(host, "hooks")+
		"\n\tfsmonitor = "+filepath.Join(host, "fsmonitor")+"\n[filter \"x\"]\n\tclean = "+filepath.Join(host, "clean")+"\n\tsmudge = "+filepath.Join(host, "clean")+
		"\n[include]\n\tpath = extra.config\n[extensions]\n\tzonewikiNever = true\n")
	if err := exec.Command("git", "-C", adoptFrameSource(dir), "rev-parse", "HEAD").Run(); err == nil {
		t.Fatal("git opens the folder's repository despite its unknown extension")
	}
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run"); code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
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
			adoptFrameGit(t, dev, "update-index", "--add", "--cacheinfo", "160000,"+adoptFrameCommit+",sub")
			adoptFrameGit(t, dev, "commit", "-q", "-m", "sub")
		}},
		"a symlink": {"special", func(t *testing.T, dev string) {
			adoptStageCommitGone(t, dev, func(p string) error { return os.Symlink("page.md", p) }, "link.md")
		}},
		"the tasks' folder": {"tree", func(t *testing.T, dev string) {
			adoptStageCommitGone(t, dev, func(p string) error { return os.WriteFile(p, nil, 0o666) }, "_TASKS")
		}},
		"case twins": {"collision", func(t *testing.T, dev string) {
			adoptFrameWrite(t, dev, "Notes/a.md", "a\n")
			adoptFrameWrite(t, dev, "notes/b.md", "b\n")
			adoptFrameCommitAll(t, dev)
		}},
		"an lfs filter": {"filters", func(t *testing.T, dev string) {
			adoptFrameWrite(t, dev, "media/.gitattributes", "*.bin filter=lfs diff=lfs\n")
			adoptFrameCommitAll(t, dev)
		}},
		"a zone author": {"authors", func(t *testing.T, dev string) {
			adoptFrameWrite(t, dev, "b.md", "b\n")
			adoptFrameGit(t, dev, "add", "-A")
			adoptFrameGit(t, dev, "commit", "-q", "-m", "b", "--author", "alice <alice@zone>")
			adoptFrameWrite(t, dev, "c.md", "c\n")
			adoptFrameCommitAll(t, dev)
		}},
		"a zone co-author": {"authors", func(t *testing.T, dev string) {
			adoptFrameWrite(t, dev, "b.md", "b\n")
			adoptFrameGit(t, dev, "add", "-A")
			adoptFrameGit(t, dev, "commit", "-q", "-m", "b\n\nCo-authored-by: alice <alice@zone>")
		}},
		"a zone author in UTF-7": {"authors", func(t *testing.T, dev string) {
			adoptStageCommitIn(t, dev, "UTF-7", "alice <alice+AEA-zone>", "-0100", "b")
		}},
		"a zone author under UTF-16, which makes no text of it": {"authors", func(t *testing.T, dev string) {
			adoptStageCommitIn(t, dev, "UTF-16", "alice <alice@zone>", "-0100", "an even count of bytes")
		}},
		"an author git can't convert": {"authors", func(t *testing.T, dev string) { // +0000 is no UTF-7
			adoptStageCommitIn(t, dev, "UTF-7", "alice <alice+AEA-zone>", "+0000", "b")
		}},
		"a co-author git can't convert": {"authors", func(t *testing.T, dev string) {
			adoptStageCommitIn(t, dev, "x-no-encoding", "T <t@x>", "-0100", "b\n\nCo-authored-by: alice <alice+AEA-zone>")
		}},
		"a damaged object": {"git", func(t *testing.T, dev string) {
			adoptFrameWrite(t, dev, "d.md", "damaged\n")
			adoptFrameCommitAll(t, dev)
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
			c.make(t, adoptFrameSource(dir))
			code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
			if code != 3 || !slices.Contains(adoptFrameRefused(errs), c.word) {
				t.Errorf("adopt: %d %s, want refused %s", code, errs, c.word)
			}
			adoptStageLeftNothing(t, dir)
		})
	}
}

// adoptStageCommitIn: a commit on dev's head of its tree, its bytes as
// given: by author, its times in zone, its header naming encoding. A commit
// follows it.
func adoptStageCommitIn(t *testing.T, dev, encoding, author, zone, message string) {
	t.Helper()
	head, err := exec.Command("git", "-C", dev, "log", "-1", "--format=tree %T%nparent %H").Output()
	if err != nil {
		t.Fatal(err)
	}
	raw := string(head) + "author " + author + " 1700000000 " + zone + "\ncommitter T <t@x> 1700000000 " + zone + "\nencoding " + encoding + "\n\n" + message + "\n"
	hash := exec.Command("git", "-C", dev, "hash-object", "-t", "commit", "-w", "--stdin")
	hash.Stdin = strings.NewReader(raw)
	id, err := hash.Output()
	if err != nil {
		t.Fatal(err)
	}
	adoptFrameGit(t, dev, "reset", "-q", "--soft", strings.TrimSpace(string(id)))
	adoptFrameGit(t, dev, "commit", "-q", "--allow-empty", "-m", "c")
}

// adoptStageCommitGone: the entry rel, made by make in the repository
// dev, committed and then removed from the folder (kept in the head).
func adoptStageCommitGone(t *testing.T, dev string, make func(p string) error, rel string) {
	t.Helper()
	p := filepath.Join(dev, rel)
	if err := make(p); err != nil {
		t.Fatal(err)
	}
	adoptFrameCommitAll(t, dev)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
}

// TestAdoptStageStopLeavesFolder: a stop at each step of the stage
// (exit 4) removes the temp folder and leaves the source as it
// was; a run after it passes. (What a kill at each point leaves:
// TestAdoptKilledAtEachPoint.)
func TestAdoptStageStopLeavesFolder(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	before := adoptStageSnapshot(t, adoptFrameSource(dir))
	for _, step := range []string{"stage", "skeleton", "init", "fetch", "checks", "checkout", "report", "commit", "staged"} {
		code, _, errs := adoptStageRun(t, getenv, func(s string) error {
			if s == step {
				return errors.New("a test stops it")
			}
			return nil
		}, "SRC", "dev", "+alice:owns")
		if code != adoptExitStopped || !strings.Contains(errs, ": a test stops it: ") {
			t.Errorf("stopped at %s: %d %s", step, code, errs)
		}
		adoptStageLeftNothing(t, dir)
		if after := adoptStageSnapshot(t, adoptFrameSource(dir)); !mapsEqual(before, after) {
			t.Errorf("stopped at %s: the folder changed", step)
		}
	}
	if code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run"); code != 0 {
		t.Errorf("after the stops: %d %s %s", code, out, errs)
	}
}

// TestAdoptSourceSwappedAfterTheCheck: .git, the source or its parent
// swapped for a link to another's repository between the check and the copy,
// the source's ref naming that one's head or its own commit: the run reads the
// folder it opened, so the space is the source's, or, where that lacks the
// commit, there is none; the other's page is never in the wiki.
func TestAdoptSourceSwappedAfterTheCheck(t *testing.T) {
	for _, what := range []string{".git", "source", "parent"} {
		for _, named := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, its head named %v", what, named), func(t *testing.T) {
				dir, getenv, _ := adoptPlaceWiki(t)
				repo := func(rel, text string) string {
					adoptFrameWrite(t, dir, rel+"/page.md", text)
					at := filepath.Join(dir, rel)
					adoptFrameGit(t, at, "init", "-q", "-b", "main")
					adoptFrameCommitAll(t, at)
					return at
				}
				src, victim := repo("../way/dev", "# Mine\n"), repo("../victims/dev", "# Another's\n")
				if named {
					adoptFrameWrite(t, src, ".git/refs/heads/main", adoptPlaceHead(t, victim, "HEAD")+"\n")
				}
				at, to := map[string]string{".git": filepath.Join(src, ".git"), "source": src, "parent": filepath.Dir(src)}[what],
					map[string]string{".git": filepath.Join(victim, ".git"), "source": victim, "parent": filepath.Dir(victim)}[what]
				code, errs := adoptPlaceRunOn(t, getenv, func(step string) error {
					if step == "skeleton" {
						return errors.Join(os.Rename(at, at+"-was"), os.Symlink(to, at))
					}
					return nil
				}, src, "dev", "+bob:owns")
				want, page := 0, "# Mine\n"
				if named {
					want, page = adoptExitRefused, ""
				}
				if b, _ := os.ReadFile(filepath.Join(dir, "dev", "page.md")); code != want || string(b) != page {
					t.Errorf("exit %d, dev/page.md %q, want %d and %q: %s", code, b, want, page, errs)
				}
				adoptStageLeftNothing(t, dir)
			})
		}
	}
}

// adoptSignalEnv: where the test binary, run again by
// TestAdoptSignalBeforeSwitch, finds the wiki whose stage it signals.
const adoptSignalEnv = "ZONE_ADOPT_SIGNAL_DIR"

// TestAdoptSignalBeforeSwitch: a SIGTERM during the stage (its fetch)
// ends the run with exit 4, the temp folder removed and the
// source as it was.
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
		}, "SRC", "dev", "+alice:owns", "--dry-run")
		os.Exit(100 + code) // not reached where the signal ends the run
	}
	dir, _ := adoptFrameWiki(t)
	before := adoptStageSnapshot(t, adoptFrameSource(dir))
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptSignalBeforeSwitch$", "-test.count=1")
	cmd.Env = append(os.Environ(), adoptSignalEnv+"="+dir)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != adoptExitStopped {
		t.Fatalf("signalled: %v %s", err, errs.String())
	}
	adoptStageLeftNothing(t, dir)
	if after := adoptStageSnapshot(t, adoptFrameSource(dir)); !mapsEqual(before, after) {
		t.Error("the signal's stop changed the folder")
	}
}
