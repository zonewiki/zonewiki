// Page operations, a page's own writes: delete, restore, create, replace,
// write several, set aside, keep mine, links to a new page, drafts, a
// change. The door every write goes through is placelanding.go.

package pages

import (
	"cmp"
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// DeletePageOp deletes the page, what it held uncommitted committed first
// (keepPending: Deleted Pages brings back its last text). kept: it did.
// The removal rests on the page as WritablePage found it: one changed by
// hand since is not taken away (landPage).
func (pg *Pages) DeletePageOp(ph shared.PagesHeld, user access.Asker, slug, suffix string) (kept bool, err error) {
	if err := pg.CheckHeld(ph, "DeletePageOp"); err != nil {
		return false, err
	}
	file, err := pg.WritablePage(user, slug)
	if err != nil {
		return false, err
	}
	if pg.IsProtected(slug) {
		return false, refusal.RefuseAs(refusal.RefusedProtected, msgPageHomeNotDeleted, slug)
	}
	at, err := pg.PageStamp(slug)
	if err != nil {
		return false, err
	}
	keep := func() (err error) {
		kept, err = pg.KeepPending(ph, file, slug)
		return err
	}
	_, err = pg.landPage(ph, user, slug, shared.FileLand{Path: file, At: at}, shared.FileWrites{First: keep}, commitwords.PageDeleted.Say(slug)+suffix, doorOf(suffix), false)
	pg.ForgetUsage()
	return kept, err
}

// landPage: one page's write (page: its file, its text, nil to take it
// away, and the stamp of the read it rests on, the zero Stamp for a page
// not there) as user's, in one commit message, before done first:
// LandFiles. A page not as it was read refuses it, nothing written
// (changedRefusal, in door's words). placed: the page's stamp as
// written, what a write after it rests on. restores: it brings back a
// version (store.Landing's AsksNoRoom: no room asked, as no restore is).
func (pg *Pages) landPage(ph shared.PagesHeld, user access.Asker, slug string, page shared.FileLand, before shared.FileWrites, message string, door writeDoor, restores bool) (placed storage.Stamp, err error) {
	_, landed, err := pg.LandFiles(ph, user, []shared.FileLand{page}, before, store.Landing{User: user.Name, Message: message, AsksNoRoom: restores})
	if pg.ChangedMeanwhile(err) {
		return placed, pg.changedRefusal([]PageWrite{{Slug: slug, IsNew: page.At.IsZero()}}, []shared.FileLand{page}, door)
	}
	return landed.At[page.Path], err
}

// doorOf: who asked for a write whose commit message ends in suffix: an
// assistant where it carries the assistant's trailer (mcp's msgSuffix,
// history.AssistantWrote), else a person in the browser.
func doorOf(suffix string) writeDoor {
	if history.AssistantWrote(suffix) {
		return doorAssistant
	}
	return doorBrowser
}

// RestorePageOp writes the page's text as of version sha (a commit in its
// log, PageLog, and no other: one from before the page came into its
// space answers as one it never had; a deleted page comes back from the
// version before its deletion), what it held uncommitted committed
// first. old: its text before, nil when it was deleted.
func (pg *Pages) RestorePageOp(ph shared.PagesHeld, user access.Asker, slug, sha, suffix string) (old *string, kept bool, err error) {
	if err := pg.CheckHeld(ph, "RestorePageOp"); err != nil {
		return nil, false, err
	}
	if !pg.Cfg.Caps.History {
		return nil, false, refusal.RefuseAs(refusal.RefusedNotFound, MsgPageNoHistory)
	}
	path := ""
	if pg.CanWrite(user, slug) {
		path = pg.PagePathKey(slug)
	}
	if path == "" {
		return nil, false, pg.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	log, err := pg.PageLog(user, false, path)
	if err != nil {
		return nil, false, err
	}
	content, deleted, ok, err := pg.VersionText(context.Background(), path, log, sha)
	if err != nil {
		return nil, false, err
	}
	i := history.VersionIndex(log, sha)
	if !ok || deleted || i < 0 {
		return nil, false, refusal.RefuseAs(refusal.RefusedNotFound, msgPageVersionHasNoText, history.ShortID(sha), slug)
	}
	return pg.restoreText(ph, user, path, slug, content, log[i].Sha.ID.Short(), suffix, false)
}

// RestoreDeletedOp brings back the page slug that the commit sha took out
// of its place, as it was last (DeletedVersion): Deleted Pages' Restore,
// for a page that is gone, which its history may no longer reach (a page
// renamed to its name since follows its own past). Refused as
// RestorePageOp refuses, for who may not write there, for a commit that
// took no page of that name away, and while a page is at the name (its
// History restores a version of it).
func (pg *Pages) RestoreDeletedOp(ph shared.PagesHeld, user access.Asker, slug, sha, suffix string) (kept bool, err error) {
	if err := pg.CheckHeld(ph, "RestoreDeletedOp"); err != nil {
		return false, err
	}
	if !pg.Cfg.Caps.History {
		return false, refusal.RefuseAs(refusal.RefusedNotFound, MsgPageNoHistory)
	}
	path := ""
	if pg.CanWrite(user, slug) {
		path = pg.PagePathKey(slug)
	}
	if path == "" {
		return false, pg.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	if err := pg.pageTaken(slug); err != nil {
		return false, err
	}
	version, content, ok := pg.DeletedVersion(user, slug, sha)
	if !ok {
		return false, refusal.RefuseAs(refusal.RefusedNotFound, msgPageVersionHasNoText, history.ShortID(sha), slug)
	}
	_, kept, err = pg.restoreText(ph, user, path, slug, content, version.Short(), suffix, true)
	return kept, err
}

// nameRefusal: the one place a typed name's answer from the name gate
// (named: access.NameFor of probe for user, a folder's
// FolderNameFor) becomes a write's refusal: nil for
// a name kept (NameKept); the name's own words for one the rules refuse
// (pagefiles.UnsafeRefusal of name, quoted or not: the same whoever asks);
// unseen, the door's own refusal of a place the user isn't in, built by
// the caller, for a place they don't see, made, listed or absent alike,
// the store not asked; and UnsafeRefusal for one they see that the store
// gives no file (design 6e-probe). Asked before any other check of the
// target.
func (pg *Pages) nameRefusal(user access.Asker, named access.Naming, probe, name string, quoted bool, unseen error) error {
	switch named {
	case access.NameKept:
		return nil
	case access.NameRefused:
		return pagefiles.UnsafeRefusal(pg.Layout(), name, quoted)
	case access.NameUnseen:
		return unseen
	case access.NameUnjudged:
		return pg.NameUnread(user, probe, name)
	}
	return pg.UnsafeRefusal(user, probe, name, quoted)
}

// NameUnread: why slug's name couldn't be judged for user, who sees its
// place and was answered NameUnjudged: the store's error (pathUnjudged, of
// name), or, where the store answers again by now, only that it didn't.
// Never a refusal of the name; it says that nothing was changed
// (pagefiles.NothingChanged), and no name.
func (pg *Pages) NameUnread(user access.Asker, slug, name string) error {
	if err := pg.pathUnjudged(user, slug, name); err != nil {
		return err
	}
	return pagefiles.NothingWritten(nameUnreadWhy, errors.New("the store couldn't be asked a moment ago"))
}

// nameUnreadWhy: what a write says that stopped as the store couldn't be
// asked of its page (NothingWritten), naming no page and no place.
const nameUnreadWhy = "a part of the wiki couldn't be read"

// unreadOr: refused, the refusal of a write that asks for slug, a name the
// store didn't give a file; but NameUnread's error where user sees slug's
// place and the store couldn't be asked, which refused would call wrong or
// missing.
func (pg *Pages) unreadOr(user access.Asker, slug string, refused error) error {
	if pg.NameFor(user, slug) == access.NameUnjudged {
		return pg.NameUnread(user, slug, slug)
	}
	return refused
}

// UnsafeRefusal: why SafePath gave probe, a page's slug or a page's in
// the folder name (to move or import into), no file: pathUnjudged's
// answer where it has one, else the name's refusal
// (pagefiles.UnsafeRefusal of name, quoted or not). What every write
// asks where SafePath gave no file, so that a write a file on the way
// stops is told so, not that the name is a hidden folder's.
func (pg *Pages) UnsafeRefusal(user access.Asker, probe, name string, quoted bool) error {
	if err := pg.pathUnjudged(user, probe, name); err != nil {
		return err
	}
	return pagefiles.UnsafeRefusal(pg.Layout(), name, quoted)
}

// pathUnjudged: where SafePath gave slug no file, the store's error for a
// name the rules take (Access.SafeSlug) whose path the store couldn't
// judge (a folder on the way it may not look in, a link that leads
// nowhere it can follow): that error, not a refusal of the name nor "no
// page", is the answer, as PageInStore's where SafePath gave a file; and
// where a part of the way is a file (the store's "not there" with
// syscall.ENOTDIR: no page is there, and none can be written)
// MsgPageFileInWay, of name (slug, or the folder the caller was asked
// for), as a link in the file's place msgPageIsLink; a name too long for a
// file is msgPageNameLong. The error only to a user who sees slug's place, the file in the
// way only to one who may write slug (one who may not is told what they'd
// be told anyway, of nothing on the disk); nil otherwise, the store not
// asked for who doesn't see it, and where it says no page is there. A
// store that couldn't be asked is said as a write that changed nothing
// (nameUnreadWhy), the store's error kept in it for the log.
func (pg *Pages) pathUnjudged(user access.Asker, slug, name string) error {
	if _, named := pg.SafeSlug(slug); !named || !pg.CanSee(user, slug) {
		return nil
	}
	_, err := pg.PageStore().Stat(context.Background(), path.Clean(slug))
	switch {
	case errors.Is(err, syscall.ENOTDIR) && pg.CanWrite(user, slug):
		return refusal.Refuse(msgPageFileInWay, name)
	case errors.Is(err, syscall.ELOOP):
		return refusal.Refuse(msgPageIsLink, name)
	case err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
		return nil
	case errors.Is(err, syscall.ENAMETOOLONG):
		return refusal.Refuse(msgPageNameLong, name)
	case storage.NoPageFile(err): // the name's own fault, no store's
		return err
	}
	return pagefiles.NothingWritten(nameUnreadWhy, err)
}

// pageTaken: nil where no page is at slug, a name user may write (the
// caller asked) and found free for a page to be made there; refused as
// existing where one is (MsgPageExists), the store's error where it
// couldn't say: never "free" unsaid.
func (pg *Pages) pageTaken(slug string) error {
	there, err := pg.PageInStore(context.Background(), slug)
	switch {
	case err != nil:
		return err
	case there:
		return refusal.RefuseAs(refusal.RefusedExists, msgPageExists, slug)
	}
	return nil
}

// restoreText writes content, the version short of the page slug (its
// file), as user's restore: RestorePageOp's write, resting on the read of
// what the page holds; a deleted page's (gone: RestoreDeletedOp) on no page
// being there, as pageTaken found it (a page made or changed by hand since
// is not overwritten: landPage).
func (pg *Pages) restoreText(ph shared.PagesHeld, user access.Asker, file, slug, content, short, suffix string, gone bool) (old *string, kept bool, err error) {
	old, at, err := pg.CurrentPageAt(context.Background(), slug)
	if err != nil {
		return nil, false, err
	}
	if gone {
		at = storage.Stamp{}
	}
	if old != nil && *old == content {
		return old, false, refusal.RefuseAs(refusal.RefusedUnchanged, msgPageAlreadyVersion, slug, short)
	}
	keep := func() (err error) {
		kept, err = pg.KeepPending(ph, file, slug)
		return err
	}
	_, err = pg.landPage(ph, user, slug, shared.FileLand{Path: file, Text: &content, At: at}, shared.FileWrites{First: keep}, commitwords.PageRestored.Say(slug, short)+suffix, doorOf(suffix), true)
	return old, kept, err
}

// CreatePageOp makes the page slug with content; refused when it
// exists, or can't be made there by user (another user's folder answers
// as missing): WritePagesOp with one new page.
func (pg *Pages) CreatePageOp(ph shared.PagesHeld, user access.Asker, slug, content, suffix string) error {
	if err := pg.CheckHeld(ph, "CreatePageOp"); err != nil {
		return err
	}
	_, err := pg.CreatePagePointsOp(ph, user, slug, content, suffix)
	return err
}

// CreatePagePointsOp: CreatePageOp, which also says which pages its links
// were pointed at (PointIntoSpace): an assistant's write tells it.
func (pg *Pages) CreatePagePointsOp(ph shared.PagesHeld, user access.Asker, slug, content, suffix string) (pointed []string, err error) {
	if err := pg.CheckHeld(ph, "CreatePagePointsOp"); err != nil {
		return nil, err
	}
	_, err = pg.WritePagesOp(ph, user, PagesWrite{
		Pages:   []PageWrite{{Slug: slug, Text: content, IsNew: true}},
		Message: commitwords.PageCreated.Say(slug) + suffix,
		pointed: &pointed,
	})
	return pointed, err
}

// PageWrite: a page WritePagesOp writes, the text it is to hold, and
// whether it is to be new (not there yet) or there already; for one there
// already, At: the stamp of the read its text was made from (the zero
// Stamp: none, the stamp WritablePage's look finds is taken).
type PageWrite struct {
	Slug, Text string
	IsNew      bool
	At         storage.Stamp
}

// PagesWrite: what WritePagesOp writes, in one commit.
type PagesWrite struct {
	Pages   []PageWrite
	Message string            // the commit's message, its suffix included
	What    string            // names the pages in "Save <what>", the commit of text kept first
	asIs    bool              // the texts written as given, their links not pointed into their space (pointPages): a rewrite of what pages name, not a writer's text
	pointed *[]string         // where not nil, gets the pages the pages' links were pointed at (PointIntoSpace)
	files   []shared.FileLand // other files written in the same landing, each new (an import's uploads)
	quiet   bool              // who the pages name is told nothing (news's mentions.go): an import's text was written elsewhere
	door    writeDoor         // who is told of a page changed meanwhile (changedRefusal's words)
	asked   bool              // GuidePullsRefused was asked by the caller, of every state its writes leave (FileWrites.Asked)
}

// WritePagesOp writes pages, each new or there already, in one commit:
// the rules of making and of replacing a page, said once. A new page must
// have a path (SafePath), be user's to write (CanWrite) and not be there
// yet; one there already must be user's to write (WritablePage). One page
// that isn't as it was said to be, or is named twice, refuses the whole of
// it, with nothing written; so does a wiki without room for the new pages'
// text (CheckRoom; replacing a page's text never asks). What the pages
// there already held uncommitted is committed first (KeepPendingPages:
// what, as the note about it names the pages), so the commit holds only
// this write; files go into it too, each new (one there now refuses the
// whole of it as uploaded meanwhile). The pages are landed in one
// (LandFiles): all or none; a page made or changed since it was looked
// at (or read: At) refuses the whole of it (changedRefusal), and a
// failure once they are in place says they are written, not committed.
// Each page's links are pointed into its space (PointIntoSpace), but an
// import's, which keep what the import wrote. Returns how many pages had
// text kept.
func (pg *Pages) WritePagesOp(ph shared.PagesHeld, user access.Asker, w PagesWrite) (kept int, err error) {
	if err := pg.CheckHeld(ph, "WritePagesOp"); err != nil {
		return 0, err
	}
	files := make([]shared.FileLand, len(w.Pages))
	paths := make([]string, len(w.Pages))
	var there []string
	var room int64
	seen := map[string]bool{}
	pg.pointPages(w)
	for i, p := range w.Pages {
		if files[i], err = pg.pageToWrite(user, p); err != nil {
			return 0, err
		}
		files[i].Text, paths[i] = &w.Pages[i].Text, files[i].Path
		if p.IsNew {
			room += int64(len(p.Text))
		} else {
			there = append(there, files[i].Path)
		}
		if seen[paths[i]] {
			return 0, refusal.Refuse(msgPageNamedTwice, p.Slug)
		}
		seen[paths[i]] = true
	}
	if err := pg.CheckRoom(room); err != nil {
		return 0, err
	}
	keep := func() (err error) {
		if len(there) > 0 {
			kept, err = pg.KeepPendingPages(ph, there, w.What)
		}
		return err
	}
	written, _, err := pg.LandFiles(ph, user, append(slices.Clip(files), w.files...), shared.FileWrites{First: keep, Asked: w.asked}, store.Landing{User: user.Name, Message: w.Message, Quiet: w.quiet})
	for i, p := range w.Pages {
		if p.IsNew && slices.Contains(written, paths[i]) {
			pg.Added(int64(len(p.Text)))
		}
	}
	for _, f := range w.files {
		if slices.Contains(written, f.Path) {
			pg.Added(f.Size)
		}
	}
	if pg.ChangedMeanwhile(err) { // never what was written all the same
		if taken := pg.filesTaken(w.files); taken != nil {
			return kept, taken
		}
		return kept, pg.changedRefusal(w.Pages, files, w.door)
	}
	return kept, err
}

// pointPages: each of w's pages' links pointed into its space
// (PointIntoSpace), the pages pointed at put in w.pointed; an import's
// keep what the import wrote.
func (pg *Pages) pointPages(w PagesWrite) {
	if w.door == doorImport || w.asIs {
		return
	}
	for i, p := range w.Pages {
		var pointed []string
		w.Pages[i].Text, pointed = pg.pointIntoSpace(p.Slug, p.Text)
		if w.pointed != nil {
			*w.pointed = append(*w.pointed, pointed...)
		}
	}
}

// filesTaken: WritePagesOp's refusal of files (each to be new) where one
// is there now, or can't be looked at: uploaded meanwhile (an import's
// words); nil where each is still not there.
func (pg *Pages) filesTaken(files []shared.FileLand) error {
	for _, f := range files {
		rel, _ := pg.WikiRel(f.Path)
		if _, err := pg.FileStore().Stat(context.Background(), filepath.ToSlash(rel)); !errors.Is(err, storage.ErrNotExist) {
			return refusal.RefuseAs(refusal.RefusedExists, msgImportUploadedMeanwhile, pagefiles.BaseName(f.Path))
		}
	}
	return nil
}

// pageToWrite: the file of p and the stamp its write rests on, as
// WritePagesOp may write it: a new page's (its path, the asker's to
// write, not there: the zero stamp), or one there already (WritablePage,
// with At, or the stamp its file has now); a refusal otherwise.
func (pg *Pages) pageToWrite(user access.Asker, p PageWrite) (shared.FileLand, error) {
	if !p.IsNew {
		file, err := pg.WritablePage(user, p.Slug)
		if err != nil {
			return shared.FileLand{}, err
		}
		at := p.At
		if at.IsZero() {
			at, err = pg.PageStamp(p.Slug)
		}
		return shared.FileLand{Path: file, At: at}, err
	}
	notYours := pg.RefuseNotWritable(user, p.Slug, msgPageFolderNotYours.With(p.Slug, pg.NotYoursFolder(p.Slug)))
	if err := pg.nameRefusal(user, pg.NameFor(user, p.Slug), p.Slug, p.Slug, false, notYours); err != nil {
		return shared.FileLand{}, err
	}
	if !pg.CanWrite(user, p.Slug) {
		return shared.FileLand{}, notYours
	}
	return shared.FileLand{Path: pg.PagePathKey(p.Slug)}, pg.pageTaken(p.Slug)
}

// PageStamp: the stamp of the page slug's file as it is now (Pages.Stat):
// what a write over it rests on where its caller read none.
func (pg *Pages) PageStamp(slug string) (storage.Stamp, error) {
	pi, err := pg.PageStore().Stat(context.Background(), path.Clean(slug))
	return pi.At, err
}

// changedRefusal: the refusal of a write of pages the store found not as
// they were looked at (storage.ErrChanged), nothing written: the first new
// page made meanwhile is said to exist (pageTaken), else the first page
// there already whose stamp is not the one its write rested on (files',
// as PageToWrite made them) said to have changed (in door's words),
// or the first there already where none is seen to differ.
func (pg *Pages) changedRefusal(pages []PageWrite, files []shared.FileLand, door writeDoor) error {
	changed, first := "", ""
	for i, p := range pages {
		if p.IsNew {
			if err := pg.pageTaken(p.Slug); err != nil {
				return err
			}
			continue
		}
		first = cmp.Or(first, p.Slug)
		if changed == "" {
			if at, err := pg.PageStamp(p.Slug); err != nil || at != files[i].At {
				changed = p.Slug
			}
		}
	}
	slug := cmp.Or(changed, first, pages[0].Slug)
	switch door {
	case doorAssistant:
		return refusal.RefuseAs(refusal.RefusedConflict, msgPageChangedCallAgain, slug)
	case doorImport:
		return refusal.RefuseAs(refusal.RefusedConflict, msgImportChangedMeanwhile, slug)
	}
	return refusal.RefuseAs(refusal.RefusedConflict, MsgPageChangedMeanwhile, slug)
}

// writeDoor: who asked for a write of pages, as its refusals word it:
// a person in the browser (the zero writeDoor), an assistant over MCP,
// an import.
type writeDoor int

const (
	doorBrowser writeDoor = iota
	doorAssistant
	doorImport
)

// SetAsideOp: the editor's text mine, which lost to theirs (what the page
// holds: a conflict's Reload theirs), is committed as user's and the page
// put back as it is, so what was typed is in the page's history and not
// lost: two commits, "Set aside an edit of <slug>" and "Reload <slug>".
// What the page held that was never in git is committed first. Both
// writes are asked as one, before the first (GuidePullsRefused, of each
// text against the page as it is now), so a refusal leaves nothing
// committed, and putting back what the page held is never refused for the
// text set aside before it. A commit that fails stops it there: putting
// theirs back would lose the text. The first write rests on the read of
// theirs (s, EditorRead; where s has no stamp, the page as WritablePage
// found it), the second on the page as the first left it: a hand edit
// before either is not overwritten (landPage); one before the second is
// told as mine set aside and the page not reloaded. Then user's draft
// left is done where it is theirs, the one their editor was offered
// (DropDraft, s.LeftBase) or mine as just set aside (its words are in the
// history now: a draft of no base, which no offered hash names, goes
// too); another stays, as one a second tab left since. Under the page
// lock (ph), each compare against the draft as stored then.
func (pg *Pages) SetAsideOp(ph shared.PagesHeld, user access.Asker, s *EditorSave, mine, theirs string) error {
	if err := pg.CheckHeld(ph, "SetAsideOp"); err != nil {
		return err
	}
	slug := s.Slug
	file, err := pg.WritablePage(user, slug)
	if err != nil {
		return err
	}
	for _, text := range []*string{&mine, &theirs} {
		if err := pg.GuidePullsRefused(user, map[string]*string{file: text}); err != nil {
			return err
		}
	}
	at := s.at
	if at.IsZero() {
		if at, err = pg.PageStamp(slug); err != nil {
			return err
		}
	}
	keep := func() error {
		_, err := pg.KeepPending(ph, file, slug)
		return err
	}
	if at, err = pg.landPage(ph, user, slug, shared.FileLand{Path: file, Text: &mine, At: at}, shared.FileWrites{First: keep, Asked: true}, commitwords.PageSetAside.Say(slug), doorBrowser, false); err != nil {
		return err
	}
	_, _, err = pg.LandFiles(ph, user, []shared.FileLand{{Path: file, Text: &theirs, At: at}}, shared.FileWrites{Asked: true}, store.Landing{User: user.Name, Message: commitwords.PageReloaded.Say(slug)})
	switch {
	case pg.ChangedMeanwhile(err):
		return refusal.RefuseAs(refusal.RefusedConflict, msgPageSetAsideNotReloaded, slug)
	case err != nil:
		return err
	}
	pg.DropDraft(ph, user.Name, slug, theirs, s.LeftBase)
	pg.DropDraft(ph, user.Name, slug, mine, "")
	return nil
}

// KeepMineOp: the editor's Keep mine after a conflict: whatever the page
// holds is replaced, but never what was never in git, which is committed
// first (keepPending), once the write may be made; then the text is the
// user's draft, as any save (WriteDraft).
func (pg *Pages) KeepMineOp(ph shared.PagesHeld, user access.Asker, s *EditorSave, text string) error {
	if err := pg.CheckHeld(ph, "KeepMineOp"); err != nil {
		return err
	}
	keep := func() error {
		_, err := pg.KeepPending(ph, s.Path, s.Slug)
		return err
	}
	return pg.writeDraft(ph, user, s, text, false, keep)
}

// LinkNewOp: the page slug, which isn't there yet and would be a shared one,
// is to be made in the folder of the page on instead (LinkNewTarget), or,
// slug one of on's own space, shared instead (LinkSharedTarget). Every
// link to slug on that page points at the page it returns from now (one
// commit, in on's space alone); the page itself is made when its editor
// first saves. Where a link on on leads to the page in its space already
// (a bare one does under SpaceStores) there is nothing to point; one that
// names the shared page from the top stays (pointLinksOp).
func (pg *Pages) LinkNewOp(ph shared.PagesHeld, user access.Asker, on, slug string) (target string, err error) {
	if err := pg.CheckHeld(ph, "LinkNewOp"); err != nil {
		return "", err
	}
	l := pg.Layout()
	on, slug = l.Slug(on), l.Slug(slug)
	if pg.LinksInSpace(user, on, slug) {
		if target, err = pg.LinkSharedTarget(user, on, slug); err != nil {
			return "", err
		}
		// One written from the top ("/dev/idea") names the space's page as a
		// bare one does, not the shared page on purpose: pointed too.
		return target, pg.pointUnmaskedOp(ph, user, on, slug, target, mdtext.MaskCode)
	}
	if target, _, err = pg.LinkNewTarget(user, on, slug); err != nil {
		return "", err
	}
	if l == place.SpaceStores {
		text, err := pg.ReadPage(context.Background(), on)
		if err != nil {
			return "", err
		}
		if pg.leadsThere(text, on, target) {
			return target, nil
		}
	}
	return target, pg.pointLinksOp(ph, user, on, slug, target)
}

// leadsThere: whether a link in text, the page on's, leads to target already.
func (pg *Pages) leadsThere(text, on, target string) bool {
	return pagefiles.PageLinkTargets(text, pg.LinksFrom(on), pg.Kinds)[target]
}

// LinkNewPoints: whether the page on has a link LinkNewOp of slug goes by,
// target the page LinkNewTarget gave for them: one that leads to target
// already, or one to slug it points there, not from the top. What the
// editor asks before it offers the click, which would be refused; false,
// logged, where the page can't be read.
func (pg *Pages) LinkNewPoints(on, slug, target string) bool {
	text, err := pg.ReadPage(context.Background(), on)
	if err != nil {
		oplog.Logf("link new page: %s couldn't be read: %v", on, err)
		return false
	}
	return pg.Layout() == place.SpaceStores && pg.leadsThere(text, on, target) || pg.pointedText(text, on, slug, target, maskedTop) != text
}

// linkingPlace: the place of the page on, whose link to a missing page is
// to be pointed elsewhere: one of user's private pages, or a page of a
// group they are in, that is there and that they may change. Refused for
// anything else, a store that can't say whether on is there among it
// (its error in the log alone).
func (pg *Pages) linkingPlace(user access.Asker, on string) (place.Place, error) {
	p := pg.PlaceOf(on)
	if on == "" || !pg.CanSee(user, on) || p.Shared() {
		return place.Place{}, refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, on)
	}
	if there, err := pg.PageInStore(context.Background(), on); !there || err != nil {
		if err != nil {
			oplog.Logf("link new page: %s couldn't be looked up: %v", on, err)
		}
		return place.Place{}, refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, on)
	}
	if !pg.CanWrite(user, on) {
		return place.Place{}, pg.RefuseNotWritable(user, on, msgNoPage.With(on))
	}
	return p, nil
}

// LinksInSpace: slug is a page of on's own space, where a bare link on on
// leads under SpaceStores ("dev/idea" for [[idea]] on dev/notes), and on a
// page whose links user may point elsewhere (linkingPlace): the new page's
// editor says whose it will be. Never under OneStore, whose bare links
// lead to the top.
func (pg *Pages) LinksInSpace(user access.Asker, on, slug string) bool {
	folder := pg.Layout().LinkedFolder(pg.PlaceOf(on))
	if pg.Layout() != place.SpaceStores || folder == "" || !strings.HasPrefix(slug, folder+"/") {
		return false
	}
	_, err := pg.linkingPlace(user, on)
	return err == nil
}

// LinkSharedTarget: LinkNewTarget the other way (Make it shared instead):
// the shared page the missing page slug of on's own space (LinksInSpace)
// is made as instead, by its name in the main space ("main/idea" for
// "dev/idea"), where user may make it. Refused where either page is
// there, or the store can't say it isn't (its error in the log alone).
func (pg *Pages) LinkSharedTarget(user access.Asker, on, slug string) (string, error) {
	if !pg.LinksInSpace(user, on, slug) {
		return "", refusal.Refuse(msgPageNothingToMake)
	}
	target := pg.Layout().MainFolder() + strings.TrimPrefix(slug, pg.Layout().LinkedFolder(pg.PlaceOf(on)))
	for _, page := range []string{slug, target} {
		if !pg.PageNamed(page) || !pg.CanWrite(user, page) {
			return "", refusal.Refuse(msgPageNothingToMake)
		}
		if there, err := pg.PageInStore(context.Background(), page); there || err != nil {
			if err != nil {
				oplog.Logf("link new page: %s couldn't be looked up: %v", page, err)
			}
			return "", refusal.Refuse(msgPageNothingToMake)
		}
	}
	return target, nil
}

// LinkNewTarget: the page in the folder of the page on that a link there to
// the missing page slug, which would be a shared one, makes instead
// ("spaces/dev/idea" for [[idea]] on spaces/dev/notes), and the group whose
// it is ("" the user's own): on is a page whose links they may point
// elsewhere (linkingPlace), and they may make the page in its folder, on's
// own (SharedNewOffer). Refused for anything else.
func (pg *Pages) LinkNewTarget(user access.Asker, on, slug string) (target, group string, err error) {
	on, slug = pg.Layout().Slug(on), pg.Layout().Slug(slug)
	if slug == "" {
		return "", "", refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, on)
	}
	p, err := pg.linkingPlace(user, on)
	if err != nil {
		return "", "", err
	}
	// In on's own folder, where its readers are: never the user's own for
	// a page of no space (the wiki's guide an admin writes).
	_, name, _ := place.StoreOf(pg.Layout(), slug) // its name in main's store: SharedNewOffer's
	if target, group = pg.SharedNewOffer(user, slug, access.NewFrom(p)); target == "" || pg.Layout().LinkedFolder(p) == "" || target != pg.Layout().LinkedFolder(p)+"/"+name {
		return "", "", refusal.Refuse(msgPageNothingToMake)
	}
	if !pg.CanWrite(user, target) {
		return "", "", pg.RefuseNotWritable(user, target, msgNoPage.With(target))
	}
	return target, group, nil
}

// RelinkOp: the missing page slug, opened from a link on the page on, was
// meant to be target, a page of the same name user sees elsewhere
// (SameNamePages: the editor's Did you mean). Every link to slug on that
// page points at target from now (one commit). A slug in a place user
// doesn't see is refused as one not looked for, made, listed or absent
// alike, before the store is asked of it (NameFor).
func (pg *Pages) RelinkOp(ph shared.PagesHeld, rq *shared.Req, on, slug, target string) error {
	if err := pg.CheckHeld(ph, "RelinkOp"); err != nil {
		return err
	}
	l := pg.Layout()
	on, slug, target = l.Slug(on), l.Slug(slug), l.Slug(target)
	if on == "" || slug == "" || !pg.CanSee(rq.User, on) {
		return refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, on)
	}
	if pg.NameFor(rq.User, slug) != access.NameKept || !slices.Contains(pg.SameNamePages(rq, slug, MaxSameName), target) {
		return pg.unreadOr(rq.User, slug, refusal.Refuse(msgPageNotLookedFor, target, slug))
	}
	// A page there, or one the store couldn't say isn't, is not what was
	// looked for; the error only logged, the refusal the same as for a
	// page that is there.
	if there, err := pg.PageInStore(rq.Context(), slug); there || err != nil {
		if err != nil {
			oplog.Logf("relink: %s couldn't be looked up: %v", slug, err)
		}
		return refusal.Refuse(msgPageNotLookedFor, target, slug)
	}
	return pg.pointLinksOp(ph, rq.User, on, slug, target)
}

// MaxSameName: how many pages of a missing page's name the editor offers.
const MaxSameName = 5

// pointLinksOp: every link to slug on the page on points at target from now,
// in one commit "Link to <target> on <on>". A link keeps its words:
// [[Garden]] reads Garden, not the new path. Refused when on has no link
// to slug. A link from the wiki's top ([[/idea]]) is to that page on
// purpose, and stays (mdtext.TopLink). Links resolve from on and are written from it (LinksFrom,
// RewritePageLinks); a link's words are kept where it names slug as a
// page's target does (place.TargetRels). An embed names no page and stays
// (Kinds.IsEmbed).
func (pg *Pages) pointLinksOp(ph shared.PagesHeld, user access.Asker, on, slug, target string) error {
	return pg.pointUnmaskedOp(ph, user, on, slug, target, maskedTop)
}

// maskedTop: text with its code and its links from the top masked.
func maskedTop(text string) (string, []string) { return mdtext.MaskTopLinks(mdtext.MaskCode(text)) }

// pointUnmaskedOp: pointLinksOp for the links mask leaves in the page's
// text (pointedText). Where it leaves none but masked one to slug (from
// the top), the refusal says so, not that there is no link.
func (pg *Pages) pointUnmaskedOp(ph shared.PagesHeld, user access.Asker, on, slug, target string, mask func(text string) (string, []string)) error {
	_, _, _, err := pg.ChangePageOp(ph, user, on, linkToSaid(pg.Layout(), on, target), "", func(old string) (string, error) {
		text := pg.pointedText(old, on, slug, target, mask)
		switch {
		case text != old:
			return text, nil
		case pg.pointedText(old, on, slug, target, mdtext.MaskCode) != old:
			return "", refusal.Refuse(msgPageTopLinkStays, on, slug)
		}
		return "", refusal.Refuse(msgPageNoLinkTo, on, slug)
	})
	return err
}

// pointedText: text, the page on's, with every link to slug that mask
// leaves in it (its answer as mdtext.MaskCode's: the text and what it
// masked) pointed at target, its words kept.
func (pg *Pages) pointedText(text, on, slug, target string, mask func(text string) (string, []string)) string {
	f := pg.LinksFrom(on)
	masked, stash := mask(text)
	masked = mdtext.WikilinkRE.ReplaceAllStringFunc(masked, func(m string) string {
		l := mdtext.ParseWikilink(m)
		if page := strings.TrimSpace(l.Page); !l.HasLabel && !l.HasSection && !pg.Kinds.IsEmbed(m, false) && slices.Contains(place.TargetRels(f, page), slug) {
			l.Label, l.HasLabel = page, true
			return l.String()
		}
		return m
	})
	return mdtext.UnmaskCode(pg.RewritePageLinks(masked, slug, target, on, ""), stash)
}

// linkToSaid: the action pointLinksOp's commit says before the page on's
// name: LinkedTo, which names target, where target lies in on's space
// (place.StoreOf under l: who reads on's history; always one under
// OneStore); else LinkedToOtherSpace, which names nothing: this commit
// names only rels of the space it lands in, and where either's space
// can't be told, nothing. A question of spaces, not of where bytes are
// kept: never the store's StoreOf, whose one SQLite store holds every
// space (there a move's own commit is one for both: movedAcross).
func linkToSaid(l place.StoreLayout, on, target string) string {
	key, _, ok := place.StoreOf(l, on)
	toKey, _, toOK := place.StoreOf(l, target)
	if ok && toOK && key == toKey {
		return commitwords.LinkedTo.Say(target)
	}
	return commitwords.LinkedToOtherSpace.Say()
}

// pointIntoSpace: text, the page slug's text as a write is to make it,
// with each bare wikilink to a page that isn't there pointed into slug's
// space (mdtext.PointLinksInto, place.LinkedFolder): on a user's or a
// group's page [[idea]], with no shared page idea, is
// [[spaces/dev/idea|idea]], so the page it leads to is made the space's,
// never shared by mistake. A link to a page there (or one the store can't
// say isn't, resolved as a page view resolves it: mdtext.LinkSlug), to a
// place no space's, from the top ([[/idea]]: mdtext.TopLink) stays, and
// so does one that renders as no link (render.RenderedWikilinks). A shared
// page's text and a note's stay as they are: a note's links are pointed
// where it is filed (MoveQuicknote, AppendQuicknote). Only a write of the
// page's own text points it: LinkNewOp's pointLinksOp changes the one link
// (ChangePageOp), never the page's others. Returns the pages pointed at.
// Under the wiki's layout: pointIntoSpaceIn.
func (pg *Pages) pointIntoSpace(slug, text string) (string, []string) {
	return pg.pointIntoSpaceIn(pg.Layout(), slug, text)
}

// pointIntoSpaceIn: pointIntoSpace under the layout l. Under any but
// OneStore (SpaceStores) the text stays as it is: a bare wikilink there is in its page's space
// already (place.ResolveLink), so none is shared by mistake.
func (pg *Pages) pointIntoSpaceIn(l place.StoreLayout, slug, text string) (string, []string) {
	if l != place.OneStore {
		return text, nil
	}
	folder := l.LinkedFolder(pg.PlaceOf(slug))
	if folder == "" || pg.IsQuicknote(slug) || !strings.Contains(text, "[[") {
		return text, nil
	}
	_, body := mdtext.ParseFrontmatter(text)
	rendered := render.RenderedWikilinks(body)
	there := func(name string) bool {
		t, err := pg.PageInStore(context.Background(), name)
		return t || err != nil
	}
	return mdtext.PointLinksInto(text, mdtext.LinkPointing{Folder: folder,
		Rendered: func(i int, inner string) bool { return inner != "" && rendered[i] == inner },
		Stays: func(page, link string) bool {
			if !pg.PlaceOf(link).Shared() || !pg.PageNamed(folder+"/"+link) {
				return true
			}
			return there(mdtext.LinkSlug(page, there))
		}})
}

// WriteDraft writes the editor's text to the page s (s.Current: what it
// holds, nil for none, read at its stamp: EditorRead; the same text isn't
// written again): an auto-save or a ticked checkbox stays a draft, not
// committed, the writer's (a draft Landing; one placed whose folder sync
// failed is written all the same, logged; one of the text the page holds
// writes nothing and notes the writer where nobody is noted, as after a
// crash); Done's save (commit), its links pointed into the page's space
// first (PointIntoSpace: a draft keeps the text as typed, so the
// editor's textarea is what was sent), commits it as "Update <slug>",
// also when only the file was dirty. s.Written: the text it writes.
// A save that rests on the text read joins the draft there, another
// user's too: one draft, its writers named by the version that takes it
// (store.Store.LandWrites); one that may not is kept from taking text
// not its own (keepUnlessJoined). A page's
// first save makes it, so it needs room (CheckRoom); an edit never does.
// The write rests on that stamp: a page changed since (by hand, between the
// read and the write) refuses it, nothing written (ChangedMeanwhile).
func (pg *Pages) WriteDraft(ph shared.PagesHeld, user access.Asker, s *EditorSave, text string, commit bool) error {
	if err := pg.CheckHeld(ph, "WriteDraft"); err != nil {
		return err
	}
	if commit {
		text, _ = pg.pointIntoSpace(s.Slug, text)
	}
	s.Written = text
	return pg.writeDraft(ph, user, s, text, commit, nil)
}

// writeDraft: WriteDraft, first done (where not nil) once the write may be
// made, in place of keepUnlessJoined (Keep mine's keepPending).
func (pg *Pages) writeDraft(ph shared.PagesHeld, user access.Asker, s *EditorSave, text string, commit bool, first func() error) error {
	slug, path, current := s.Slug, s.Path, s.Current
	if !pg.CanWrite(user, slug) || !pg.savesItsPage(s) {
		return pg.RefuseNotWritable(user, slug, msgNoPage.With(slug))
	}
	if current == nil {
		if err := pg.CheckRoom(int64(len(text))); err != nil {
			return err
		}
	}
	others := first
	if others == nil {
		others = func() error { return pg.keepUnlessJoined(ph, user, s) }
	}
	l := store.Landing{User: user.Name, Message: commitwords.PageUpdated.Say(slug), Draft: !commit}
	if current != nil && *current == text {
		return pg.sameTextDraft(ph, slug, path, l, others)
	}
	written, _, err := pg.LandFiles(ph, user, []shared.FileLand{{Path: path, Text: &text, At: s.at}}, shared.FileWrites{First: others}, l)
	if current == nil && (err == nil || pagefiles.WrittenAnyway(err)) {
		pg.Added(int64(len(text)))
	}
	if l.Draft && len(written) > 0 && pagefiles.WrittenAnyway(err) {
		// A draft in place, the writer's, its folder's sync failed: written,
		// as the editor and the page are told (never where nothing was placed).
		oplog.Logf("the draft of %s, written: %v", slug, err)
		return nil
	}
	return err
}

// keepUnlessJoined: before the save s writes, what its page holds not in
// a version is committed first (keepPending), unless the save joins the
// draft there: it rests on the text read (EditorSave.rests: the editor's
// hash was the page's, merged onto it, a tick, the user's own new page
// holding its text), there is no page yet, or the draft is user's alone.
// So a save whose
// text may not come from the page (a script's, Done without a hash)
// never takes text of another writer, or of none known (a restart, a
// hand edit), into its own draft or version. Writers that can't be read
// stop the write (PendingUnknown), nothing written.
func (pg *Pages) keepUnlessJoined(ph shared.PagesHeld, user access.Asker, s *EditorSave) error {
	if s.rests || s.Current == nil {
		return nil
	}
	if rel, ok := pg.WikiRel(s.Path); ok {
		d, err := pg.DraftHeld(ph, rel)
		if err != nil {
			return shared.PendingUnknown(err)
		}
		if len(d.Writers) == 1 && d.Writers[0] == user.Name {
			return nil
		}
	}
	_, err := pg.KeepPending(ph, s.Path, s.Slug)
	return err
}

// sameTextDraft: writeDraft l of the text path holds, nothing written:
// others first; a draft notes its writer where nobody is noted (forgotten
// by a crash; never another's taken over), Done commits the draft (doneAuthor):
// as Save slug where its author isn't user, who then changed nothing of it.
func (pg *Pages) sameTextDraft(ph shared.PagesHeld, slug, path string, l store.Landing, others func() error) error {
	if err := others(); err != nil {
		return err
	}
	if l.Draft {
		writer, err := pg.PathWriterHeld(ph, path)
		if err != nil {
			return shared.PendingUnknown(err)
		}
		if writer == "" {
			pg.NoteDraft(path, l.User)
		}
		return nil
	}
	author, err := pg.doneAuthor(ph, path, l.User)
	if err != nil {
		return err
	}
	msg := l.Message
	if author != l.User {
		msg = commitwords.PageSaved.Say(slug)
	}
	return pagefiles.NotCommitted(pg.CommitThere(ph, author, msg, path))
}

// doneAuthor: whom Done by user that changed nothing names as the
// version's author: a version's author is always one of its draft's
// writers, so user where they wrote in it, else its last writer (user
// pressed Done on another's text: never named for it), user where none
// is known (a hand edit). Writers that can't be read: PendingUnknown.
func (pg *Pages) doneAuthor(ph shared.PagesHeld, path, user string) (string, error) {
	rel, ok := pg.WikiRel(path)
	if !ok {
		return user, nil
	}
	d, err := pg.DraftHeld(ph, rel)
	if err != nil {
		return "", shared.PendingUnknown(err)
	}
	if len(d.Writers) == 0 || slices.Contains(d.Writers, user) {
		return user, nil
	}
	return d.Writer(), nil
}

// ChangePageOp writes the page's text as change makes it from the text it
// has, in one commit "<action> <slug><suffix>"; what it held uncommitted is
// committed first (keepPending), so the commit holds only this change. A
// refusal from change leaves everything as it was. The write rests on the
// read: a page changed by hand between the two is read again and change
// made once more of what it holds (so change may run twice); changed
// again, it is refused (landPage), nothing written. What change makes
// is written as it is, its other links not pointed into the space: a
// change that isn't the writer's own text (a task list's settings) leaves
// them, so an editor open on the page meets no change it didn't make
// (ChangePagePointsOp points them). Returns the text before and after.
func (pg *Pages) ChangePageOp(ph shared.PagesHeld, user access.Asker, slug, action, suffix string, change func(old string) (string, error)) (old, text string, kept bool, err error) {
	if err := pg.CheckHeld(ph, "ChangePageOp"); err != nil {
		return "", "", false, err
	}
	return pg.changePage(ph, user, slug, action, suffix, nil, change)
}

// ChangePagePointsOp: ChangePageOp of the writer's own text (an
// assistant's write, a note filed), its links pointed into the page's
// space (PointIntoSpace); it says which pages they were pointed at.
func (pg *Pages) ChangePagePointsOp(ph shared.PagesHeld, user access.Asker, slug, action, suffix string, change func(old string) (string, error)) (old, text string, pointed []string, kept bool, err error) {
	if err := pg.CheckHeld(ph, "ChangePagePointsOp"); err != nil {
		return "", "", nil, false, err
	}
	old, text, kept, err = pg.changePage(ph, user, slug, action, suffix, &pointed, change)
	return old, text, pointed, kept, err
}

// changePage: ChangePageOp, the links pointed into the space where pointed
// isn't nil, the pages pointed at put there.
func (pg *Pages) changePage(ph shared.PagesHeld, user access.Asker, slug, action, suffix string, pointed *[]string, change func(old string) (string, error)) (old, text string, kept bool, err error) {
	file, err := pg.WritablePage(user, slug)
	if err != nil {
		return "", "", false, err
	}
	keep := func() error {
		k, err := pg.KeepPending(ph, file, slug)
		kept = kept || k
		return err
	}
	for try := 1; ; try++ {
		var at storage.Stamp
		if old, at, err = pg.PageStore().Read(context.Background(), path.Clean(slug)); err != nil {
			return "", "", kept, err
		}
		if text, err = change(old); err != nil {
			return old, "", kept, err
		}
		if pointed != nil {
			text, *pointed = pg.pointIntoSpace(slug, text)
		}
		page := shared.FileLand{Path: file, Text: &text, At: at}
		_, _, err = pg.LandFiles(ph, user, []shared.FileLand{page}, shared.FileWrites{First: keep}, store.Landing{User: user.Name, Message: action + " " + slug + suffix})
		switch {
		case !pg.ChangedMeanwhile(err):
			return old, text, kept, err
		case try == 2:
			return old, text, kept, pg.changedRefusal([]PageWrite{{Slug: slug}}, []shared.FileLand{page}, doorOf(suffix))
		}
	}
}
