// Page operations: each write to pages as one function, which the
// browser's routes and the MCP tools share, so a page is checked, kept and
// committed the same way whichever door the write came through. An
// operation takes the user and does every check itself; a refusal is a
// *refusalError (package refusal), which the routes turn into a status or a
// dialog's message, the tools into a tool error. suffix follows a commit's message (the MCP
// tools' summary and "(MCP)"). Here what a write keeps first
// (KeepPending); the door every write goes through (LandFiles) is
// placelanding.go; the operations are in pageopsedit.go, pageopsrename.go, pageopsimport.go and
// pageopsundo.go (with undo.go and tagrename.go, which change tasks too).

package pages

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// WritablePage: the path of an existing page user may change (PagePathKey:
// its file on git, its key on a store that keeps none); refused as
// missing otherwise, as a page user may not see is; the store's error
// where it couldn't say whether the page is there.
func (pg *Pages) WritablePage(user access.Asker, slug string) (string, error) {
	p := ""
	if pg.CanWrite(user, slug) {
		p = pg.PagePathKey(slug)
	}
	there := false
	if p != "" {
		var err error
		if there, err = pg.PageInStore(context.Background(), slug); err != nil {
			return "", err
		}
	}
	if !there {
		return "", pg.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	return p, nil
}

// RefuseNotWritable: the refusal of a change to slug user may not make: a
// viewer's to a shared page says so (RefusedReadOnly), anything else
// answers as missing, with msg. The store's error first (pathUnjudged)
// where it can't say what is at slug, to who sees slug's place: a page
// whose space can't be read isn't missing.
func (pg *Pages) RefuseNotWritable(user access.Asker, slug string, msg said) error {
	if pg.ReadOnly(user, slug) && pg.PageNamed(slug) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, pg.ReadOnlyWhy(user, slug))
	}
	if err := pg.pathUnjudged(user, slug, slug); err != nil {
		return err
	}
	return refusal.RefuseSaid(refusal.RefusedNotFound, msg)
}

// Uncommitted: the files the history calls unversioned (UndoLookups); nil
// asks the history for each (isUnversioned).
// Open to content's tests, which ask it of a page.
//
//zone:door content_test
type Uncommitted map[string]bool

// Has: whether the file rel (at path) has changes the history hasn't
// committed, from u, else asked of the history.
func (u Uncommitted) Has(pg *Pages, rel, path string) (bool, error) {
	if u == nil {
		held, err := pg.IsUncommitted(path)
		if err != nil {
			return false, shared.PendingUnknown(err)
		}
		return held, nil
	}
	return u[rel], nil
}

// keepPending: before a write that replaces or removes the page at path,
// what it holds uncommitted (an auto-save left, an edit on disk) is
// committed first by whoever wrote it ("Save <slug>"; Zonewiki if not known),
// the writer's own draft too: so the write never loses text that was never
// in git, and its own commit holds only its change. True when it did.
// (An editor's save that rests on the text, an auto-save or a checkbox,
// joins the draft instead: keepUnlessJoined.) A commit that fails
// stops the write: the text would be lost; so does a page the store
// couldn't say is there.
func (pg *Pages) KeepPending(ph shared.PagesHeld, path, slug string) (bool, error) {
	if err := pg.CheckHeld(ph, "KeepPending"); err != nil {
		return false, err
	}
	if path == "" {
		return false, nil
	}
	rel, ok := pg.WikiRel(path)
	if !ok || !filepath.IsLocal(rel) {
		return false, pagefiles.NothingWritten(slug+" couldn't be looked up", errors.New("not a page's path"))
	}
	if there, err := pg.PageInStore(context.Background(), strings.TrimSuffix(rel, ".md")); err != nil || !there {
		return false, err
	}
	return pg.keepHeld(ph, rel, path, slug)
}

// keepHeld: KeepPending of any file there, a page or an upload: what rel (at
// path) holds uncommitted committed as "Save <name>". False too where git
// tells nothing of it, as of a file it takes nothing of: the write after it
// is a Landing that Restores where its user may not have seen what is there.
func (pg *Pages) keepHeld(ph shared.PagesHeld, rel, path, name string) (bool, error) {
	if files, err := pg.UnversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel}); err != nil || len(files) == 0 {
		return false, shared.PendingUnknown(err)
	}
	author, err := pg.CommitAuthorOf(ph, path, "")
	if err != nil {
		return false, shared.PendingUnknown(err)
	}
	if err := pg.CommitThere(ph, author, commitwords.PageSaved.Say(name), true, path); err != nil {
		return false, pagefiles.NotCommittedFirst(name+" has text not in git yet, which", err)
	}
	return true, nil
}

// PendingNote: what a tool's answer says when keepPending committed text
// the user may still be editing.
// Open to the doors as a pure function.
//
//zone:door
func PendingNote(slug string, kept bool) string {
	if !kept {
		return ""
	}
	return "\nNote: " + slug + " had changes that weren't committed yet (the user may be editing it " +
		"in the browser); they were committed first, as \"Save " + slug + "\", and kept."
}

// PendingPagesNote: PendingNote for KeepPendingPages.
// Open to the doors as a pure function.
//
//zone:door
func PendingPagesNote(n int, what string) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("\nNote: %d of the pages had changes that weren't committed yet (the user may be "+
		"editing them in the browser); they were committed first, as \"Save %s\", and kept.", n, what)
}

// EnsurePrivateHome makes the home of user's private space name (their
// personal space's for "") when it is missing (committed in their name),
// with its place's text (HomeText); returns its slug, "" where they have no such space.
func (pg *Pages) EnsurePrivateHome(ph shared.PagesHeld, user access.Asker, name string) (string, error) {
	if err := pg.CheckHeld(ph, "EnsurePrivateHome"); err != nil {
		return "", err
	}
	slug := pg.PrivateSpaceHome(user, name)
	if slug == "" {
		return "", nil
	}
	p := pg.PagePathKey(slug)
	if p == "" {
		// A file where the home's folder would be is no home made: said
		// (pathUnjudged), not the slug of a page that isn't there.
		if err := pg.pathUnjudged(user, slug, slug); err != nil {
			return "", err
		}
		return slug, nil
	}
	err := pg.EnsureHomeOp(ph, user, slug, pg.HomeText(pg.PlaceOf(slug)))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return "", err
	}
	return slug, err
}

// MakeHomeOp makes the page slug, a home (a space's, the wiki's, an
// import's), with text where it isn't there, committed in user's name
// ("Create <slug>"); one there is left as it is. Whose home it is, and
// whether user may make it, is asked by the caller. Whether it is there
// is asked of the store, a look it can't make refusing it (never "not
// there"); a page made after the look is not written over (the write's
// zero Expect: landPage refuses it as there). made: it was written,
// also where the error says it is not committed.
func (pg *Pages) MakeHomeOp(ph shared.PagesHeld, user access.Asker, slug, text string) (made bool, err error) {
	if err := pg.CheckHeld(ph, "MakeHomeOp"); err != nil {
		return false, err
	}
	return pg.makeHomeIn(ph, user, slug, text, pg.PageStore(), false)
}

// EnsureHomeOp: MakeHomeOp for a visit that opens the home after it (a
// private space's, a made space's): a home made by hand after the look
// is the home to open, no refusal (it is never written over).
func (pg *Pages) EnsureHomeOp(ph shared.PagesHeld, user access.Asker, slug, text string) error {
	if err := pg.CheckHeld(ph, "EnsureHomeOp"); err != nil {
		return err
	}
	_, err := pg.makeHomeIn(ph, user, slug, text, pg.PageStore(), true)
	return err
}

// makeHomeIn: MakeHomeOp, whether the home is there asked of pages (the
// wiki's PageStore; another only in a test, to look otherwise); ensure:
// EnsureHomeOp's.
func (pg *Pages) makeHomeIn(ph shared.PagesHeld, user access.Asker, slug, text string, pages storage.Pages, ensure bool) (made bool, err error) {
	// The name rules first (PagePathKey: SafeSlug and the layout's key),
	// which read no store; whose home it is was asked by the caller (the
	// start's is Zonewiki's own, ungated).
	file := pg.PagePathKey(slug)
	if file == "" {
		return false, pg.UnsafeRefusal(user, slug, slug, false)
	}
	if there, err := storage.Exists(context.Background(), pages, path.Clean(slug)); err != nil || there {
		return false, err
	}
	_, err = pg.landPage(ph, user, slug, shared.FileLand{Path: file, Text: &text}, shared.FileWrites{}, commitwords.PageCreated.Say(slug), doorBrowser, false)
	if r, ok := refusal.RefusalOf(err); ok && ensure && r.Kind == refusal.RefusedExists {
		return false, nil // made meanwhile: the home to open
	}
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return false, err
	}
	pg.Added(int64(len(text)))
	return true, err
}
