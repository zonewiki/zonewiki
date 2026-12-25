package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// Undo all of an assistant's run takes the commits Zonewiki wrote for its
// user through that connection: a commit by hand as "alice <other@x>",
// with the same Assistant trailer, is no part of alice's assistant's run.
func TestAnAssistantsRunTakesNoHandCommitInItsUsersName(t *testing.T) {
	storeOnDiskOnly(t, "a commit made by hand with git, under another address")
	t.Parallel()
	cn := moveHistoryContent(t)
	alice := access.AsUser("alice")
	trailers := history.CommitTrailers("Claude", "")
	first := moveCommitText(t, cn, "alice", "main/a.md", "# A\n", "Create a"+trailers)
	second := moveCommitText(t, cn, "alice", "main/b.md", "# B\n", "Create b"+trailers)
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if r := storetest.GitIn(t, cn.Store, "main", "add", "--", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := storetest.GitIn(t, cn.Store, "main", "commit", "-q", "--author", "alice <other@x>", "-m", "Create c"+trailers, "--", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	hand := accesstest.Head(t, cn.Access)
	entries, err := cn.WikiChanges(alice, history.ChangesOf{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	offers := cn.UndoOffers(alice, entries, cn.TasksOfChanges(alice, entries, false))
	if got := offers[storage.VersionAt{Store: "main", ID: storage.Version(hand)}].Session; len(got) != 0 {
		t.Errorf("the hand commit leads a run: %v", got)
	}
	if got := offers[storage.VersionAt{Store: "main", ID: storage.Version(second)}].Session; len(got) != 2 || string(got[0].ID) != second || string(got[1].ID) != first {
		t.Errorf("alice's assistant's run: %v, want %s, %s", got, second, first)
	}
}
