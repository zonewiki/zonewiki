// The note of a user's last save on leaving a page that Zonewiki took,
// beside their left drafts, which answers the browser's copy of that
// save posted again (replay=1) as taken.
package pages

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// takenSave: what a save on leaving is known by, all of it: the hash of
// its text as posted (a section's alone), the hash of the text it was
// sent from (file_hash; "" for a new page's), and a section's range in
// that text. The same text sent from another hash is another save (one
// that went back to it since), never taken by the note of the first.
type takenSave struct {
	Hash    string `json:"hash"`
	From    string `json:"from"`
	Section bool   `json:"section,omitempty"`
	Start   int    `json:"start,omitempty"`
	End     int    `json:"end,omitempty"`
}

// takenNote: the last save on leaving (leaving=1 or keep_left=1) Zonewiki
// took of a user's page, written, merged or kept as their left draft, so
// that the browser's copy of that save, posted again at the next editor
// (replay=1), is known as taken and writes nothing (Taken; "The note of a
// save on leaving taken" in docs/spec/editor.md).
type takenNote struct {
	takenSave
	At time.Time `json:"at"`
}

// takenNotePath: the file of user's note of the page slug, beside their
// left draft of it (leftDraftPath, its ".json" a ".taken": no page's
// draft has that name); ok false where no draft could be kept either.
func (pg *Pages) takenNotePath(user, slug string) (string, bool) {
	p, ok := pg.leftDraftPath(user, slug)
	if !ok {
		return "", false
	}
	return p[:len(p)-len(".json")] + ".taken", true
}

// NoteTaken notes s as user's last save on leaving of its page that
// Zonewiki took (all of it: takenSaveOf), over the one before; written whole into place
// (atomicfile) under the page lock (ph). None for a visitor: every
// visitor is the same one. An error (logged) where it isn't written: the
// caller's save stands as it went, the cost a copy of it offered again
// later as a clash, never a loss.
func (pg *Pages) NoteTaken(ph shared.PagesHeld, user string, s *EditorSave) error {
	if err := pg.CheckHeld(ph, "NoteTaken"); err != nil {
		return err
	}
	if user == store.Visitor {
		return nil
	}
	p, ok := pg.takenNotePath(user, s.Slug)
	if !ok {
		return nil // no page is named so: nothing was taken either
	}
	b, _ := json.Marshal(takenNote{takenSave: takenSaveOf(s), At: time.Now()})
	err := os.MkdirAll(filepath.Dir(p), 0o700)
	if err == nil {
		err = atomicfile.WriteOwnerOnly(p, string(b))
	}
	if err != nil {
		oplog.Logf("could not note the save taken in %s: %v", p, err)
	}
	return err
}

// Taken: s is user's last save on leaving of its page that Zonewiki took
// (NoteTaken), all of it (takenSaveOf), noted within leftDraftDays. A note that
// can't be read or doesn't parse is no note: the copy is then saved as
// any save on leaving, never dropped unseen. Never a visitor's.
func (pg *Pages) Taken(user string, s *EditorSave) bool {
	if user == store.Visitor {
		return false
	}
	p, ok := pg.takenNotePath(user, s.Slug)
	if !ok {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var n takenNote
	if json.Unmarshal(b, &n) != nil {
		return false
	}
	return n.takenSave == takenSaveOf(s) && time.Since(n.At) <= leftDraftDays*24*time.Hour
}

// HoldsFrom: the page holds the text the save s was sent from (its
// file_hash; no page at all for a new page's save, sent from none): a
// replay of s that Taken knows may then be a new save of the same text
// (the page reverted to it, or deleted and made again, since it was
// taken), so it is no taken one (replayTaken in go/internal/web).
func (s *EditorSave) HoldsFrom() bool {
	if s.Current == nil {
		return s.FileHash == ""
	}
	return s.FileHash != "" && mdtext.ContentHash(*s.Current) == s.FileHash
}

// takenSaveOf: the save s as its note knows it: its text's hash, the hash
// it was sent from, a section's range.
func takenSaveOf(s *EditorSave) takenSave {
	t := takenSave{Hash: mdtext.ContentHash(s.Text), From: s.FileHash, Section: s.Section}
	if s.Section {
		t.Start, t.End = s.Start, s.End
	}
	return t
}
