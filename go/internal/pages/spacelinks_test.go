package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
)

// Every door's write of a page in a space points [[idea]] there; a link
// to a page there and one from the top stay.
func TestPointIntoSpaceOnEveryWrite(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	links := "# N\n\n[[idea]] [[x]] [[/new]] [[spaces/dev/x]]\n"

	// The editor's Done, of the text its auto-save left: the auto-save
	// writes it as typed, Done points it.
	if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, layouttest.Space("dev", "notes")), links, false); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, layouttest.Space("dev", "notes")); got != links {
		t.Errorf("an auto-save changed the text: %q", got)
	}
	if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, layouttest.Space("dev", "notes")), links, true); err != nil {
		t.Fatal(err)
	}
	want := "# N\n\n[[spaces/dev/idea|idea]] [[x]] [[/new]] [[spaces/dev/x]]\n"
	if got := spaceLinksFile(t, cn, layouttest.Space("dev", "notes")); got != want {
		t.Errorf("Done: %q, want %q", got, want)
	}

	// An assistant's new page (write_page) and its change (edit_page).
	if err := cn.CreatePageOp(ph, alice, layouttest.Own("alice", "plan"), "[[todo|To do]]\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, layouttest.Own("alice", "plan")); got != "[[spaces/~/alice/todo|To do]]\n" {
		t.Errorf("a new page: %q", got)
	}
	_, text, _, _, err := cn.ChangePagePointsOp(ph, alice, layouttest.Space("dev", "x"), "Update", "", func(old string) (string, error) {
		return old + "\n[[idea#Top]]\n", nil
	})
	if err != nil || !strings.HasSuffix(text, "[[spaces/dev/idea#Top|idea › Top]]\n") || spaceLinksFile(t, cn, layouttest.Space("dev", "x")) != text {
		t.Errorf("a change: %q, %v; the file %q", text, err, spaceLinksFile(t, cn, layouttest.Space("dev", "x")))
	}

	// A shared page's links stay as written.
	if _, text, _, _, err := cn.ChangePagePointsOp(ph, alice, "x", "Update", "", func(string) (string, error) { return links, nil }); err != nil || text != links {
		t.Errorf("a shared page: %q, %v", text, err)
	}
}

// Pointing one link into the space (the new page's editor's offer,
// LinkNewOp) changes that link alone: the page's other missing links stay
// as they are until the page is saved.
func TestPointIntoSpaceLeavesALinkNewOpsOtherLinks(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	p := moveLinkPage(t, cn, layouttest.Space("dev", "standup"), "plan]] and [[orchard")
	if _, err := cn.LinkNewOp(ph, access.AsUser("alice"), layouttest.Space("dev", "standup"), "plan"); err != nil {
		t.Fatal(err)
	}
	if got, want := storeFile(t, cn, p), "# Notes\n\nSee [[spaces/dev/plan|plan]] and [[orchard]].\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A link to a page whose name is no slug ("Meeting Notes", synced in)
// leads to it, as the page view resolves it, and stays; so does one in
// an indented block. The text Done wrote is the editor's base.
func TestPointIntoSpaceResolvesAsThePageViewDoes(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPage(t, cn, "Meeting Notes.md")
	text := "[[Meeting Notes]] [[idea]]\n\n    [[indented]]\n"
	s := draftSaveRead(cn, layouttest.Space("dev", "notes"))
	if err := cn.WriteDraft(ph, access.AsUser("alice"), s, text, true); err != nil {
		t.Fatal(err)
	}
	want := "[[Meeting Notes]] [[spaces/dev/idea|idea]]\n\n    [[indented]]\n"
	if got := spaceLinksFile(t, cn, layouttest.Space("dev", "notes")); got != want || s.Written != want {
		t.Errorf("%q, written %q; want %q", got, s.Written, want)
	}
}

// A note keeps its links as typed; filed into a group's page (Append to
// page) or moved into its folder (Move to wiki), they point into it.
func TestPointIntoSpaceWhereANoteIsFiled(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	body := "[[idea]]\n"
	note, err := cn.CreateQuicknote(ph, alice, "Idea", &body, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := cn.ChangePagePointsOp(ph, alice, note, "Update", "", func(old string) (string, error) { return old + "\n[[more]]\n", nil }); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, note); strings.Contains(got, "spaces/") {
		t.Errorf("the note's links were pointed: %q", got)
	}
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, layouttest.Space("dev", "x"), "Idea", "", noteAcrossAppendYes(cn, alice, note, layouttest.Space("dev", "x"), "Idea")); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, layouttest.Space("dev", "x")); !strings.Contains(got, "[[spaces/dev/idea|idea]]") || !strings.Contains(got, "[[spaces/dev/more|more]]") {
		t.Errorf("appended: %q", got)
	}
	other, err := cn.CreateQuicknote(ph, alice, "Plan", &body, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = cn.MoveQuicknote(ph, alice, other, layouttest.Space("dev"), "plan", false, "", "")
	moved, _, err := cn.MoveQuicknote(ph, alice, other, layouttest.Space("dev"), "plan", false, "", digestOf(err))
	if err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, moved); !strings.Contains(got, "[[spaces/dev/idea|idea]]") {
		t.Errorf("moved to %s: %q", moved, got)
	}
}

// The same [[idea]] in a paragraph and in an indented block: the one that
// renders as a link is pointed, the block's text stays, whichever comes
// first.
func TestPointIntoSpaceNotTheSameLinkInAnIndentedBlock(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	for text, want := range map[string]string{
		"[[idea]]\n\n    [[idea]]\n": "[[spaces/dev/idea|idea]]\n\n    [[idea]]\n",
		"    [[idea]]\n\n[[idea]]\n": "    [[idea]]\n\n[[spaces/dev/idea|idea]]\n",
	} {
		if got, _ := cn.pointIntoSpace(layouttest.Space("dev", "n"), text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// A change that isn't the writer's text (ChangePageOp: a task list's
// settings changed on the page) leaves the page's other links as they
// are; only a write of the writer's own text points them.
func TestPointIntoSpaceNotOnAChangeOfSettings(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, layouttest.Space("dev", "list")), "[[idea]]\n\n[[tasks: open]]\n", false); err != nil {
		t.Fatal(err)
	}
	_, text, _, err := cn.ChangePageOp(ph, alice, layouttest.Space("dev", "list"), "Change the task list's settings on", "", func(old string) (string, error) {
		return strings.Replace(old, "open", "done", 1), nil
	})
	if want := "[[idea]]\n\n[[tasks: done]]\n"; err != nil || text != want || spaceLinksFile(t, cn, layouttest.Space("dev", "list")) != want {
		t.Errorf("%q, %v, want %q", text, err, want)
	}
}

// A note appended to a page in a space has its own links pointed there;
// the page's links before it stay as they are, its writer's to point.
func TestPointIntoSpaceOnlyTheAppendedNote(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if err := cn.CreatePageOp(ph, alice, layouttest.Space("dev", "log"), "# Log\n", ""); err != nil {
		t.Fatal(err)
	}
	if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, layouttest.Space("dev", "log")), "# Log\n\n[[old]]\n", false); err != nil {
		t.Fatal(err)
	}
	body := "[[idea]]\n"
	note, err := cn.CreateQuicknote(ph, alice, "Idea", &body, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, layouttest.Space("dev", "log"), "Idea", "", noteAcrossAppendYes(cn, alice, note, layouttest.Space("dev", "log"), "Idea")); err != nil {
		t.Fatal(err)
	}
	got := spaceLinksFile(t, cn, layouttest.Space("dev", "log"))
	if !strings.HasPrefix(got, "# Log\n\n[[old]]\n") || !strings.Contains(got, "[[spaces/dev/idea|idea]]") {
		t.Errorf("appended: %q", got)
	}
}

// TestPointIntoSpaceLeavesTextUnderSpaceStores: under SpaceStores a
// page's bare link is its space's already, so the text stays as written
// and nothing is pointed at; under OneStore it is pointed, as before.
func TestPointIntoSpaceLeavesTextUnderSpaceStores(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	slug, text := layouttest.Space("dev", "n"), "[[idea]]\n"
	if got, to := cn.pointIntoSpaceIn(place.SpaceStores, slug, text); got != text || to != nil {
		t.Errorf("SpaceStores: %q, %v; want the text as it is", got, to)
	}
	if got, _ := cn.pointIntoSpaceIn(place.OneStore, slug, text); got != "[[spaces/dev/idea|idea]]\n" {
		t.Errorf("OneStore: %q", got)
	}
}
