package pages

// A note filed from alice's personal space into a space kept in another
// store (MoveQuicknote) lands as a page's move does (store.LandSequence):
// the target's store gains the page, the note's store loses the note,
// each commit in the page-move words naming its own store's name alone
// (docs/spec/spaces.md, Moving a page to another space). Within one store
// it stays one commit, "Promote … to …".

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// noteAcrossNote: alice's note in her personal space's store.
const noteAcrossNote = "~/alice/home/2026-01-02_10-00-00_idea"

// noteAcrossWiki: movedAcrossWiki with alice's note noteAcrossNote.
func noteAcrossWiki(t *testing.T) *Pages {
	t.Helper()
	return movedAcrossWiki(t, map[string]string{noteAcrossNote: "# Idea\n"})
}

// noteAcrossFile: alice's filing of the note into folder as name, asked
// and said yes to as the door does; the new slug.
func noteAcrossFile(pg *Pages, note, folder, name string) (string, error) {
	alice := access.AsUser("alice")
	var moved string
	err := movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		yes := sharedtest.DigestOf(pg.CheckQuicknoteMove(alice, note, place.PromotedSlug(folder, name, "", pg.NoteFolder(alice)), ""))
		var err error
		moved, _, err = pg.MoveQuicknote(ph, alice, note, folder, name, false, "", yes)
		return err
	})
	return moved, err
}

// A note filed into dev is in dev and gone from alice's home: dev's
// commit says the page came in, naming dev/idea and not the note, the
// home's that the note left, naming the note and not dev's page, both
// with one Zone-Move trailer, no intent left.
func TestNoteAcrossFiledIntoAnotherStore(t *testing.T) {
	pg := noteAcrossWiki(t)
	moved, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
	if err != nil || moved != "dev/idea" {
		t.Fatalf("filed as %q, %v; want dev/idea", moved, err)
	}
	if accesstest.Text(pg.Access, "dev/idea.md") == "" || accesstest.Text(pg.Access, noteAcrossNote+".md") != "" {
		t.Errorf("dev/idea %q, the note %q: want the page in dev alone", accesstest.Text(pg.Access, "dev/idea.md"), accesstest.Text(pg.Access, noteAcrossNote+".md"))
	}
	movedAcrossSaid(t, pg, "~/alice/home", "dev", commitwords.PageMovedAway.Words(noteAcrossNote), commitwords.PageMovedHere.Words("dev/idea"))
	if head := movedAcrossHead(t, pg, "dev"); strings.Contains(head, "idea_") || strings.Contains(head, "2026-01-02") {
		t.Errorf("dev's commit names the note: %q", head)
	}
	if head := movedAcrossHead(t, pg, "~/alice/home"); strings.Contains(head, "dev/") {
		t.Errorf("the home's commit names dev's page: %q", head)
	}
}

// A filing stopped after dev's gain, before the home's loss (a kill),
// has the page in dev and the note still there; a start changes nothing.
func TestNoteAcrossKilledBetweenPartsKeepsTheNote(t *testing.T) {
	pg := noteAcrossWiki(t)
	movedAcrossWaitsStopped(t, pg, func() error {
		_, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
		return err
	})
	if accesstest.Text(pg.Access, "dev/idea.md") == "" || accesstest.Text(pg.Access, noteAcrossNote+".md") == "" {
		t.Fatalf("after the gain alone dev/idea %q, the note %q: want both", accesstest.Text(pg.Access, "dev/idea.md"), accesstest.Text(pg.Access, noteAcrossNote+".md"))
	}
	if err := pg.DropSequences(); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(pg.Access, noteAcrossNote+".md"); got != "# Idea\n" {
		t.Errorf("after the start the note holds %q", got)
	}
	if accesstest.Text(pg.Access, "dev/idea.md") == "" || accesstest.Text(pg.Access, "dev/idea-2.md") != "" {
		t.Error("the page is not in dev once")
	}
}

// A note changed by hand between the gain and the loss is left (the
// loss refused as changed): the answer is that it is in both places, and
// the note may then be filed as any note.
func TestNoteAcrossChangedMeanwhileIsLeft(t *testing.T) {
	pg := noteAcrossWiki(t)
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			pg.Steps = nil
			return os.WriteFile(filepath.Join(pg.Cfg.Data, filepath.FromSlash(noteAcrossNote)+".md"), []byte("# Idea by hand\n"), 0o600)
		}
		return nil
	}
	_, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
	if !errors.Is(err, taskfiles.ErrInBoth) || !strings.Contains(err.Error(), "“"+noteAcrossNote+"” and “dev/idea”, as the old copy was changed") {
		t.Fatalf("the filing answers %v, want it in both places", err)
	}
	if accesstest.Text(pg.Access, "dev/idea.md") == "" || accesstest.Text(pg.Access, noteAcrossNote+".md") != "# Idea by hand\n" {
		t.Errorf("dev/idea %q, the note %q: want both, the note the hand's", accesstest.Text(pg.Access, "dev/idea.md"), accesstest.Text(pg.Access, noteAcrossNote+".md"))
	}
	if _, err := noteAcrossFile(pg, noteAcrossNote, "main", "idea"); err != nil || accesstest.Text(pg.Access, "main/idea.md") != "# Idea by hand\n" {
		t.Errorf("a second filing of the note left: %v, main/idea %q", err, accesstest.Text(pg.Access, "main/idea.md"))
	}
}

// A note filed into a folder of its own store lands in one commit whose
// message is the promote words, byte for byte as before.
func TestNoteAcrossWithinOneStoreSaysPromote(t *testing.T) {
	pg := noteAcrossWiki(t)
	moved, err := noteAcrossFile(pg, noteAcrossNote, "~/alice/home/notes", "idea")
	if err != nil || moved != "~/alice/home/notes/idea" {
		t.Fatalf("filed as %q, %v", moved, err)
	}
	if got, want := movedAcrossHead(t, pg, "~/alice/home"), commitwords.NotePromoted.Words(noteAcrossNote, moved); got != want {
		t.Errorf("the commit says %q, want %q", got, want)
	}
}

// noteAcrossAppend: alice's append of note to target under the heading
// Idea, with yes (as the door sends it: "" for none); the error.
func noteAcrossAppend(pg *Pages, note, target, yes string) error {
	return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		_, _, _, err := pg.AppendQuicknote(ph, access.AsUser("alice"), note, target, "Idea", "", yes)
		return err
	})
}

// noteAcrossAppendYes: the yes to the question user's append of note to
// target under heading asks (CheckAppend), as the door sends it; "" where
// it asks none.
func noteAcrossAppendYes(pg *Pages, user access.Asker, note, target, heading string) string {
	return sharedtest.DigestOf(pg.CheckAppend(user, note, target, heading, ""))
}

// Appending alice's note to a page of dev asks the move's question first,
// nothing written in either store; with its yes it lands as a move does:
// the section on dev/x, the note gone, dev's commit naming dev/x alone,
// the home's the note alone, one Zone-Move trailer, no intent left.
func TestNoteAcrossAppendAsksThenLands(t *testing.T) {
	pg := noteAcrossWiki(t)
	dev, home := movedAcrossHead(t, pg, "dev"), movedAcrossHead(t, pg, "~/alice/home")
	var ask *shared.AskError
	if err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", ""); !errors.As(err, &ask) {
		t.Fatalf("an append into dev without a yes answers %v, want the move's question", err)
	}
	if !errors.As(pg.CheckAppend(access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea", ""), new(*shared.AskError)) {
		t.Error("the check asks nothing")
	}
	if accesstest.Text(pg.Access, "dev/x.md") != "# X\n" || accesstest.Text(pg.Access, noteAcrossNote+".md") != "# Idea\n" ||
		movedAcrossHead(t, pg, "dev") != dev || movedAcrossHead(t, pg, "~/alice/home") != home {
		t.Fatal("the asked append wrote")
	}
	if err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", ask.Digest()); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(pg.Access, "dev/x.md"); !strings.Contains(got, "## Idea") || accesstest.Text(pg.Access, noteAcrossNote+".md") != "" {
		t.Errorf("dev/x %q, the note %q: want the section on the page, the note gone", got, accesstest.Text(pg.Access, noteAcrossNote+".md"))
	}
	movedAcrossSaid(t, pg, "~/alice/home", "dev", commitwords.NoteAppendedAway.Words(noteAcrossNote), commitwords.NoteAppendedHere.Words("dev/x"))
	if head := movedAcrossHead(t, pg, "dev"); strings.Contains(head, "idea") || strings.Contains(head, "2026-01-02") || strings.Contains(head, "alice") {
		t.Errorf("dev's commit names the note: %q", head)
	}
	if head := movedAcrossHead(t, pg, "~/alice/home"); strings.Contains(head, "dev/") {
		t.Errorf("the home's commit names dev's page: %q", head)
	}
	// Neither undo tells her to delete a copy: that would be dev/x, with
	// all else it holds.
	for _, key := range []storage.StoreKey{"dev", "~/alice/home"} {
		v, err := undoMovedPartAsked(t, pg, "alice", key)
		if want := msgUndoNoteAppended.With(v.Short()).String(); err == nil || err.Error() != want {
			t.Errorf("alice's undo of %s's part of the append: %v; want %q", key, err, want)
		}
	}
}

// A member added to dev between the question and the yes: the yes is to
// another question, which is asked again, nothing written.
func TestNoteAcrossAppendAsksAgainAfterAMemberJoins(t *testing.T) {
	pg := noteAcrossWiki(t)
	yes := noteAcrossAppendYes(pg, access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea")
	accesstest.Groups(t, pg.Access, nil, "alice:dev", "bob:dev")
	if err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", yes); !errors.As(err, new(*shared.AskError)) {
		t.Fatalf("a yes to the question before bob joined answers %v, want asked again", err)
	}
	if accesstest.Text(pg.Access, noteAcrossNote+".md") != "# Idea\n" || accesstest.Text(pg.Access, "dev/x.md") != "# X\n" {
		t.Error("the append asked again wrote")
	}
}

// The upload the note shows is copied into dev's uploads, the question
// naming it, and the section on dev/x points at the copy.
func TestNoteAcrossAppendCopiesTheUpload(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{noteAcrossNote: "# Idea\n\n![p](/spaces/~alice/_assets/p.png)\n"})
	accesstest.PutFile(t, pg.Access, "~/alice/home/_assets/p.png", []byte("png"))
	err := pg.CheckAppend(access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea", "")
	if ask := (*shared.AskError)(nil); !errors.As(err, &ask) || !strings.Contains(ask.Text(), "p.png") {
		t.Fatalf("the question %v does not name the copy", err)
	}
	if err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", sharedtest.DigestOf(err)); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(pg.Access, "dev/_assets/p.png"); got != "png" {
		t.Errorf("dev's copy holds %q", got)
	}
	if got := accesstest.Text(pg.Access, "dev/x.md"); !strings.Contains(got, "](/spaces/dev/_assets/p.png)") || strings.Contains(got, "~alice") {
		t.Errorf("dev/x holds %q, want the section pointing at dev's copy", got)
	}
}

// The same copy found in dev already, in no version yet, goes into the
// append's commit (as a page's move: copyLands).
func TestNoteAcrossAppendCommitsTheCopyFoundThere(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{noteAcrossNote: "# Idea\n\n![p](/spaces/~alice/_assets/p.png)\n"})
	accesstest.PutFile(t, pg.Access, "~/alice/home/_assets/p.png", []byte("png"))
	accesstest.PutFile(t, pg.Access, "dev/_assets/p.png", []byte("png"))
	asked := pg.CheckAppend(access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea", "")
	if err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", sharedtest.DigestOf(asked)); err != nil {
		t.Fatal(err)
	}
	un, err := pg.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Under("dev/_assets")})
	if err != nil || len(un) != 0 {
		t.Errorf("uncommitted in dev: %+v, %v; want none", un, err)
	}
}

// Within alice's home: no question, one commit in the append's words,
// byte for byte as before.
func TestNoteAcrossAppendWithinOnePlaceSaysAppend(t *testing.T) {
	pg := noteAcrossWiki(t)
	if yes := noteAcrossAppendYes(pg, access.AsUser("alice"), noteAcrossNote, "~/alice/home/x", "Idea"); yes != "" {
		t.Fatal("an append within one place asks")
	}
	if err := noteAcrossAppend(pg, noteAcrossNote, "~/alice/home/x", ""); err != nil {
		t.Fatal(err)
	}
	if got, want := movedAcrossHead(t, pg, "~/alice/home"), commitwords.NoteAppended.Words(noteAcrossNote, "~/alice/home/x"); got != want {
		t.Errorf("the commit says %q, want %q", got, want)
	}
}

// An append killed after dev's gain has the section on the page once and the
// note still there; a start changes nothing.
func TestNoteAcrossAppendKilledBetweenPartsKeepsTheNote(t *testing.T) {
	pg := noteAcrossWiki(t)
	yes := noteAcrossAppendYes(pg, access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea")
	movedAcrossWaitsStopped(t, pg, func() error { return noteAcrossAppend(pg, noteAcrossNote, "dev/x", yes) })
	if !strings.Contains(accesstest.Text(pg.Access, "dev/x.md"), "## Idea") || accesstest.Text(pg.Access, noteAcrossNote+".md") == "" {
		t.Fatalf("after the gain alone dev/x %q, the note %q: want both", accesstest.Text(pg.Access, "dev/x.md"), accesstest.Text(pg.Access, noteAcrossNote+".md"))
	}
	if err := pg.DropSequences(); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(pg.Access, noteAcrossNote+".md"); got != "# Idea\n" {
		t.Errorf("after the start the note holds %q", got)
	}
	if got := accesstest.Text(pg.Access, "dev/x.md"); strings.Count(got, "## Idea") != 1 {
		t.Errorf("dev/x holds %q, want the section once", got)
	}
}

// The note changed by hand between the gain and the loss is left: the
// answer is that it is in both places. Appended again under the same
// heading it is refused, the section there once; elsewhere it goes as any note.
func TestNoteAcrossAppendChangedMeanwhileIsLeft(t *testing.T) {
	pg := noteAcrossWiki(t)
	yes := noteAcrossAppendYes(pg, access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea")
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			pg.Steps = nil
			return os.WriteFile(filepath.Join(pg.Cfg.Data, filepath.FromSlash(noteAcrossNote)+".md"), []byte("# Idea by hand\n"), 0o600)
		}
		return nil
	}
	err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", yes)
	if !errors.Is(err, taskfiles.ErrInBoth) || !strings.Contains(err.Error(), "still at “"+noteAcrossNote+"”, its text in a section of “dev/x” too, as the old copy was changed") {
		t.Fatalf("the append answers %v, want it in both places", err)
	}
	if accesstest.Text(pg.Access, noteAcrossNote+".md") != "# Idea by hand\n" {
		t.Errorf("the note %q, want the hand's", accesstest.Text(pg.Access, noteAcrossNote+".md"))
	}
	yes = noteAcrossAppendYes(pg, access.AsUser("alice"), noteAcrossNote, "dev/x", "Idea")
	if err := noteAcrossAppend(pg, noteAcrossNote, "dev/x", yes); err == nil || strings.Count(accesstest.Text(pg.Access, "dev/x.md"), "## Idea") != 1 {
		t.Errorf("the same append again: %v, dev/x holds %q, want it refused", err, accesstest.Text(pg.Access, "dev/x.md"))
	}
	if err := noteAcrossAppend(pg, noteAcrossNote, "~/alice/home/x", ""); err != nil || !strings.Contains(accesstest.Text(pg.Access, "~/alice/home/x.md"), "## Idea") {
		t.Errorf("a second append of the note left: %v, x holds %q", err, accesstest.Text(pg.Access, "~/alice/home/x.md"))
	}
}

// Under one store, a note of alice's appended to a page of dev asks too:
// the question is by place, not by store.
func TestNoteAcrossAppendInOneStoreAsks(t *testing.T) {
	cn, note := appendNamesWiki(t)
	err := movedAcrossWaitsLocked(cn, func(ph shared.PagesHeld) error {
		_, _, _, err := cn.AppendQuicknote(ph, access.AsUser("alice"), note, layouttest.Space("dev", "x"), "Idea", "", "")
		return err
	})
	if !errors.As(err, new(*shared.AskError)) {
		t.Fatalf("an append into dev under one store answers %v, want the move's question", err)
	}
	if accesstest.Text(cn.Access, note+".md") == "" {
		t.Error("the asked append took the note")
	}
}

// An append into another store in a wiki that keeps no history is
// refused by its check (historyAcrossRefused, so Append to page's dialog
// says it), RefusedConflict, before the move's question is put; within
// one place it still goes ahead.
func TestNoteAcrossAppendWithoutHistoryRefusedByCheck(t *testing.T) {
	pg := noteAcrossWiki(t)
	pg.Cfg.Caps.History = false
	alice := access.AsUser("alice")
	err := pg.CheckAppend(alice, noteAcrossNote, "dev/x", "Idea", "")
	if errors.As(err, new(*shared.AskError)) {
		t.Fatalf("an append into dev without history asks %v, want it refused first", err)
	}
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "keeps no history") {
		t.Errorf("an append into dev without history: %v, want refused as keeping no history", err)
	}
	if err := pg.CheckAppend(alice, noteAcrossNote, "~/alice/home/x", "Idea", ""); err != nil {
		t.Errorf("an append within alice's home: %v", err)
	}
}
