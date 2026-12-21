package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// plainLinksWiki: spacesSpacedWikiOn's wiki of pages, alice a user of it
// and the owner of dev, with history, as a move across stores needs.
func plainLinksWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	w := spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	w.Content.Cfg.Caps.History = true
	if err := w.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, w, "dev", "members = alice:owns\n")
	return w
}

// A space's end whose move would write a link as its words is refused,
// nothing written and the space not ended: the yes to the end's question
// lists no plain link. dev/x's link to a page dev doesn't hold still
// names dev, which not everyone in main sees.
func TestPlainLinksEndRefused(t *testing.T) {
	t.Parallel()
	w := plainLinksWiki(t, map[string]string{"dev/x": "# X\n\n[[missing]]\n", "main/z": "# Z\n"})
	alice := access.AsUser("alice")
	var err error
	w.WithPagesLocked(func(ph shared.PagesHeld) {
		var ask *shared.AskError
		if _, err := w.EndSpaceOp(ph, alice, "dev", SpacePagesMove, place.MainSpaceFile, "old-dev", "", false); !errors.As(err, &ask) {
			t.Fatalf("not asked: %v", err)
		}
		_, err = w.EndSpaceOp(ph, alice, "dev", SpacePagesMove, place.MainSpaceFile, "old-dev", ask.Digest(), false)
	})
	if ask := (*shared.AskError)(nil); !errors.As(err, &ask) || !strings.Contains(ask.Facts, "[[missing]]") {
		t.Fatalf("ended with a link made plain: %v", err)
	}
	if got, _ := spacesPageText(t, w, "dev/x"); !strings.Contains(got, "[[missing]]") {
		t.Errorf("dev/x holds %q", got)
	}
	if got, _ := spacesPageText(t, w, "main/old-dev/x"); got != "" {
		t.Errorf("main/old-dev/x written: %q", got)
	}
	if sp, ok := w.Space("dev"); !ok || sp.Ended {
		t.Errorf("dev ended: %+v", sp)
	}
}

// plainLinksShareWiki: a wiki with alice's private space journal (its
// file titled Journal) holding pages, alice and bob its users, dev made
// before with both in it, with history, as a move across stores needs.
func plainLinksShareWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	pages["main/z"] = "# Z\n"
	w := spacesSpacedWikiOn(t, pages, "main", "dev", "~/alice/home", "~/alice/journal")
	w.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	w.Content.Cfg.Caps.History = true
	if err := w.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, w, "dev", "members = alice:owns, bob\n")
	spacesWriteSpace(t, w, "~alice/journal", "title = Journal\n")
	return w
}

// Share…'s question lists the links its move would write as their words,
// judged under the settings with the space it makes in, as though made
// (sharePlain): the journal's link to a page it doesn't hold still names
// alice's private space, which bob, in the made space, doesn't see; its
// link to a page that goes along is rebased, not listed. The facts hold
// them, so the yes is to them; a Share… with none says nothing of them.
func TestPlainLinksShareAsksThem(t *testing.T) {
	t.Parallel()
	const folder = "~/alice/journal"
	w := plainLinksShareWiki(t, map[string]string{folder + "/j": "# J\n\n[[missing]] [[k]]\n", folder + "/k": "# K\n"})
	alice := access.AsUser("alice")
	sp := people.Space{Name: "team", Title: "Team", Entries: []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob"}}}
	moves, err := w.folderMoves(folder, "team")
	if err != nil || moves[folder+"/j"] != "team/j" {
		t.Fatalf("moves %v, %v", moves, err)
	}
	plain, err := w.sharePlain(alice, sp, moves)
	if err != nil || len(plain) != 1 || !slices.Equal(plain[folder+"/j"], []string{"[[missing]]"}) {
		t.Fatalf("plain %q, %v", plain, err)
	}
	ask, err := w.shareAsk(alice, w.PlaceOf(folder+"/x"), sp, moves, carriedTasks{}, plain)
	if err != nil {
		t.Fatal(err)
	}
	if said := ask.Text(); !strings.Contains(said, "Links on them to pages not everyone in Team sees become plain text or lead to no page: [[missing]].") {
		t.Errorf("Share… asks %q", said)
	}
	if !strings.Contains(ask.Facts, `plain "~/alice/journal/j" "[[missing]]"`) {
		t.Errorf("Share…'s facts %q", ask.Facts)
	}
	if none, err := w.shareAsk(alice, w.PlaceOf(folder+"/x"), sp, moves, carriedTasks{}, nil); err != nil || strings.Contains(none.Text(), "plain") || none.Digest() == ask.Digest() {
		t.Errorf("Share… without plain links asks %q", none.Text())
	}
}

// Share…'s move (shareMove) writes a link as its words only where
// Share…'s question listed it (asked): with none listed it is refused,
// nothing written; with it listed the page moves and the link is its
// words. The journal's link to a page it doesn't hold still names
// alice's private space, which bob, in dev, doesn't see. (Share… under
// SpaceStores renames the folder whole: here its move, into dev, made
// before.)
func TestPlainLinksShareMoveBound(t *testing.T) {
	t.Parallel()
	const folder = "~/alice/journal"
	w := plainLinksShareWiki(t, map[string]string{folder + "/j": "# J\n\n[[missing]]\n"})
	moves, err := w.folderMoves(folder, "dev")
	if err != nil || moves[folder+"/j"] != "dev/j" {
		t.Fatalf("moves %v, %v", moves, err)
	}
	w.WithPagesLocked(func(ph shared.PagesHeld) {
		err = w.shareMove(ph, access.AsUser("alice"), folder, "dev", moves, nil)
	})
	if _, ok := refusal.RefusalOf(err); !ok || !strings.Contains(err.Error(), "didn't list") {
		t.Fatalf("shared with a link made plain, unasked: %v", err)
	}
	if got, _ := spacesPageText(t, w, folder+"/j"); !strings.Contains(got, "[[missing]]") {
		t.Errorf("the journal's j holds %q", got)
	}
	if got, _ := spacesPageText(t, w, "dev/j"); got != "" {
		t.Errorf("dev/j written: %q", got)
	}
	w.WithPagesLocked(func(ph shared.PagesHeld) {
		err = w.shareMove(ph, access.AsUser("alice"), folder, "dev", moves, map[string][]string{folder + "/j": {"[[missing]]"}})
	})
	// Past the links' check, the move is refused at this base's landing
	// ("reaches two spaces"), as TestPlainLinksYesBindsTheWrite's.
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) || err != nil && strings.Contains(err.Error(), "didn't list") {
		t.Fatalf("not shared, asked: %v", err)
	}
	if got, _ := spacesPageText(t, w, "dev/j"); got != "" && got != "# J\n\nmissing\n" {
		t.Errorf("dev/j holds %q", got)
	}
}

// Make private's move writes as their words just the links its question
// listed (movePlainYes): dev/x's link to ops, which alice isn't in, is
// written with its space, which a move leaves as it is, so the move
// writes it as written and its question lists none; a yes to a question
// that listed it is to another, refused. Where a question lists links its words name them
// and its facts hold them (makePrivateAsked), so the yes is to them.
// (Make private under SpaceStores renames the folder whole and lists
// none, but where it resumes one that stopped: here its parts.)
func TestPlainLinksMakePrivateAsksThem(t *testing.T) {
	t.Parallel()
	w := plainLinksWiki(t, map[string]string{"dev/x": "# X\n\n[[/ops/y|Y]]\n"})
	spacesWriteSpace(t, w, "ops", "members = bob:owns\n")
	alice := access.AsUser("alice")
	moves, err := w.folderMoves("dev", "~/alice/dev")
	if err != nil || moves["dev/x"] != "~/alice/dev/x" {
		t.Fatalf("moves %v, %v", moves, err)
	}
	if _, err := w.movePlainYes(alice, moves, nil); err != nil {
		t.Errorf("no link made plain: %v", err)
	}
	listed := map[string][]string{"dev/x": {"[[/ops/y|Y]]"}}
	if _, err := w.movePlainYes(alice, moves, listed); err == nil || !strings.Contains(err.Error(), "didn't list") {
		t.Errorf("a yes to another list of links: %v", err)
	}
	sp, _ := w.Space("dev")
	mk := makePrivate{space: sp, paths: []string{"dev/x.md"}, moves: moves, plain: listed, ask: msgMakePrivateAsk.With(sp.Title, pagesSaid(1), "~/alice/dev")}
	said, asked := w.makePrivateAsked(mk)
	if !strings.Contains(said.String(), "Links on it to pages not everyone in dev sees become plain text or lead to no page: [[/ops/y|Y]].") {
		t.Errorf("Make private asks %q", said)
	}
	if !strings.Contains(asked.Facts, `plain "dev/x" "[[/ops/y|Y]]"`) {
		t.Errorf("Make private's facts %q", asked.Facts)
	}
	mk.plain = nil
	if _, none := w.makePrivateAsked(mk); none.Digest() == asked.Digest() || strings.Contains(none.Text(), "plain") {
		t.Errorf("without plain links: %q", none.Text())
	}
}

// Make private's write-time yes (privateMoveYes) holds only for the links
// its question listed (mk.plain): one that listed a link the move doesn't
// write plain is refused, as one that left out a link it does would be;
// the list the move writes (none here) has its yes.
func TestPlainLinksMakePrivateWriteChecksTheList(t *testing.T) {
	t.Parallel()
	w := plainLinksWiki(t, map[string]string{"dev/x": "# X\n\n[[/ops/y|Y]]\n"})
	alice := access.AsUser("alice")
	mk := makePrivate{from: "dev", to: "~/alice/dev", plain: map[string][]string{"dev/x": {"[[/ops/y|Y]]"}}}
	if _, err := w.privateMoveYes(alice, mk); err == nil || !strings.Contains(err.Error(), "didn't list") {
		t.Errorf("a yes to another list of links: %v", err)
	}
	mk.plain = nil
	if _, err := w.privateMoveYes(alice, mk); err != nil {
		t.Errorf("the list the move writes: %v", err)
	}
}

// plainLinksUnreadable makes the page slug of w one that can't be read:
// a folder where its file was (as root can't read one either).
func plainLinksUnreadable(t *testing.T, w *spacesTestWiki, slug string) {
	t.Helper()
	p := filepath.Join(w.Cfg.Data, filepath.FromSlash(slug)+".md")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

// A moving page that can't be read refuses Share… (sharePlain), the
// write-time yes (movePlainYes) and Make private's check
// (makePrivateMoveChecked) rather than judge its links as none: no yes,
// no list.
func TestPlainLinksUnreadPageRefuses(t *testing.T) {
	t.Parallel()
	const folder = "~/alice/journal"
	w := plainLinksShareWiki(t, map[string]string{folder + "/j": "# J\n\n[[missing]]\n"})
	alice := access.AsUser("alice")
	moves, err := w.folderMoves(folder, "team")
	if err != nil || moves[folder+"/j"] != "team/j" {
		t.Fatalf("moves %v, %v", moves, err)
	}
	// The same read refuses the write-time yes and Make private's check
	// below, asked of the move into dev, made before, whose links follow
	// (into ~/alice/<space>, not yet a private space, they don't, and no
	// page is read: nothing is written plain there).
	moved, err := w.folderMoves(folder, "dev")
	if err != nil || moved[folder+"/j"] != "dev/j" {
		t.Fatalf("moves %v, %v", moved, err)
	}
	plainLinksUnreadable(t, w, folder+"/j")
	sp := people.Space{Name: "team", Title: "Team", Entries: []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob"}}}
	if plain, err := w.sharePlain(alice, sp, moves); err == nil {
		t.Errorf("Share… judged an unread page: %q", plain)
	}

	if yes, err := w.movePlainYes(alice, moved, nil); err == nil {
		t.Errorf("a yes over an unread page: %q", yes)
	}
	mk := makePrivate{moves: moved, again: true} // resumed: its pages move one by one
	if err := w.makePrivateMoveChecked(alice, &mk); err == nil || mk.plain != nil {
		t.Errorf("Make private checked an unread page: %v, %q", err, mk.plain)
	}
}
