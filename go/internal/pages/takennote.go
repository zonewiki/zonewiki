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
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// takenNote: the content hash of the last save on leaving (leaving=1 or
// keep_left=1) Zonewiki took of a user's page, written, merged or kept as
// their left draft, so that the browser's copy of that save, posted
// again at the next editor (replay=1), is known as taken and writes
// nothing (Taken; "A copy kept in the browser" in docs/spec/editor.md).
type takenNote struct {
	Hash string    `json:"hash"`
	At   time.Time `json:"at"`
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

// NoteTaken notes hash as the text of user's last save on leaving of the
// page slug Zonewiki took, over the one before; written whole into place
// (atomicfile) under the page lock (ph). None for a visitor: every
// visitor is the same one. An error (logged) where it isn't written: the
// caller's save stands as it went, the cost a copy of it offered again
// later as a clash, never a loss.
func (pg *Pages) NoteTaken(ph shared.PagesHeld, user, slug, hash string) error {
	if err := pg.CheckHeld(ph, "NoteTaken"); err != nil {
		return err
	}
	if user == store.Visitor {
		return nil
	}
	p, ok := pg.takenNotePath(user, slug)
	if !ok {
		return nil // no page is named so: nothing was taken either
	}
	b, _ := json.Marshal(takenNote{Hash: hash, At: time.Now()})
	err := os.MkdirAll(filepath.Dir(p), 0o700)
	if err == nil {
		err = atomicfile.WriteOwnerOnly(p, string(b))
	}
	if err != nil {
		oplog.Logf("could not note the save taken in %s: %v", p, err)
	}
	return err
}

// Taken: hash is the text of user's last save on leaving of the page slug
// that Zonewiki took (NoteTaken), noted within leftDraftDays. A note that
// can't be read or doesn't parse is no note: the copy is then saved as
// any save on leaving, never dropped unseen. Never a visitor's.
func (pg *Pages) Taken(user, slug, hash string) bool {
	if user == store.Visitor || hash == "" {
		return false
	}
	p, ok := pg.takenNotePath(user, slug)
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
	return n.Hash == hash && time.Since(n.At) <= leftDraftDays*24*time.Hour
}
