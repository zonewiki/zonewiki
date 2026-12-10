package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/content"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
)

// fillerCommits: n commits after HEAD, each changing filler.md (one
// git fast-import), checked out.
func fillerCommits(t *testing.T, wk *Wiki, n int) {
	t.Helper()
	branch, head := gitIn(t, wk, "symbolic-ref", "--short", "HEAD"), gitIn(t, wk, "rev-parse", "HEAD")
	var stream strings.Builder
	for i := range n {
		msg, text := fmt.Sprintf("Filler %d", i), fmt.Sprintf("# Filler\n\n%d\n", i)
		fmt.Fprintf(&stream, "commit refs/heads/%s\ncommitter Zonewiki <zonewiki@localhost> %d +0000\ndata %d\n%s\n", branch, 1767225600+i, len(msg), msg)
		if i == 0 {
			fmt.Fprintf(&stream, "from %s\n", head)
		}
		fmt.Fprintf(&stream, "M 100644 inline filler.md\ndata %d\n%s\n", len(text), text)
	}
	if r := wk.RunGitIn(history.GitTimeout, stream.String(), "fast-import", "--quiet", "--force"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	gitIn(t, wk, "reset", "-q", "--hard")
}

// Changes offers Undo (UndoOffers) for a commit exactly where an undo asked
// directly (the route, undo_changes: UndoChangesOp, CheckUndo without the
// write) goes through, commit kind by commit kind and asker by asker:
// both ask undoRefusal, and the direct ask adds only what needs the
// attempt, a conflict, which none of these rows has. A task file changed
// by hand and committed, with no Task trailers (the kind seen offered no
// Undo that a direct ask undid), is offered now; a commit older than the
// wiki's latest 1,000 is refused directly too. A commit the asker doesn't
// see answers as one that isn't there.
func TestUndoIsOfferedWhereTheAskGoesThrough(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t) // alice in dev, bob, vera a viewer
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	commit := func(author, msg string, files ...string) string {
		t.Helper()
		var paths []string
		for i := 0; i+1 < len(files); i += 2 {
			if err := os.MkdirAll(filepath.Dir(at(files[i])), 0o777); err != nil || os.WriteFile(at(files[i]), []byte(files[i+1]), 0o666) != nil {
				t.Fatal(files[i])
			}
			paths = append(paths, at(files[i]))
		}
		if err := wk.GitCommit(author, msg, paths...); err != nil {
			t.Fatal(err)
		}
		return headSHA(t, wk)
	}
	rows := map[string]string{}
	rows["past the 1,000"] = commit("alice", "Update notes/old", "notes/old.md", "# Old\n\nedited\n")
	commit("alice", "Create groups/dev/x", "groups/dev/x.md", "# X\n")
	fillerCommits(t, wk, history.UndoWindow)
	mow := newTestTask(t, wk, "alice", "Mow", false)
	rows["a task changed again since"] = headSHA(t, wk)
	newTestTask(t, wk, "alice", "Water", true)
	rows["a task change"] = headSHA(t, wk)
	var team string
	var b []byte
	for _, rel := range strings.Fields(wk.RunGit("show", "--name-only", "--format=", rows["a task changed again since"]).Stdout) {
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
	rows["a mixed-place commit"] = commit("alice", "Update two pages", "notes/m.md", "# M\n", place.UserFolder("alice")+"/m.md", "# Mine\n")
	rows["the upgrade's links (by its subject)"] = commit("", content.SpacesLinksMessage, "notes/l.md", "# L\n")
	rows["the upgrade's links, with an assistant's mark"] = commit("", content.SpacesLinksMessage+" "+history.AssistantMark+"\n\n"+history.ViaTrailerKey+": Claude", "notes/k.md", "# K\n")
	gitIn(t, wk, "mv", "groups/dev/x.md", "notes/x.md")
	gitIn(t, wk, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	rows["the upgrade's move (from an old folder)"] = headSHA(t, wk)
	if err := os.WriteFile(wk.StatePath("stray.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wk, "add", "-f", ".zone/stray.txt")
	gitIn(t, wk, "commit", "-q", "-m", "Track a stray file")
	wk.UntrackState()
	rows["the .zone/ untracking"] = headSHA(t, wk)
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
		entries := must(wk.WikiChanges(user, ChangesOf{}, history.UndoWindow+50))
		offers := wk.UndoOffers(user, entries, wk.TasksOfChanges(user, entries, false))
		for row, sha := range rows {
			offered, err := offers[sha].Undo != "", wk.CheckUndo(user, []string{sha})
			if offered != (err == nil) {
				t.Errorf("%s, %s: offered %v, asked directly: %v", row, name, offered, err)
			}
			if want := slices.Contains(may[row], name); (err == nil) != want {
				t.Errorf("%s, %s: undone %v, want %v (%v)", row, name, err == nil, want, err)
			}
			missing := strings.Repeat("ab", 20)
			if none := wk.CheckUndo(user, []string{missing}); slices.Contains(unseen[row], name) &&
				(err == nil || err.Error() != strings.Replace(none.Error(), missing, sha, 1)) {
				t.Errorf("%s, %s: refused as %v, not as a change that isn't there", row, name, err)
			}
		}
	}
	// A move out of groups/ is a move in the main space, whose members see
	// it and are told to rename the page back.
	for _, user := range []access.Asker{alice, bob} {
		if err := wk.CheckUndo(user, []string{rows["the upgrade's move (from an old folder)"]}); err == nil || !strings.Contains(err.Error(), "rename it back") {
			t.Errorf("%s: the undo of a move out of groups/: %v", user.Name, err)
		}
	}
	if err := wk.CheckUndo(alice, []string{rows["past the 1,000"]}); err == nil || !strings.Contains(err.Error(), "latest 1000 changes") {
		t.Errorf("an undo of a change past the 1,000: %v", err)
	}
	if _, err := wk.UndoChangesOp(alice, []string{rows["a task file changed by hand"]}, "", nil); err != nil || !strings.Contains(fileText(t, at(team)), `"Mow"`) {
		t.Errorf("the undo of the task file changed by hand: %v", err)
	}
}
