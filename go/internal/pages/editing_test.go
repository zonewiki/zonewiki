package pages

import (
	"fmt"
	"reflect"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// editingReq: a request of user's, as the editor's poll makes it.
func editingReq(user string) *shared.Req { return &shared.Req{User: access.AsUser(user)} }

// Who edits a page is noted for a writer of it alone and told to who sees
// it, never the asker itself; a section's heading line gives its text.
func TestEditingNowIsToldWhoSeesThePage(t *testing.T) {
	cn := importOpContent(t)
	at := time.Unix(1_000_000, 0)
	alice, bob, vera := editingReq("alice"), editingReq("bob"), editingReq("vera")
	cn.SeenEditing(bob, "a", "## Setup ##", at)
	cn.SeenEditing(alice, "a", "", at)
	cn.SeenEditing(vera, "a", "", at) // a viewer: may not write
	cn.SeenEditing(editingReq(store.Visitor), "a", "", at)
	cn.SeenEditing(&shared.Req{User: access.AsUser("carol"), Sharing: true}, "a", "", at)
	cn.SeenEditing(&shared.Req{}, "a", "", at)
	cn.SeenEditing(nil, "a", "", at)
	cn.SeenEditing(alice, "spaces/~/alice/mine", "## C#", at)
	cn.SeenEditing(bob, "spaces/~/alice/mine", "", at) // not his to write
	for _, c := range []struct {
		name string
		rq   *shared.Req
		slug string
		want []EditingUser
	}{
		{"to alice", alice, "a", []EditingUser{{"bob", "Setup"}}},
		{"to bob", bob, "a", []EditingUser{{"alice", ""}}},
		{"to a viewer", vera, "a", []EditingUser{{"alice", ""}, {"bob", "Setup"}}},
		{"to a visitor", editingReq(store.Visitor), "a", nil},
		{"in sharing mode", &shared.Req{User: access.AsUser("vera"), Sharing: true}, "a", nil},
		{"to no user", &shared.Req{}, "a", nil},
		{"to no request", nil, "a", nil},
		{"a page bob doesn't see", bob, "spaces/~/alice/mine", nil},
		{"one's own page, alone on it", alice, "spaces/~/alice/mine", nil},
	} {
		if got := cn.EditingNow(c.rq, c.slug, at); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if !cn.IsEditingNow(alice, "a", "bob", at) || cn.IsEditingNow(bob, "a", "bob", at) || cn.IsEditingNow(editingReq(store.Visitor), "a", "bob", at) {
		t.Error("IsEditingNow doesn't follow EditingNow")
	}
	cn.SeenEditing(alice, "a", "## C#", at)
	if got := cn.EditingNow(bob, "a", at); !reflect.DeepEqual(got, []EditingUser{{"alice", "C#"}}) {
		t.Errorf("alice's section: %v", got)
	}
}

// An editor not seen for 30 s, or gone by a save on leaving, is no
// longer editing; a clock set back drops the note too; past the cap, a
// new page's note sweeps every old one.
func TestEditingNowForgetsEditorsGone(t *testing.T) {
	cn := importOpContent(t)
	at := time.Unix(1_000_000, 0)
	alice, bob := editingReq("alice"), editingReq("bob")
	cn.SeenEditing(bob, "a", "", at)
	if got := cn.EditingNow(alice, "a", at.Add(editingFor)); len(got) != 1 {
		t.Errorf("seen 30 s ago: %v", got)
	}
	if got := cn.EditingNow(alice, "a", at.Add(editingFor+time.Second)); got != nil {
		t.Errorf("seen 31 s ago: %v", got)
	}
	if len(cn.editing.by) != 0 {
		t.Errorf("an old note kept: %v", cn.editing.by)
	}
	cn.SeenEditing(bob, "a", "", at)
	if got := cn.EditingNow(alice, "a", at.Add(-time.Second)); got != nil {
		t.Errorf("the clock set back: %v", got)
	}
	cn.SeenEditing(bob, "a", "", at)
	cn.LeftEditing(alice, "a") // not hers to drop
	cn.LeftEditing(nil, "a")
	if got := cn.EditingNow(alice, "a", at); len(got) != 1 {
		t.Errorf("dropped by another: %v", got)
	}
	cn.LeftEditing(bob, "a")
	if got := cn.EditingNow(alice, "a", at); got != nil {
		t.Errorf("after bob left: %v", got)
	}
	for i := range editingCap {
		cn.SeenEditing(bob, fmt.Sprint("p", i), "", at)
	}
	later := at.Add(time.Minute)
	cn.SeenEditing(bob, "fresh", "", later)
	if len(cn.editing.by) != 1 {
		t.Errorf("past the cap, %d pages kept, want the new one alone", len(cn.editing.by))
	}
}

// A section's heading line gives its text: marks and a closing sequence
// gone, a # in the text kept, a long one cut.
func TestEditingSectionIsItsHeadingsText(t *testing.T) {
	for line, want := range map[string]string{
		"## Setup":       "Setup",
		"  ### Setup ##": "Setup",
		"## C#":          "C#",
		"##":             "",
		"Setup":          "",
		"":               "",
	} {
		if got := headingText(line); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
	cn := importOpContent(t)
	long := "## " + fmt.Sprintf("%0200d", 0)
	cn.SeenEditing(editingReq("bob"), "a", long, time.Unix(1, 0))
	if got := cn.EditingNow(editingReq("alice"), "a", time.Unix(1, 0)); len(got) != 1 || len([]rune(got[0].Section)) != editingSectionMax {
		t.Errorf("a long heading: %v", got)
	}
}
