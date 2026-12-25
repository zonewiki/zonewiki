package content

// Content's own tests of pointing a link at another page (LinkNewOp,
// RelinkOp) and of what a tag's rename is asked first (CheckTagRename):
// each says who may and who is refused, and that a refusal writes nothing.

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// moveTaggedTask: a task of user's tagged tags, in their private list own
// (private) or in the shared list team.
func moveTaggedTask(t *testing.T, ph shared.PagesHeld, cn *Content, user, title string, private bool, tags ...string) {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	data.Set("tags", tags)
	if private {
		data.Set("list", ownList(t, ph, cn, user))
	} else {
		data.Set("list", teamList(t, ph, cn, user))
	}
	if _, err := cn.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say()); err != nil {
		t.Fatal(err)
	}
}

// A tag's rename is asked of what the user sees: their own private tag and
// a shared one go; another user's private tag is one that isn't there; a
// new name in use is refused unless they merge; a name that is empty or
// would end an embed's value is refused.
func TestCheckTagRenameGoesByWhatTheUserSees(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	moveTaggedTask(t, ph, cn, "alice", "Mine", true, "urgent")
	moveTaggedTask(t, ph, cn, "alice", "Later", true, "soon")
	moveTaggedTask(t, ph, cn, "bob", "Ours", false, "shared")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")

	for _, c := range []struct {
		who            access.Asker
		tag, to, which string
	}{
		{alice, "urgent", "asap", "her own private tag"},
		{alice, "shared", "common", "a shared tag"},
		{bob, "shared", "common", "his shared tag"},
		{alice, "urgent", "soon", ""}, // merge, below
	} {
		merge := c.which == ""
		plan, err := cn.CheckTagRename(c.who, c.tag, c.to, merge)
		if err != nil || plan == nil || plan.Old != c.tag {
			t.Errorf("%s: %s → %s (%s): %v", c.who.Name, c.tag, c.to, c.which, err)
		}
	}
	for _, c := range []struct {
		who     access.Asker
		tag, to string
		kind    refusal.Refusal
		why     string
	}{
		{bob, "urgent", "asap", refusal.RefusedNotFound, "alice's private tag"},
		{alice, "nothing", "asap", refusal.RefusedNotFound, "a tag no one has"},
		{alice, "urgent", "soon", refusal.RefusedExists, "soon is in use, no merge"},
		{alice, "urgent", "", 0, "no new name"},
		{alice, "", "asap", 0, "no tag"},
		{alice, "urgent", "a,b", 0, "a comma ends an embed's value"},
		{alice, "urgent", "urgent", refusal.RefusedUnchanged, "the same name"},
	} {
		if plan, err := cn.CheckTagRename(c.who, c.tag, c.to, false); err == nil || (c.kind != 0 && !storetest.RefusedWith(err, c.kind)) {
			t.Errorf("%s: %s → %s (%s): %v, %v; want refused", c.who.Name, c.tag, c.to, c.why, plan, err)
		}
	}
	// What the check found on pages is told only where the user sees it.
	accesstest.WritePages(t, cn.Access, layouttest.Own("bob", "list"))
	accesstest.ByHand(t, cn.Access, layouttest.Own("bob", "list.md"), plaintest.TextPtr("# L\n\n[[tasks: tag=shared]]\n"))
	accesstest.ByHand(t, cn.Access, "main/board.md", plaintest.TextPtr("# B\n\n[[tasks: tag=shared]]\n"))
	plan, err := cn.CheckTagRename(alice, "shared", "common", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.VisibleSlugs(cn, alice); !slices.Contains(got, "main/board") || slices.Contains(got, layouttest.Own("bob", "list")) {
		t.Errorf("alice is told of %v: main/board, never bob's private page", got)
	}
}
