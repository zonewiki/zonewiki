package wiki

// A moved page's history starts at the move (docs/spec/rendering.md,
// Renames in the history): a page's history doesn't cross spaces, for
// anyone, also for who is in both; the versions before the move are the
// old space's, read at the old name there.

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"

	"zonewiki/internal/commitwords"
)

// historyWiki: a wiki with git and users: alice in dev and ops, carol in
// dev, bob in ops; the main space everyone's.
func historyWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// commitText lands text at the page rel as user with msg, through the
// store (whichever keeps the wiki); the version's id.
func commitText(t *testing.T, wk *Wiki, user, rel, text, msg string) string {
	t.Helper()
	wk.Access.PageStore() // opened, as a door's read opens it before a write
	sha, err := wk.Store.Land(store.Landing{User: user, Message: msg, Writes: []storage.Write{{Rel: rel, Text: &text}}})
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// headOf: the wiki's latest commit.
func headOf(t *testing.T, wk *Wiki) string {
	t.Helper()
	return strings.TrimSpace(wk.Store.RunGit("rev-parse", "HEAD").Stdout)
}

// movePageTo renames slug to newSlug as user, asked and answered.
func movePageTo(t *testing.T, wk *Wiki, user access.Asker, slug, newSlug string) {
	t.Helper()
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, err := wk.Pages.RenamePageOp(ph, user, slug, newSlug, "", yesTo(wk, user, slug, newSlug)); err != nil {
			t.Fatal(err)
		}
	})
}

// logOf: the page rel's versions as user reads them.
func logOf(wk *Wiki, user access.Asker, rel string) []GitEntry {
	return must(wk.Pages.PageLog(user, filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))))
}

// Every kind of move starts the history in the space the page enters: a
// folder's, from the main space into a made space, from a personal space
// into one, a note moved to the wiki, an ended space's pages moved whole.
func TestEveryMoveToAnotherSpaceStartsTheHistory(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	commitText(t, wk, "alice", "spaces/dev/f/a.md", "# A\n\none\n", "Create spaces/dev/f/a")
	commitText(t, wk, "alice", "spaces/dev/f/a.md", "# A\n\ntwo\n", "Update spaces/dev/f/a")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, _, err := wk.Pages.MoveFolderOp(ph, alice, "spaces/dev/f", "spaces/ops/f", "", folderYes(wk, alice, "spaces/dev/f", "spaces/ops/f")); err != nil {
			t.Fatal(err)
		}
	})
	commitText(t, wk, "alice", "m.md", "# M\n\none\n", "Create m")
	commitText(t, wk, "alice", "m.md", "# M\n\ntwo\n", "Update m")
	movePageTo(t, wk, alice, "m", "spaces/dev/m")
	commitText(t, wk, "alice", "spaces/~/alice/q.md", "# Q\n\none\n", "Create spaces/~/alice/q")
	commitText(t, wk, "alice", "spaces/~/alice/q.md", "# Q\n\ntwo\n", "Update spaces/~/alice/q")
	movePageTo(t, wk, alice, "spaces/~/alice/q", "spaces/dev/q")
	for _, rel := range []string{"spaces/ops/f/a.md", "spaces/dev/m.md", "spaces/dev/q.md"} {
		if log := logOf(wk, alice, rel); len(log) != 1 {
			t.Errorf("%s: %d versions, want the move alone", rel, len(log))
		}
	}
	q := logOf(wk, carol, "spaces/dev/q.md")
	if len(q) != 1 || history.VersionLabel(q[0], q) != commitwords.MovedInMessage {
		t.Errorf("carol's history of a page from alice's own space: %+v", q)
	}

	ended := gitOpsWiki(t)
	writeSpace(t, ended, "shed", "members = alice:owns\n")
	commitText(t, ended, "alice", "spaces/garden/beds.md", "# Beds\n\nmore\n", "Update spaces/garden/beds")
	if _, err := endIt(t, ended, access.AsUser("alice"), "garden", spaces.SpacePagesMove, "shed", "old-garden"); err != nil {
		t.Fatal(err)
	}
	if log := logOf(ended, access.AsUser("alice"), "spaces/shed/old-garden/beds.md"); len(log) != 1 {
		t.Errorf("an ended space's page in shed: %d versions, want the move alone", len(log))
	}
}

// opsWiki: membersWiki (alice in dev and ops, bob in design, carol in dev
// and disabled, dana an admin in no group, vera a viewer in ops) with
// frank, an editor in no group, and the space garden that alice owns and
// bob writes in, with a page.
func opsWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := membersWiki(t)
	wk.Store.Settings().Users["frank"] = &User{Name: "frank"}
	writeSpace(t, wk, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	writeTestPage(t, wk, "spaces/garden/beds.md")
	return wk
}

// endIt: the space name ended by user as asked, with the yes.
func endIt(t *testing.T, wk *Wiki, user access.Asker, name, pages, to, folder string) (ended string, err error) {
	t.Helper()
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.Spaces.EndSpaceOp(ph, user, name, pages, to, folder, "", false)
		var ask *shared.AskError
		if !errors.As(err, &ask) {
			return
		}
		ended, err = wk.Spaces.EndSpaceOp(ph, user, name, pages, to, folder, ask.Digest(), false)
	})
	return ended, err
}

// restoreIt: the space name restored by user, said yes to as its question
// asks (RestoreSpaceOp, asked once without a yes, as a door does);
// RestoreSpaceOp's refusal where there is one.
func restoreIt(t *testing.T, wk *Wiki, user access.Asker, name string) error {
	t.Helper()
	err := wk.Spaces.RestoreSpaceOp(user, name, "")
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		return err
	}
	return wk.Spaces.RestoreSpaceOp(user, name, ask.Digest())
}

// gitOpsWiki: opsWiki with git, garden's page committed.
func gitOpsWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := opsWiki(t)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := wk.Store.GitCommit("alice", "Save", filepath.Join(wk.Store.Cfg.Data, "spaces/garden/beds.md")); err != nil {
		t.Fatal(err)
	}
	return wk
}
