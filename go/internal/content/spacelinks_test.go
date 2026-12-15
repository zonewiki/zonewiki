package content

// Content's own tests of a write pointing a space's bare links to missing
// pages into its space (pointIntoSpace): the editor's Done, an
// assistant's new page and its change of a page get it; an auto-save, a
// shared page and an import don't.

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// spaceLinksFile: the text of the page slug in cn's wiki.
func spaceLinksFile(t *testing.T, cn *Content, slug string) string {
	t.Helper()
	return storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md")))
}

// Every door's write of a page in a space points [[idea]] there; a link
// to a page there and one from the top stay.
func TestPointIntoSpaceOnEveryWrite(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	links := "# N\n\n[[idea]] [[x]] [[/new]] [[spaces/dev/x]]\n"

	// The editor's Done, of the text its auto-save left: the auto-save
	// writes it as typed, Done points it.
	if err := cn.WriteDraft(alice, draftSaveRead(cn, "spaces/dev/notes"), links, false); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, "spaces/dev/notes"); got != links {
		t.Errorf("an auto-save changed the text: %q", got)
	}
	if err := cn.WriteDraft(alice, draftSaveRead(cn, "spaces/dev/notes"), links, true); err != nil {
		t.Fatal(err)
	}
	want := "# N\n\n[[spaces/dev/idea|idea]] [[x]] [[/new]] [[spaces/dev/x]]\n"
	if got := spaceLinksFile(t, cn, "spaces/dev/notes"); got != want {
		t.Errorf("Done: %q, want %q", got, want)
	}

	// An assistant's new page (write_page) and its change (edit_page).
	if err := cn.CreatePageOp(alice, "spaces/~/alice/plan", "[[todo|To do]]\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, "spaces/~/alice/plan"); got != "[[spaces/~/alice/todo|To do]]\n" {
		t.Errorf("a new page: %q", got)
	}
	_, text, _, _, err := cn.ChangePagePointsOp(alice, "spaces/dev/x", "Update", "", func(old string) (string, error) {
		return old + "\n[[idea#Top]]\n", nil
	})
	if err != nil || !strings.HasSuffix(text, "[[spaces/dev/idea#Top|idea › Top]]\n") || spaceLinksFile(t, cn, "spaces/dev/x") != text {
		t.Errorf("a change: %q, %v; the file %q", text, err, spaceLinksFile(t, cn, "spaces/dev/x"))
	}

	// A shared page's links stay as written.
	if _, text, _, _, err := cn.ChangePagePointsOp(alice, "x", "Update", "", func(string) (string, error) { return links, nil }); err != nil || text != links {
		t.Errorf("a shared page: %q, %v", text, err)
	}
}

// Pointing one link into the space (the new page's editor's offer,
// LinkNewOp) changes that link alone: the page's other missing links stay
// as they are until the page is saved.
func TestPointIntoSpaceLeavesALinkNewOpsOtherLinks(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	p := moveLinkPage(t, cn, "spaces/dev/standup", "plan]] and [[orchard")
	if _, err := cn.LinkNewOp(access.AsUser("alice"), "spaces/dev/standup", "plan"); err != nil {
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
	movesPage(t, cn, "Meeting Notes.md")
	text := "[[Meeting Notes]] [[idea]]\n\n    [[indented]]\n"
	s := draftSaveRead(cn, "spaces/dev/notes")
	if err := cn.WriteDraft(access.AsUser("alice"), s, text, true); err != nil {
		t.Fatal(err)
	}
	want := "[[Meeting Notes]] [[spaces/dev/idea|idea]]\n\n    [[indented]]\n"
	if got := spaceLinksFile(t, cn, "spaces/dev/notes"); got != want || s.Written != want {
		t.Errorf("%q, written %q; want %q", got, s.Written, want)
	}
}

// A note keeps its links as typed; filed into a group's page (Append to
// page) or moved into its folder (Move to wiki), they point into it.
func TestPointIntoSpaceWhereANoteIsFiled(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	body := "[[idea]]\n"
	note, err := cn.CreateQuicknote(alice, "Idea", &body, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := cn.ChangePagePointsOp(alice, note, "Update", "", func(old string) (string, error) { return old + "\n[[more]]\n", nil }); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, note); strings.Contains(got, "spaces/") {
		t.Errorf("the note's links were pointed: %q", got)
	}
	if _, _, _, err := cn.AppendQuicknote(alice, note, "spaces/dev/x", "Idea", ""); err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, "spaces/dev/x"); !strings.Contains(got, "[[spaces/dev/idea|idea]]") || !strings.Contains(got, "[[spaces/dev/more|more]]") {
		t.Errorf("appended: %q", got)
	}
	other, err := cn.CreateQuicknote(alice, "Plan", &body, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = cn.MoveQuicknote(alice, other, "spaces/dev", "plan", false, "", "")
	moved, _, err := cn.MoveQuicknote(alice, other, "spaces/dev", "plan", false, "", digestOf(err))
	if err != nil {
		t.Fatal(err)
	}
	if got := spaceLinksFile(t, cn, moved); !strings.Contains(got, "[[spaces/dev/idea|idea]]") {
		t.Errorf("moved to %s: %q", moved, got)
	}
}

// A draft committed on its author's behalf (before another member's
// write, before Zonewiki exits idle) is committed as typed: the file stays
// what the author's editor holds, so the other's save and the author's
// next one go through, nothing refused as changed meanwhile; the author's
// Done points its links.
func TestPointIntoSpaceNotWhenADraftIsCommittedForItsAuthor(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	typed := "start\n[[idea]]\n"
	for _, slug := range []string{"spaces/dev/left", "spaces/dev/taken", "spaces/dev/saved"} {
		if err := cn.CreatePageOp(alice, slug, "start\n", ""); err != nil {
			t.Fatal(err)
		}
		if err := cn.WriteDraft(alice, draftSaveRead(cn, slug), typed, false); err != nil {
			t.Fatal(err)
		}
	}
	// carol's auto-save and Done, each committing alice's draft first.
	if err := cn.WriteDraft(carol, draftSaveRead(cn, "spaces/dev/taken"), typed+"carol\n", false); err != nil {
		t.Errorf("carol's auto-save over alice's draft: %v", err)
	}
	if err := cn.WriteDraft(carol, draftSaveRead(cn, "spaces/dev/saved"), typed+"carol\n", true); err != nil {
		t.Errorf("carol's Done over alice's draft: %v", err)
	}
	if got, want := spaceLinksFile(t, cn, "spaces/dev/saved"), "start\n[[spaces/dev/idea|idea]]\ncarol\n"; got != want {
		t.Errorf("carol's Done: %q, want %q", got, want)
	}
	cn.CommitDrafts()
	if got := spaceLinksFile(t, cn, "spaces/dev/left"); got != typed {
		t.Errorf("committed at the exit: %q, want it as typed", got)
	}
	if held, err := cn.IsUncommitted(cn.SafePath("spaces/dev/left")); held || err != nil {
		t.Errorf("left uncommitted (%v)", err)
	}
	// alice's editor goes on from the file it holds: her Done points it.
	s := draftSaveRead(cn, "spaces/dev/left")
	if err := cn.WriteDraft(alice, s, typed, true); err != nil {
		t.Fatal(err)
	}
	if got, want := spaceLinksFile(t, cn, "spaces/dev/left"), "start\n[[spaces/dev/idea|idea]]\n"; got != want {
		t.Errorf("alice's Done: %q, want %q", got, want)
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
		if got, _ := cn.PointIntoSpace("spaces/dev/n", text); got != want {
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
	alice := access.AsUser("alice")
	if err := cn.WriteDraft(alice, draftSaveRead(cn, "spaces/dev/list"), "[[idea]]\n\n[[tasks: open]]\n", false); err != nil {
		t.Fatal(err)
	}
	_, text, _, err := cn.ChangePageOp(alice, "spaces/dev/list", "Change the task list's settings on", "", func(old string) (string, error) {
		return strings.Replace(old, "open", "done", 1), nil
	})
	if want := "[[idea]]\n\n[[tasks: done]]\n"; err != nil || text != want || spaceLinksFile(t, cn, "spaces/dev/list") != want {
		t.Errorf("%q, %v, want %q", text, err, want)
	}
}

// A note appended to a page in a space has its own links pointed there;
// the page's links before it stay as they are, its writer's to point.
func TestPointIntoSpaceOnlyTheAppendedNote(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	if err := cn.CreatePageOp(alice, "spaces/dev/log", "# Log\n", ""); err != nil {
		t.Fatal(err)
	}
	if err := cn.WriteDraft(alice, draftSaveRead(cn, "spaces/dev/log"), "# Log\n\n[[old]]\n", false); err != nil {
		t.Fatal(err)
	}
	body := "[[idea]]\n"
	note, err := cn.CreateQuicknote(alice, "Idea", &body, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.AppendQuicknote(alice, note, "spaces/dev/log", "Idea", ""); err != nil {
		t.Fatal(err)
	}
	got := spaceLinksFile(t, cn, "spaces/dev/log")
	if !strings.HasPrefix(got, "# Log\n\n[[old]]\n") || !strings.Contains(got, "[[spaces/dev/idea|idea]]") {
		t.Errorf("appended: %q", got)
	}
}
