// The drafts users left that still wait for them, told to an export of the
// wiki, which doesn't take them along: whose and of which page, never a
// word of their text.
package pages

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WaitingDraft: a draft a user left (LeftDraft) that hasn't expired, by its
// file, named from the wiki's folder: whose (User; "" for an asker of no
// name) and of which page. Unread: why its file can't be read, or "": such
// a one is told however old it is, as when it was left can't be.
type WaitingDraft struct{ File, User, Page, Unread string }

// WaitingDrafts: every user's drafts that still wait for them, by file; not
// one that expired, which is offered to no one any more and only waits for
// its removal (DraftLeft). unread: a line for each folder of them that
// can't be looked into, or is a link: there may be more in it. It asks no
// access question and names private pages: for the host's commands alone.
func (pg *Pages) WaitingDrafts() (drafts []WaitingDraft, unread []string) {
	dir := pg.LeftDraftsDir()
	named := func(p string) string {
		rel, err := filepath.Rel(pg.Cfg.Data, p)
		if err != nil {
			return filepath.Base(p)
		}
		return filepath.ToSlash(rel)
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist): // none, or gone since
		case err != nil:
			unread = append(unread, named(p)+": "+withoutItsPath(err))
		case d.IsDir():
		case strings.HasSuffix(p, ".json"):
			w := WaitingDraft{File: named(p)}
			w.User, w.Page, _ = strings.Cut(strings.TrimPrefix(w.File, named(dir)+"/"), "/")
			w.Page = strings.TrimSuffix(w.Page, ".json")
			if w.User == "_" {
				w.User = ""
			}
			var waits bool
			if waits, w.Unread = draftWaits(p); waits {
				drafts = append(drafts, w)
			}
		case d.Type()&fs.ModeSymlink != 0:
			unread = append(unread, named(p)+": it is a link")
		}
		return nil
	})
	return drafts, unread
}

// draftWaits: whether the draft in the file p still waits for its user;
// one that can't be read does, and unread says why. One gone since it was
// listed doesn't: its user saved the page.
func draftWaits(p string) (waits bool, unread string) {
	if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return false, ""
	}
	if st, err := os.Stat(p); err == nil && !st.Mode().IsRegular() {
		return true, "it is no file" // a pipe would be waited for
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if _, gone := os.Lstat(p); errors.Is(gone, fs.ErrNotExist) {
			return false, ""
		}
		return true, withoutItsPath(err)
	}
	var d LeftDraft
	if json.Unmarshal(b, &d) != nil || d.At.IsZero() { // of no time it would count as expired
		return true, "it is damaged"
	}
	return !d.expired(), ""
}

// withoutItsPath: what err, a file's, says, without the file's path.
func withoutItsPath(err error) string {
	var at *fs.PathError
	if errors.As(err, &at) {
		return at.Err.Error()
	}
	return err.Error()
}
