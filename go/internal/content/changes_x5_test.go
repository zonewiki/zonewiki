package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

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
	storeLand(t, cn, "alice", "Create main/plan", map[string]string{"main/plan.md": "# Plan\n"})
	storeLand(t, cn, "alice", "Create hideout", map[string]string{layouttest.Own("alice", "hideout.md"): "# Hideout\n"})
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	move := func(from, to string) {
		t.Helper()
		_, _, asked := cn.RenamePageOp(ph, alice, from, to, "", "")
		if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", askDigest(t, asked)); err != nil {
			t.Fatal(err)
		}
	}
	told := func(want string) { // the newest row's words
		t.Helper()
		said := pastContentChangesSay(cn, "bob")
		if first, _, _ := strings.Cut(said, "\n"); first != want {
			t.Errorf("bob reads %q, want %q", first, want)
		}
		if strings.Contains(said, "hideout") || strings.Contains(said, "alice") {
			t.Errorf("bob's Changes name the side he doesn't see:\n%s", said)
		}
	}
	// The move is a version of each space's own repository, main's part in
	// its words; in a wiki kept in one store it is one, told in part.
	out, in := commitwords.PageMovedAway.Say("main/plan"), commitwords.PageMovedHere.Say("main/idea")
	if store.OpenerInUse() != nil {
		out, in = commitwords.PageMovedOut.Say("main/plan"), commitwords.MovedInMessage
	}
	move("main/plan", layouttest.Own("alice", "plan"))
	told(out)
	move(layouttest.Own("alice", "hideout"), "main/idea")
	told(in)
}
