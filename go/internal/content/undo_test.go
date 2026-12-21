package content

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// fillerCommits: n commits after HEAD, each changing filler.md (one
// git fast-import), checked out.
func fillerCommits(t *testing.T, cn *Content, n int) {
	t.Helper()
	branch, head := moveGitIn(t, cn, "symbolic-ref", "--short", "HEAD"), moveGitIn(t, cn, "rev-parse", "HEAD")
	var stream strings.Builder
	for i := range n {
		msg, text := fmt.Sprintf("Filler %d", i), fmt.Sprintf("# Filler\n\n%d\n", i)
		fmt.Fprintf(&stream, "commit refs/heads/%s\ncommitter Zonewiki <zonewiki@localhost> %d +0000\ndata %d\n%s\n", branch, 1767225600+i, len(msg), msg)
		if i == 0 {
			fmt.Fprintf(&stream, "from %s\n", head)
		}
		fmt.Fprintf(&stream, "M 100644 inline filler.md\ndata %d\n%s\n", len(text), text)
	}
	if r := cn.RunGitIn(history.GitTimeout, stream.String(), "fast-import", "--quiet", "--force"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	moveGitIn(t, cn, "reset", "-q", "--hard")
}

// Changes offers Undo (UndoOffers) for a commit exactly where an undo asked
// directly (the route, undo_changes: UndoChangesOp, CheckUndo without the
// write) goes through, commit kind by commit kind and asker by asker:
// both ask UndoRefusal, and the direct ask adds only what needs the
// attempt, a conflict, which none of these rows has. A task file changed
// by hand and committed, with no Task trailers (the kind seen offered no
// Undo that a direct ask undid), is offered now; a commit older than the
// wiki's latest 1,000 is refused directly too. A commit the asker doesn't
// see answers as one that isn't there.
func TestUndoIsOfferedWhereTheAskGoesThrough(t *testing.T) {
	storeOnDiskOnly(t, "rows made with git: fast-imported fillers, a git mv, a .zone/ file tracked then untracked")
	t.Parallel()
	cn := importOpContent(t) // alice in dev, bob, vera a viewer
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	commit := func(author, msg string, files ...string) string {
		t.Helper()
		var paths []string
		for i := 0; i+1 < len(files); i += 2 {
			if err := os.MkdirAll(filepath.Dir(at(files[i])), 0o777); err != nil || os.WriteFile(at(files[i]), []byte(files[i+1]), 0o666) != nil {
				t.Fatal(files[i])
			}
			paths = append(paths, at(files[i]))
		}
		if err := cn.GitCommit(author, msg, paths...); err != nil {
			t.Fatal(err)
		}
		return headSHA(t, cn)
	}
	rows := map[string]string{}
	rows["past the 1,000"] = commit("alice", "Update notes/old", "notes/old.md", "# Old\n\nedited\n")
	commit("alice", "Create groups/dev/x", "groups/dev/x.md", "# X\n")
	fillerCommits(t, cn, history.UndoWindow)
	ph := sharedtest.HoldPages(t, cn)
	mow := newTestTask(t, ph, cn, "alice", "Mow", false)
	rows["a task changed again since"] = headSHA(t, cn)
	newTestTask(t, ph, cn, "alice", "Water", true)
	rows["a task change"] = headSHA(t, cn)
	var team string
	var b []byte
	for _, rel := range strings.Fields(cn.RunGit("show", "--name-only", "--format=", rows["a task changed again since"]).Stdout) {
		if text, err := os.ReadFile(at(rel)); err == nil && strings.Contains(string(text), `"Mow"`) {
			team, b = rel, text
		}
	}
	if team == "" {
		t.Fatal("no task file holds Mow")
	}
	rows["a task file changed by hand"] = commit("", "Update "+team, team, strings.Replace(string(b), `"Mow"`, `"Mow the lawn"`, 1))
	rows["a page change"] = commit("alice", "Update garden", "garden.md", "# Garden\n")
	rows["another user's change"] = commit("bob", "Update shed", "shed.md", "# Shed\n")
	rows["a mixed-place commit"] = commit("alice", "Update two pages", "notes/m.md", "# M\n", place.OneStore.UserFolder("alice")+"/m.md", "# Mine\n")
	rows["the upgrade's links (by its subject)"] = commit("", pages.SpacesLinksMessage, "notes/l.md", "# L\n")
	rows["the upgrade's links, with an assistant's mark"] = commit("", pages.SpacesLinksMessage+" "+history.AssistantMark+"\n\n"+history.ViaTrailerKey+": Claude", "notes/k.md", "# K\n")
	moveGitIn(t, cn, "mv", "groups/dev/x.md", "notes/x.md")
	moveGitIn(t, cn, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	rows["the upgrade's move (from an old folder)"] = headSHA(t, cn)
	if err := os.WriteFile(cn.StatePath("stray.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	moveGitIn(t, cn, "add", "-f", ".zone/stray.txt")
	moveGitIn(t, cn, "commit", "-q", "-m", "Track a stray file")
	cn.UntrackState()
	rows["the .zone/ untracking"] = headSHA(t, cn)
	if mow == nil {
		t.Fatal("no task")
	}

	alice, bob, vera, readOnly := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("vera"), access.Asker{Name: "alice", ReadOnly: true}
	askers := map[string]access.Asker{"alice": alice, "bob": bob, "vera (a viewer)": vera, "alice read-only": readOnly}
	may := map[string][]string{ // the rows each asker may undo; every other is refused, both ways
		"a page change":               {"alice", "bob"},
		"another user's change":       {"alice", "bob"},
		"a task change":               {"alice"},
		"a task file changed by hand": {"alice", "bob"},
		"a mixed-place commit":        {"alice"},
	}
	unseen := map[string][]string{ // the rows answered as a change that isn't there
		"a task change": {"bob"}, "a mixed-place commit": {"bob"},
		"the .zone/ untracking": {"alice", "bob"},
	}
	for name, user := range askers {
		entries := must(cn.WikiChanges(user, history.ChangesOf{}, history.UndoWindow+50))
		offers := cn.UndoOffers(user, entries, cn.TasksOfChanges(user, entries, false))
		for row, sha := range rows {
			offered, err := string(offers[storage.VersionAt{ID: storage.Version(sha)}].Undo.ID) != "", cn.CheckUndo(user, versionAtMain(t, cn, sha))
			if offered != (err == nil) {
				t.Errorf("%s, %s: offered %v, asked directly: %v", row, name, offered, err)
			}
			if want := slices.Contains(may[row], name); (err == nil) != want {
				t.Errorf("%s, %s: undone %v, want %v (%v)", row, name, err == nil, want, err)
			}
			missing := strings.Repeat("ab", 20)
			if none := cn.CheckUndo(user, versionAtMain(t, cn, missing)); slices.Contains(unseen[row], name) &&
				(err == nil || err.Error() != strings.Replace(none.Error(), missing, sha, 1)) {
				t.Errorf("%s, %s: refused as %v, not as a change that isn't there", row, name, err)
			}
		}
	}
	// A move out of groups/ is a move in the main space, whose members see
	// it and are told to rename the page back.
	for _, user := range []access.Asker{alice, bob} {
		if err := cn.CheckUndo(user, versionAtMain(t, cn, rows["the upgrade's move (from an old folder)"])); err == nil || !strings.Contains(err.Error(), "rename it back") {
			t.Errorf("%s: the undo of a move out of groups/: %v", user.Name, err)
		}
	}
	if err := cn.CheckUndo(alice, versionAtMain(t, cn, rows["past the 1,000"])); err == nil || !strings.Contains(err.Error(), "latest 1000 changes") {
		t.Errorf("an undo of a change past the 1,000: %v", err)
	}
	if _, err := cn.UndoChangesOp(ph, alice, versionAtMain(t, cn, rows["a task file changed by hand"]), "", nil); err != nil || !strings.Contains(fileText(t, at(team)), `"Mow"`) {
		t.Errorf("the undo of the task file changed by hand: %v", err)
	}
}
