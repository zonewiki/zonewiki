package pages

// Undo of a part of a sequence landed across stores (store.LandSequence),
// decided from the commit's mark alone (UndoRefusal): a part of a move
// (Zone-Move) is refused, in the words of what it moved; a mark that
// can't be read is refused; a part of a tag rename or of an undo
// (Zone-Step) is undone as any change (docs/spec/spaces.md, Moving a
// page to another space).

import (
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// undoMovedPartAsked: the store key's last commit, and the refusal of
// user's undo of it.
func undoMovedPartAsked(t *testing.T, pg *Pages, user string, key storage.StoreKey) (storage.VersionAt, error) {
	t.Helper()
	v := storage.VersionAt{Store: key, ID: storage.Version(historyByRelHead(t, pg, key))}
	_, err := pg.UndoAsked(access.AsUser(user), []storage.VersionAt{v})
	return v, err
}

// undoMovedPartCommit: rel (a wiki rel in the store key) written with
// text and committed by hand in key's repository, its message "Update
// <rel>" and the trailer.
func undoMovedPartCommit(t *testing.T, pg *Pages, key storage.StoreKey, rel, text, trailer string) {
	t.Helper()
	undoMovedPartCommitSaying(t, pg, key, rel, text, "Update "+rel, trailer)
}

// undoMovedPartCommitSaying: undoMovedPartCommit with the subject.
func undoMovedPartCommitSaying(t *testing.T, pg *Pages, key storage.StoreKey, rel, text, subject, trailer string) {
	t.Helper()
	path := filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.FromSlash(string(key))
	changesLogGit(t, pg, "-C", dir, "add", "-A")
	changesLogGit(t, pg, "-C", dir, "commit", "-q", "-m", subject, "-m", trailer)
}

// A page moved from dev to main is two commits, each with the move's
// Zone-Move trailer: undoing either alone would leave the page in both
// spaces or in neither, so each is refused as a page moved, naming
// only its own commit. Where the move left no pairing, as a stopped one
// leaves none, and to bob, who sees main alone, main's also says what to
// do where the old copy is still there: the same to him either way. Bob, who doesn't see dev, is told dev's is no
// change, as of any commit of a store he doesn't read.
func TestUndoRefusesEitherPartOfAMove(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n"})
	if err := movedAcrossRename(t, pg, "dev/a", "main/a"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []storage.StoreKey{"dev", "main"} {
		v, err := undoMovedPartAsked(t, pg, "alice", key)
		if want := MsgUndoMovedPage.With(v.Short()).String(); err == nil || err.Error() != want {
			t.Errorf("alice's undo of %s's part of the move: %v; want %q", key, err, want)
		}
	}
	stillThere := func(user, when string) {
		t.Helper()
		v, err := undoMovedPartAsked(t, pg, user, "main")
		if want := msgUndoStillThere.With(MsgUndoMovedPage.With(v.Short()).String()).String(); err == nil || err.Error() != want {
			t.Errorf("%s's undo of main's part, %s: %v; want %q", user, when, err, want)
		}
	}
	stillThere("bob", "the move whole")
	v, err := undoMovedPartAsked(t, pg, "alice", "dev")
	if want := MsgUndoMovedPage.With(v.Short()).String(); err == nil || err.Error() != want {
		t.Errorf("alice's undo of the part that took the original away: %v; want %q", err, want)
	}
	v, err = undoMovedPartAsked(t, pg, "bob", "dev")
	if want := msgUndoNoChange.With(v.String()).String(); err == nil || err.Error() != want {
		t.Errorf("bob's undo of dev's part: %v; want %q", err, want)
	}
	undoMovedPartCommitSaying(t, pg, "main", "main/c.md", "# C\n", commitwords.PageMovedHere.Words("main/c"), "Zone-Move: 0123456789abcdef")
	stillThere("bob", "the move stopped")
	stillThere("alice", "the move stopped")
	// What takes an original away leaves it at no old place, though no
	// pairing says that the move went whole.
	if err := os.Remove(filepath.Join(pg.Cfg.Data, "main", "c.md")); err != nil {
		t.Fatal(err)
	}
	changesLogGit(t, pg, "-C", "main", "commit", "-q", "-a", "-m", commitwords.PageMovedAway.Words("main/c"), "-m", "Zone-Move: 1123456789abcdef")
	v, err = undoMovedPartAsked(t, pg, "alice", "main")
	if want := MsgUndoMovedPage.With(v.Short()).String(); err == nil || err.Error() != want {
		t.Errorf("alice's undo of a removal alone without a pairing: %v; want %q", err, want)
	}
}

// A part that a list's registry is among is refused in a list's words, also
// one whose subject says no move (a list shared into another space), and
// may have stopped (no pairing says it went through). Parts of which no copy
// is there to delete never say to delete one: task files alone (a change of
// several tasks where they lie is marked as their move is), a list's delete,
// and the pages of a third space that only name a moved list.
func TestUndoMovedPartSaysWhatMoved(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{})
	for _, c := range []struct {
		rel, subject string
		want         message
		stillThere   bool
	}{
		{"dev/_tasks/lists.json", commitwords.ListShared.Words("board"), msgUndoMovedList, true},
		{"dev/_tasks/lists.json", commitwords.ListDeleted.Words("board"), msgUndoListDeleted, false},
		{"dev/_tasks/tasks.json", commitwords.TasksChanged.Words(), msgUndoTasks, false},
		{"dev/x.md", commitwords.MovedListPointed.Words(), msgUndoListPointed, false},
	} {
		undoMovedPartCommitSaying(t, pg, "dev", c.rel, "{}\n"+c.subject+"\n", c.subject, "Zone-Move: 0123456789abcdef")
		v, err := undoMovedPartAsked(t, pg, "alice", "dev")
		want := c.want.With(v.Short()).String()
		if c.stillThere {
			want = msgUndoStillThere.With(want).String()
		}
		if err == nil || err.Error() != want {
			t.Errorf("undo of %q, changing %s: %v; want %q", c.subject, c.rel, err, want)
		}
	}
}

// The old store's part of a list's move changes the list's task file
// alone (its registry entry is in the new store's part): refused in a
// list's words by its subject, as a folder's is (join 16, 4f3 with 4g2).
func TestUndoListMovedAwayPartSaysList(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{})
	undoMovedPartCommitSaying(t, pg, "dev", "dev/_tasks/lists/board/tasks.json", "{}\n", commitwords.ListMovedAway.Words("board"), "Zone-Move: 0123456789abcdef")
	v, err := undoMovedPartAsked(t, pg, "alice", "dev")
	if want := msgUndoStillThere.With(msgUndoMovedList.With(v.Short()).String()).String(); err == nil || err.Error() != want {
		t.Errorf("undo of a list's moved-away part: %v; want %q", err, want)
	}
}

// A commit whose Zone-Move trailer names no id (typed by hand, or two
// of them) is a part of a sequence that can't be told which: refused,
// never undone as a commit with no mark.
func TestUndoUnreadableMarkRefuses(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/b": "# B\n"})
	for _, trailer := range []string{"Zone-Move: not-an-id", "Zone-Step: 0123456789abcdef\nZone-Move: 0123456789abcdef"} {
		undoMovedPartCommit(t, pg, "dev", "dev/b.md", "# B\n\n"+trailer+"\n", trailer)
		v, err := undoMovedPartAsked(t, pg, "alice", "dev")
		if want := msgUndoMarkUnreadable.With(v.Short()).String(); err == nil || err.Error() != want {
			t.Errorf("undo of a part marked %q: %v; want %q", trailer, err, want)
		}
	}
}

// A part of a tag rename or of an undo (Zone-Step) is undone like any
// change, in its store.
func TestUndoZoneStepPartAllowed(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/b": "# B\n"})
	undoMovedPartCommit(t, pg, "dev", "dev/b.md", "# B\n\n#renamed\n", "Zone-Step: 0123456789abcdef")
	if v, err := undoMovedPartAsked(t, pg, "alice", "dev"); err != nil {
		t.Errorf("undo of %s, a Zone-Step part: %v", v, err)
	}
}

// A folder moved from main to dev is refused in a folder's words, either
// part, also a part that holds no page (its uploads alone): by the
// part's subject, as the move wrote it.
func TestUndoMovedFolderPartSaysFolder(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/notes/n": "# N\n", "main/notes/m": "# M\n"})
	alice := access.AsUser("alice")
	if _, _, _, err := pg.MoveFolderOp(sharedtest.HoldPages(t, pg), alice, "main/notes", "dev/notes", "", folderYes(pg, alice, "main/notes", "dev/notes")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []storage.StoreKey{"dev", "main"} {
		v, err := undoMovedPartAsked(t, pg, "alice", key)
		if want := msgUndoMovedFolder.With(v.Short()).String(); err == nil || err.Error() != want {
			t.Errorf("undo of %s's part of the folder's move: %v; want %q", key, err, want)
		}
	}
	undoMovedPartCommitSaying(t, pg, "dev", "dev/_assets/p.png", "png", commitwords.FolderMovedHere.Words("dev/files"), "Zone-Move: 0123456789abcdef")
	v, err := undoMovedPartAsked(t, pg, "alice", "dev")
	if want := msgUndoStillThere.With(msgUndoMovedFolder.With(v.Short()).String()).String(); err == nil || err.Error() != want {
		t.Errorf("undo of a folder's part holding an upload alone: %v; want %q", err, want)
	}
}
