package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// x5MoveOne: the page file from moved to to in one version of user's
// with message: on git renamed on disk and committed (git's rename
// detection finds the move), on another store landed as a move.
func x5MoveOne(t *testing.T, cn *Content, user, message, from, to string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		x5Moves(t, cn, user, message, []string{from}, func(string) string { return to })
		return
	}
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	if err := os.MkdirAll(filepath.Dir(at(to)), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(at(from), at(to)); err != nil {
		t.Fatal(err)
	}
	if err := storeCommit(t, cn, user, message, at(from), at(to)); err != nil {
		t.Fatal(err)
	}
}

// A move of which bob sees one side only reads to him in Changes as what
// he sees: a page moved out of the main space into alice's own is named
// by its old name, the one he saw; a page moved in from alice's space
// says it came from another space, never its old name, her space, or the
// version's message naming them (What a commit says to whom in
// docs/spec/rendering.md).
func TestAMoveSeenFromOneSideIsToldAsThatSide(t *testing.T) {
	t.Parallel()
	user := func(name string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	cn, _ := configContent(t, user("alice")+user("bob"))
	storetest.GitOn(t, cn.Store, "~/alice/home", "~/bob/home")
	storeLand(t, cn, "alice", "Create pages", map[string]string{
		"main/plan.md": "# Plan\n", layouttest.Own("alice", "hideout.md"): "# Hideout\n",
	})
	x5MoveOne(t, cn, "alice", "Move plan to ~/alice/home/plan", "plan.md", layouttest.Own("alice", "plan.md"))
	if said := strings.Split(pastContentChangesSay(cn, "bob"), "\n")[0]; said != commitwords.PageMovedOut.Say("plan") {
		t.Errorf("bob reads the move out as %q, want %q", said, commitwords.PageMovedOut.Say("plan"))
	}
	x5MoveOne(t, cn, "alice", "Move ~/alice/home/hideout to idea", layouttest.Own("alice", "hideout.md"), "idea.md")
	said := pastContentChangesSay(cn, "bob")
	if first := strings.Split(said, "\n")[0]; first != commitwords.MovedInMessage {
		t.Errorf("bob reads the move in as %q, want %q", first, commitwords.MovedInMessage)
	}
	if strings.Contains(said, "hideout") || strings.Contains(said, "alice") {
		t.Errorf("bob's Changes name the side he doesn't see:\n%s", said)
	}
}
