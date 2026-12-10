package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/history"
	"zonewiki/internal/store"
)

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
	for _, e := range must(wk.WikiChanges(access.AsUser(""), ChangesOf{}, 10)) {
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
		for _, user := range []access.Asker{access.AsUser("alice"), access.AsUser("")} {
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
		for _, e := range must(wk.WikiChanges(access.AsUser("alice"), ChangesOf{By: "alice"}, 10)) {
			if e.Sha == sha {
				t.Errorf("listed as alice's")
			}
		}
	}
}

// A wiki in the earlier layout whose settings file git tracks: moved into
// spaces/ (as Zonewiki 0.8's start did), its start takes .zone/ out of git,
// and git shows nothing uncommitted after it.
func TestUntrackStateAfterTheMoveToSpaces(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	gitIn(t, wk, "add", "-f", ".zone/config")
	gitIn(t, wk, "commit", "-q", "-m", "Save settings", "--", ".zone/config")
	format, err := startMove(t, wk)
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
	if got := gitIn(t, wk, "log", "--format=%s"); !strings.Contains(got, history.UntrackMessage+"\n"+content.SpacesLinksMessage+"\n") {
		t.Errorf("commits: %q", got)
	}
	if got := gitIn(t, wk, "ls-files", "--", ".zone/", "private/alice/", "groups/dev/"); got != "" {
		t.Errorf("still tracked: %q", got)
	}
	if got := gitIn(t, wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("status: %q", got)
	}
}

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

func gitIn(t *testing.T, wk *Wiki, args ...string) string {
	t.Helper()
	r := wk.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

func writeRel(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}
