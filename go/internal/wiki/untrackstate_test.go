package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
)

// trackedStateWiki: a wiki with git whose .zone/config and .zone/secret_key
// git tracks, in a commit by hand as an early build made it, beside a page
// whose name begins with .zone and a file in .zonefoo/; uncommitted: an
// edit of index.md, and a page staged by hand.
func trackedStateWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, map[string]string{"index": "# Home\n", ".zone-notes": "# Notes\n"})
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	history.ExcludeState(wk.Cfg.Data)
	for rel, text := range map[string]string{".zone/config": "[user alice]\npassword = hash\n", ".zone/secret_key": "key", ".zonefoo/x.md": "# X\n"} {
		writeRel(t, wk, rel, text)
	}
	gitIn(t, wk, "add", "-f", ".zone/config", ".zone/secret_key", ".zonefoo/x.md", ".zone-notes.md")
	gitIn(t, wk, "commit", "-q", "-m", "Save settings")
	writeRel(t, wk, ".zone/config", "[user alice]\npassword = newer\n") // the file as it is now: modified
	writeRel(t, wk, "index.md", "# Home\n\nedited\n")
	writeRel(t, wk, "staged.md", "# Staged\n")
	gitIn(t, wk, "add", "staged.md")
	return wk
}

func writeRel(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}

func gitIn(t *testing.T, wk *Wiki, args ...string) string {
	t.Helper()
	r := wk.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// fileState: a file's bytes, mode and time, as a check that it is untouched.
func fileState(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	fi, err2 := os.Stat(path)
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	return string(b) + fi.Mode().String() + fi.ModTime().Format(time.RFC3339Nano)
}

// What git tracks in .zone/ is untracked at start, the files on disk left
// as they are, in a commit by Zonewiki of those files alone: a page whose
// name begins with .zone and .zonefoo/ stay tracked, and what was
// uncommitted or staged stays so. A second start commits nothing.
func TestUntrackStateTakesOutZonewikisOwnFiles(t *testing.T) {
	t.Parallel()
	wk := trackedStateWiki(t)
	config := wk.ConfigPath()
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(config, old, old); err != nil {
		t.Fatal(err)
	}
	before, head := fileState(t, config), gitIn(t, wk, "rev-parse", "HEAD")
	wk.UntrackState()
	if got := gitIn(t, wk, "ls-files", "--", ".zone/"); got != "" {
		t.Errorf("still tracked: %q", got)
	}
	if got := gitIn(t, wk, "ls-files", "--", ".zonefoo/", ".zone-notes.md"); got != ".zone-notes.md\n.zonefoo/x.md" {
		t.Errorf("tracked beside .zone/: %q", got)
	}
	if got := gitIn(t, wk, "log", "-1", "--format=%s%n%an", "--name-status"); got != history.UntrackMessage+"\nZonewiki\n\nD\t.zone/config\nD\t.zone/secret_key" {
		t.Errorf("the commit: %q", got)
	}
	if got := gitIn(t, wk, "rev-parse", "HEAD~"); got != head {
		t.Errorf("one commit on %s, got parent %s", head, got)
	}
	if got := gitIn(t, wk, "status", "--porcelain", "--untracked-files=all"); got != "M index.md\nA  staged.md" {
		t.Errorf("status: %q", got)
	}
	if fileState(t, config) != before || fileState(t, wk.StatePath("secret_key")) == "" {
		t.Errorf("the settings file changed on disk")
	}
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, ".git", "zonewiki-untrack-index")) {
		t.Errorf("the commit's own index is left")
	}
	head = gitIn(t, wk, "rev-parse", "HEAD")
	wk.UntrackState()
	if got := gitIn(t, wk, "rev-parse", "HEAD"); got != head {
		t.Errorf("a second start committed")
	}
}

// A start of a wiki that tracks nothing in .zone/, one that is no git
// repository, and one with no commit yet (only staged: untracked, no
// commit) go on as before.
func TestUntrackStateLeavesOtherWikis(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	plain := testWiki(t, map[string]string{"index": "# Home\n"})
	plain.Cfg.GitEnabled = true
	if err := plain.GitSetup(); err != nil {
		t.Fatal(err)
	}
	head := gitIn(t, plain, "rev-parse", "HEAD")
	plain.UntrackState()
	if got := gitIn(t, plain, "rev-parse", "HEAD"); got != head {
		t.Errorf("a commit where nothing was tracked")
	}

	nogit := testWiki(t, map[string]string{"index": "# Home\n"})
	nogit.Cfg.GitEnabled = true
	nogit.UntrackState()
	if pagefiles.Exists(filepath.Join(nogit.Cfg.Data, ".git")) {
		t.Errorf("a repository made")
	}

	unborn := testWiki(t, map[string]string{"index": "# Home\n"})
	unborn.Cfg.GitEnabled = true
	gitIn(t, unborn, "init", "-q")
	gitIn(t, unborn, "add", "-f", ".zone/config")
	unborn.UntrackState()
	if got := gitIn(t, unborn, "ls-files"); got != "" {
		t.Errorf("still staged: %q", got)
	}
	if unborn.RunGit("rev-parse", "-q", "--verify", "HEAD").Code == 0 || !pagefiles.Exists(unborn.ConfigPath()) {
		t.Errorf("a commit made, or the file gone")
	}
}

// A commit git refuses (a hook) leaves it all as it was, the files still
// tracked, and the next start takes them out.
func TestUntrackStateTriesAgainAfterARefusal(t *testing.T) {
	t.Parallel()
	wk := trackedStateWiki(t)
	hook := filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o777); err != nil || os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755) != nil {
		t.Fatal("no hook")
	}
	head, status := gitIn(t, wk, "rev-parse", "HEAD"), gitIn(t, wk, "status", "--porcelain")
	wk.UntrackState()
	if gitIn(t, wk, "rev-parse", "HEAD") != head || gitIn(t, wk, "status", "--porcelain") != status ||
		gitIn(t, wk, "ls-files", "--", ".zone/") != ".zone/config\n.zone/secret_key" {
		t.Fatalf("a refused commit changed something: %s", gitIn(t, wk, "status", "--porcelain"))
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	wk.UntrackState()
	if gitIn(t, wk, "ls-files", "--", ".zone/") != "" || gitIn(t, wk, "log", "-1", "--format=%s") != history.UntrackMessage {
		t.Errorf("not taken out at the next start")
	}
}

// A start killed while git wrote the commit's own index (a long hook)
// leaves it and its lock behind: the next start takes .zone/ out all the
// same, and leaves neither.
func TestUntrackStateAfterAKillLeftItsIndex(t *testing.T) {
	t.Parallel()
	wk := trackedStateWiki(t)
	index := filepath.Join(wk.Cfg.Data, ".git", "zonewiki-untrack-index")
	for _, p := range []string{index, index + ".lock"} {
		if err := os.WriteFile(p, []byte("half written"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wk.UntrackState()
	if got := gitIn(t, wk, "ls-files", "--", ".zone/"); got != "" || gitIn(t, wk, "log", "-1", "--format=%s") != history.UntrackMessage {
		t.Errorf("still tracked after a kill left the index: %q", got)
	}
	if pagefiles.Exists(index) || pagefiles.Exists(index+".lock") {
		t.Errorf("the index or its lock is left")
	}
}

// A commit by hand in those words of files hidden from everyone but
// outside .zone/ (.zonefoo/) is no such commit: Changes leaves it out, as
// any commit of nothing its reader sees.
func TestUntrackStateLooksAlikeOutsideZoneIsLeftOut(t *testing.T) {
	t.Parallel()
	wk := trackedStateWiki(t)
	gitIn(t, wk, "reset", "-q", "staged.md")
	gitIn(t, wk, "rm", "-q", "--cached", ".zonefoo/x.md")
	gitIn(t, wk, "commit", "-q", "-m", history.UntrackMessage)
	sha := gitIn(t, wk, "rev-parse", "HEAD")
	for _, e := range must(wk.WikiChanges(AsUser(""), ChangesOf{}, 10)) {
		if e.Sha == sha {
			t.Errorf("listed: %+v", e)
		}
	}
}

// Changes tells the commit to everyone, in its words alone, with no file
// and no name; an undo is neither offered nor done (as of a change there
// isn't); with users and without.
func TestUntrackStateInChanges(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		wk := trackedStateWiki(t)
		if users {
			withUsers(t, wk, "alice")
		}
		gitIn(t, wk, "commit", "-q", "-m", "Save the staged page")
		wk.UntrackState()
		sha := gitIn(t, wk, "rev-parse", "HEAD")
		for _, user := range []Asker{AsUser("alice"), AsUser("")} {
			entries := must(wk.WikiChanges(user, ChangesOf{}, 10))
			if len(entries) == 0 || entries[0].Sha != sha {
				t.Fatalf("users %v, %v: not listed: %+v", users, user, entries)
			}
			e := entries[0]
			if e.Msg != history.UntrackMessage || len(e.Files) != 0 || e.Author != "" || e.ByAssistant() {
				t.Errorf("users %v, %v: told as %+v", users, user, e)
			}
			if _, offered := wk.UndoOffers(user, entries, ChangedTasks{})[sha]; offered {
				t.Errorf("users %v, %v: undo offered", users, user)
			}
			if _, err := wk.UndoChangesOp(user, []string{sha}, "", nil); err == nil || gitIn(t, wk, "ls-files", "--", ".zone/") != "" {
				t.Errorf("users %v, %v: undone: %v", users, user, err)
			}
			// Refused as a change there isn't, in a batch too.
			missing := strings.Repeat("0", 40)
			_, none := wk.UndoChangesOp(user, []string{missing}, "", nil)
			if _, err := wk.UndoChangesOp(user, []string{gitIn(t, wk, "rev-parse", "HEAD~"), sha}, "", nil); err == nil || none == nil ||
				err.Error() != strings.Replace(none.Error(), missing, sha, 1) {
				t.Errorf("users %v, %v: refused as %v, a missing change as %v", users, user, err, none)
			}
		}
		for _, e := range must(wk.WikiChanges(AsUser("alice"), ChangesOf{By: "alice"}, 10)) {
			if e.Sha == sha {
				t.Errorf("listed as alice's")
			}
		}
	}
}

// A wiki in the earlier layout whose settings file git tracks: its start
// moves the folders into spaces/, then takes .zone/ out of git, and git
// shows nothing uncommitted after it.
func TestUntrackStateAfterTheMoveToSpaces(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	gitIn(t, wk, "add", "-f", ".zone/config")
	gitIn(t, wk, "commit", "-q", "-m", "Save settings", "--", ".zone/config")
	format, err := wk.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format)
	if got := gitIn(t, wk, "log", "--format=%s"); !strings.Contains(got, history.UntrackMessage+"\n"+spacesLinksMessage+"\n") {
		t.Errorf("commits: %q", got)
	}
	if got := gitIn(t, wk, "ls-files", "--", ".zone/", "private/alice/", "groups/dev/"); got != "" {
		t.Errorf("still tracked: %q", got)
	}
	if got := gitIn(t, wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("status: %q", got)
	}
}
