package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// A commit by hand in those words of files hidden from everyone but
// outside .zone/ (.zonefoo/) is no such commit: Changes leaves it out, as
// any commit of nothing its reader sees.
func TestUntrackStateLooksAlikeOutsideZoneIsLeftOut(t *testing.T) {
	storeOnDiskOnly(t, "files of .zone/ git tracked, and their untracking")
	t.Parallel()
	cn := trackedStateContent(t)
	moveGitIn(t, cn, "reset", "-q", "staged.md")
	moveGitIn(t, cn, "rm", "-q", "--cached", ".zonefoo/x.md")
	moveGitIn(t, cn, "commit", "-q", "-m", history.UntrackMessage)
	sha := moveGitIn(t, cn, "rev-parse", "HEAD")
	for _, e := range must(cn.WikiChanges(access.AsUser(""), history.ChangesOf{}, 10)) {
		if string(e.Sha.ID) == sha {
			t.Errorf("listed: %+v", e)
		}
	}
}

// Changes tells the commit to everyone, in its words alone, with no file
// and no name; an undo is neither offered nor done (as of a change there
// isn't); with users and without.
func TestUntrackStateInChanges(t *testing.T) {
	storeOnDiskOnly(t, "files of .zone/ git tracked, and their untracking")
	t.Parallel()
	for _, users := range []bool{false, true} {
		cn := trackedStateContent(t)
		if users {
			withUsers(t, cn, "alice")
		}
		moveGitIn(t, cn, "commit", "-q", "-m", "Save the staged page")
		cn.UntrackState()
		sha := moveGitIn(t, cn, "rev-parse", "HEAD")
		ph := sharedtest.HoldPages(t, cn)
		for _, user := range []access.Asker{access.AsUser("alice"), access.AsUser("")} {
			entries := must(cn.WikiChanges(user, history.ChangesOf{}, 10))
			if len(entries) == 0 || string(entries[0].Sha.ID) != sha {
				t.Fatalf("users %v, %v: not listed: %+v", users, user, entries)
			}
			e := entries[0]
			if e.Msg != history.UntrackMessage || len(e.Files) != 0 || e.Author != "" || e.ByAssistant() {
				t.Errorf("users %v, %v: told as %+v", users, user, e)
			}
			if _, offered := cn.UndoOffers(user, entries, history.ChangedTasks{})[storage.VersionAt{ID: storage.Version(sha)}]; offered {
				t.Errorf("users %v, %v: undo offered", users, user)
			}
			if _, err := cn.UndoChangesOp(ph, user, versionAtMain(t, cn, sha), "", nil); err == nil || moveGitIn(t, cn, "ls-files", "--", ".zone/") != "" {
				t.Errorf("users %v, %v: undone: %v", users, user, err)
			}
			// Refused as a change there isn't, in a batch too.
			missing := strings.Repeat("0", 40)
			_, none := cn.UndoChangesOp(ph, user, versionAtMain(t, cn, missing), "", nil)
			if _, err := cn.UndoChangesOp(ph, user, versionAtMain(t, cn, moveGitIn(t, cn, "rev-parse", "HEAD~"), sha), "", nil); err == nil || none == nil ||
				err.Error() != strings.Replace(none.Error(), missing, sha, 1) {
				t.Errorf("users %v, %v: refused as %v, a missing change as %v", users, user, err, none)
			}
		}
		for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{By: "alice"}, 10)) {
			if string(e.Sha.ID) == sha {
				t.Errorf("listed as alice's")
			}
		}
	}
}
