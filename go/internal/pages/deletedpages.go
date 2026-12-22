// Deleted Pages (Deleted Pages in docs/spec/navigation.md): the pages the
// history holds that aren't on disk, newest deletion first, each with the
// commit that took it away, its title and its last version, and who may
// read one of them (readsDeleted).

package pages

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// DeletedPage is a page in git history but not on disk.
type DeletedPage struct {
	Slug, Title, Sha, Date string
	parent                 storage.Version // the commit before the deletion (of the store the name lies in), which has the page's last text
	at                     time.Time       // when the deletion was made, which orders the stores' lists
	// to: the page the commit Sha renamed it to ("" for a delete): a move
	// to another place is a delete in the place it left, a rename inside
	// one place none (movedOut), and hides no older delete of the name.
	to string
}

// movedOut: the page p went away from its place: deleted, or renamed into
// another place, as the history reads the two names (HistoryPlaceOf: a
// page of private/<user>/ moved to spaces/~/<user>/ left the main space);
// judged as it is asked, so a change of the users counts at once.
func (pg *Pages) movedOut(p DeletedPage) bool {
	return p.to == "" || pg.HistoryPlaceOf(p.Slug) != pg.HistoryPlaceOf(p.to)
}

// ListDeletedPages: the deleted pages (none of there now) of the parts of
// the wiki folders (PastFolders of who they are for; no other part's
// history is asked), newest deletion first, the removals of each part
// merged by their time (each part's own order kept); a page moved to
// another place is deleted in the one it left (movedOut). Each part's list
// is read on from its history's own head (readDeletions). The error where
// one of the parts' history couldn't say, never "none" (what was read of
// it before is kept: the next look reads on from it).
func (pg *Pages) ListDeletedPages(folders []string, there []pagefiles.PageStat) ([]DeletedPage, error) {
	if !pg.Cfg.Caps.History {
		return nil, nil
	}
	ctx := context.Background()
	pg.deletions.Lock()
	defer pg.deletions.Unlock()
	if pg.deletions.wiki != pg.Cfg.Data || pg.deletions.stores == nil {
		pg.deletions.wiki, pg.deletions.stores, pg.deletions.titles = pg.Cfg.Data, map[string]*storeDeletions{}, map[string]string{}
	}
	pg.pruneDeletions()
	var lists [][]DeletedPage
	for _, folder := range folders {
		pages, err := pg.partDeletions(ctx, folder)
		if err != nil {
			return nil, err
		}
		lists = append(lists, pages)
	}
	existing := map[string]bool{}
	for _, p := range there {
		existing[p.Slug] = true
	}
	var out []DeletedPage
	listed := map[string]bool{}
	for _, p := range mergeDeletions(lists) {
		// A name's newest event that took a page out of its place: a rename
		// inside it hides nothing older than itself.
		if !existing[p.Slug] && !listed[p.Slug] && pg.movedOut(p) {
			listed[p.Slug] = true
			out = append(out, p)
		}
	}
	pg.addDeletedTitles(ctx, out)
	return out, nil
}

// pruneDeletions: what is kept of a part that is none of the wiki's any
// more dropped, judged by every part there is (EveryPart), never by those
// one asker sees, and nothing dropped where they can't be told; under
// deletions' lock.
func (pg *Pages) pruneDeletions() {
	parts, err := pg.EveryPart()
	if err != nil {
		return
	}
	maps.DeleteFunc(pg.deletions.stores, func(folder string, _ *storeDeletions) bool {
		return folder != "" && !slices.ContainsFunc(parts, func(part string) bool { return part == folder || strings.HasPrefix(part, folder+"/") })
	})
}

// storeDeletions: what Deleted Pages keeps of one part of the wiki: the
// deleted pages it holds, newest first, as of its history's head.
type storeDeletions struct {
	head  string
	pages []DeletedPage
}

// partHistory: the history the part folder of the wiki is kept in, and
// what of it is the part's ("": the whole wiki, kept in one), as a file in
// it is: /home/page, which one of ~/<user> is too.
func (pg *Pages) partHistory(folder string) (h storage.History, in storage.Scope, err error) {
	if folder == "" {
		h, err = pg.HistoryIn("")
		return h, storage.Whole(), err
	}
	_, h, err = pg.HistoryOfRel(folder + "/home/page")
	return h, storage.Under(folder), err
}

// deletionTries: how often a part's removals are read before a commit
// landing during each read is an error (partDeletions).
const deletionTries = 3

// partDeletions: the deleted pages of the part folder, read on from the
// head its list was read up to where its history moved (readDeletions);
// none where that has no version yet. A commit that lands while they are
// read has them read again, deletionTries in all. The error where the
// history couldn't say, or was overtaken each time: what was read of it
// is kept as it was then, so the next look reads on from there. Under
// deletions' lock.
func (pg *Pages) partDeletions(ctx context.Context, folder string) ([]DeletedPage, error) {
	h, in, err := pg.partHistory(folder)
	if err != nil {
		return nil, err
	}
	sd := pg.deletions.stores[folder]
	if sd == nil {
		sd = &storeDeletions{}
	}
	for try := 1; ; try++ {
		head, err := h.Head(ctx)
		if err != nil || head == "" {
			return nil, err
		}
		if string(head) != sd.head {
			err = pg.readDeletions(ctx, h, in, head, sd)
		}
		if err == nil {
			pg.deletions.stores[folder] = sd
			return sd.pages, nil
		}
		if try == deletionTries || !errors.Is(err, errDeletionsMoved) {
			return nil, err
		}
	}
}

// mergeDeletions: the stores' lists (each newest first) as one, newest
// first by the removal's time, each list's own order kept; a tie goes to
// the list first given.
func mergeDeletions(lists [][]DeletedPage) []DeletedPage {
	var out []DeletedPage
	for {
		next := -1
		for i, l := range lists {
			if len(l) > 0 && (next < 0 || l[0].at.After(lists[next][0].at)) {
				next = i
			}
		}
		if next < 0 {
			return out
		}
		out = append(out, lists[next][0])
		lists[next] = lists[next][1:]
	}
}

// readDeletions: the removals of the part in of the history h since the
// commit its list sd was read up to (all of them on the first look, or
// where the history was rewritten: that commit is no longer in head's
// line) put in front of what sd keeps, with the titles their last texts
// give, read in the same walk; under deletions' lock. The error where the
// history couldn't give them, or a commit landed in it meanwhile
// (errDeletionsMoved: head is no longer its newest): nothing of sd
// changed then.
func (pg *Pages) readDeletions(ctx context.Context, h storage.History, in storage.Scope, head storage.Version, sd *storeDeletions) error {
	all, removals, err := deletedRemovals(ctx, pg.Layout(), h, in, sd.head)
	if err != nil {
		return err
	}
	if now, err := h.Head(ctx); err != nil {
		return err
	} else if now != head {
		return errDeletionsMoved
	}
	newer := deletedPagesOf(pg.Layout(), removals, pg.FmtDate, pg.deletions.titles)
	kept := sd.pages
	if all { // the first look, or a history that was rewritten
		kept = nil
	}
	// A name deleted in what is new has nothing older to keep; one only
	// renamed there keeps its older events behind the new.
	taken := map[string]bool{}
	for _, p := range newer {
		taken[p.Slug] = taken[p.Slug] || p.to == ""
	}
	sd.pages = append(newer, slices.DeleteFunc(slices.Clone(kept), func(p DeletedPage) bool { return taken[p.Slug] })...)
	sd.head = string(head)
	return nil
}

// errDeletionsMoved: readDeletions' error where a commit landed meanwhile.
var errDeletionsMoved = errors.New("a change was committed while the deleted pages were read")

// deletedRemovals: the removals and moves away of the part in after
// known (all with known "", and where known is no longer in the newest
// commit's line: all true then), newest first, the pages' with their last
// texts (deletedTexts). Only a failed walk is an error.
func deletedRemovals(ctx context.Context, l place.StoreLayout, h storage.History, in storage.Scope, known string) (all bool, rs []storage.Removal, err error) {
	walk := func(after string) error {
		rs = nil
		return h.Deleted(ctx, storage.DeletedAsk{In: in, After: storage.Version(after)}, func(rm storage.Removal) bool {
			rm.TextErr = errDeletedTextUnread
			rs = append(rs, rm)
			return true
		})
	}
	after := known
	if err = walk(after); errors.Is(err, storage.ErrNoVersion) && after != "" {
		after = ""
		err = walk(after)
	}
	if err != nil {
		return false, nil, err
	}
	deletedTexts(ctx, l, h, after, rs)
	return after == "", rs, nil
}

// deletedTexts: the last texts of the pages among rs (the removals after
// after), read in one walk of the removals in the folders they lay directly
// in, so an upload's (below a page's folder, in _assets) is never read:
// a page's text is small, the uploads taken away may be gigabytes. Where
// that walk fails, each keeps ErrDeletedTextUnread (its title is then
// asked one by one, addDeletedTitles).
func deletedTexts(ctx context.Context, l place.StoreLayout, h storage.History, after string, rs []storage.Removal) {
	var dirs []string
	for _, rm := range rs {
		if slug, md := strings.CutSuffix(rm.Rel, ".md"); md && deletedPageName(l, slug) {
			dirs = append(dirs, deletedFolderOf(rm.Rel))
		}
	}
	if len(dirs) == 0 {
		return
	}
	slices.Sort(dirs)
	texts := map[string]storage.Removal{}
	err := h.Deleted(ctx, storage.DeletedAsk{In: storage.In(slices.Compact(dirs)...), After: storage.Version(after), Texts: true}, func(rm storage.Removal) bool {
		texts[string(rm.Version)+":"+rm.Rel] = rm
		return true
	})
	if err != nil {
		return
	}
	for i, rm := range rs {
		if got, ok := texts[string(rm.Version)+":"+rm.Rel]; ok {
			rs[i].Text, rs[i].TextErr = got.Text, got.TextErr
		}
	}
}

// deletedFolderOf: the folder rel lies directly in, "" for the top (a
// folder's own name kept whole, a trailing "." too).
func deletedFolderOf(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

// errDeletedTextUnread: a removal's text not read (deletedTexts: not a
// page's, or its walk failed).
var errDeletedTextUnread = errors.New("the last text was not read")

// deletedPagesOf: the pages among the files the removals took away
// (newest first, renames found as git finds them), each slug's renames
// down to its latest deletion and that deletion, with the commit before
// each (DeletedPage.parent: its tree has the last text), its day (day)
// and, for a rename, the name it went to (DeletedPage.to): whether a
// rename left the page's place is asked as the list is (movedOut), which
// lists a slug's newest event that did. Each page's title, as its last
// text read with the removal gives it, goes into titles (by parent and
// slug; "" for none): not where that text couldn't be read.
func deletedPagesOf(l place.StoreLayout, removals []storage.Removal, day func(time.Time) string, titles map[string]string) []DeletedPage {
	deleted := map[string]bool{}
	var out []DeletedPage
	for _, rm := range removals {
		if !strings.HasSuffix(rm.Rel, ".md") || strings.HasPrefix(rm.Rel, ".") {
			continue
		}
		slug := strings.TrimSuffix(rm.Rel, ".md")
		if deleted[slug] || !deletedPageName(l, slug) {
			continue
		}
		deleted[slug] = rm.To == ""
		p := DeletedPage{Slug: slug, Sha: string(rm.Version), Date: day(rm.At), at: rm.At, parent: rm.Parent, to: strings.TrimSuffix(rm.To, ".md")}
		if title, ok := deletedTitleOf(rm.Text, rm.TextErr, slug); ok {
			titles[string(p.parent)+":"+slug] = title
		}
		out = append(out, p)
	}
	return out
}

// deletedTitleOf: the title a deleted page's last text gives it ("" for
// none: an empty text, or none in its last version); false where that
// text couldn't be read (err other than storage.ErrNotExist), never kept.
func deletedTitleOf(text string, err error, slug string) (string, bool) {
	switch {
	case errors.Is(err, storage.ErrNotExist) || err == nil && text == "":
		return "", true
	case err != nil:
		return "", false
	}
	return mdtext.PageTitle(text, slug), true
}

// deletedPageName: slug, a deleted file's path without .md, names a page
// as the wiki's walk finds pages (WalkPages): every part of it a page's,
// no folder of it hidden or beginning with "_" (an upload's folder, a
// task's files' at the top and in every space), a user's mark only where
// it may be. Anything else git holds as .md is no page Deleted Pages lists
// or brings back.
func deletedPageName(l place.StoreLayout, slug string) bool {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		if !pagefiles.PagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return false
		}
	}
	return l.UserMarkPlaced(slug)
}

// addDeletedTitles gives each page its title as its last version has it,
// those the walk didn't give (its texts couldn't be read) read one by one
// of the store the page's name lies in and kept for the next look unless
// that read failed too: the slug's name then, asked again next time;
// under deletions' lock.
func (pg *Pages) addDeletedTitles(ctx context.Context, pages []DeletedPage) {
	for i, p := range pages {
		key := string(p.parent) + ":" + p.Slug
		title, ok := pg.deletions.titles[key]
		if !ok {
			text, err := pg.deletedTextAt(ctx, p)
			if title, ok = deletedTitleOf(text, err, p.Slug); ok {
				pg.deletions.titles[key] = title
			}
		}
		if pages[i].Title = title; title == "" {
			pages[i].Title = mdtext.SlugDisplayName(p.Slug)
		}
	}
}

// deletedHistory: the history of the store rel lies in, as Deleted
// Pages reads it; false without git, for a rel of no store, and where
// that store can't be opened.
func (pg *Pages) deletedHistory(rel string) (storage.History, bool) {
	if !pg.Cfg.Caps.History {
		return nil, false
	}
	_, h, err := pg.HistoryOfRel(rel)
	return h, err == nil
}

// deletedTextAt: p's last text, of its parent in the store its name
// lies in.
func (pg *Pages) deletedTextAt(ctx context.Context, p DeletedPage) (string, error) {
	_, h, err := pg.HistoryOfRel(p.Slug + ".md")
	if err != nil {
		return "", err
	}
	return h.TextAt(ctx, p.parent, p.Slug+".md")
}

// LastDeletion: what Deleted Pages lists for the page slug: the newest
// commit that took a page of that name out of its place (sha: deleted it,
// or moved it to another place; a rename inside one is passed by,
// movedOut), the commit before it (which has its last text) and the day;
// ok false when git has none, for a name of no page (deletedPageName),
// where the history couldn't say (also where one of the removals' moves
// couldn't be read: then no older one answers in its place), and for user
// where the history doesn't give them that last text (CanSeeInHistoryAt),
// as for a name that never had a page. A log of the one file sees every
// rename away as a deletion: each is asked what it renamed the file to,
// newest first, until one left the place.
func (pg *Pages) LastDeletion(user access.Asker, slug string) (sha, parent, date string, ok bool) {
	rel := slug + ".md"
	if !pg.Cfg.Caps.History || strings.ContainsAny(rel, "\n\r") || !deletedPageName(pg.Layout(), slug) || !pg.CanSeeInHistory(user, rel) {
		return "", "", "", false
	}
	_, h, err := pg.HistoryOfRel(rel)
	if err != nil {
		return "", "", "", false
	}
	var found storage.Removal
	err = h.Deleted(context.Background(), storage.DeletedAsk{Rel: rel}, func(rm storage.Removal) bool {
		found, ok = rm, pg.movedOut(DeletedPage{Slug: slug, to: strings.TrimSuffix(rm.To, ".md")})
		return !ok
	})
	if err != nil || !ok {
		return "", "", "", false
	}
	return string(found.Version), string(found.Parent), pg.FmtDate(found.At), pg.CanSeeInHistoryAt(user, rel, string(found.Parent))
}

// DeletedVersion: the page slug that the commit sha took out of its
// place (deleted it, or moved it to another place: movedOut, as Deleted
// Pages has it), as it was last: its last version before sha (the newest
// commit before sha that changed its file) and that version's text. The
// file at that name, read at the name, so a version of that place alone;
// whatever the page's history (PageLog) follows to under another name.
// Only a version user may read in the history (CanSeeInHistoryAt), as
// PageLog gives none other, asked of the path before git is: who writes
// the name now may still not read every version git holds there. ok
// false when sha took no page of that name out of its place, for a
// version user may not read, and where the history couldn't say.
func (pg *Pages) DeletedVersion(user access.Asker, slug, sha string) (version storage.Version, text string, ok bool) {
	rel := slug + ".md"
	h, has := pg.deletedHistory(rel)
	if strings.ContainsAny(rel, "\n\r") || !deletedPageName(pg.Layout(), slug) {
		return "", "", false
	}
	at, isVersion := pg.PageVersion(slug, sha)
	v, ours := storage.ParseVersionAt(at) // a bare id: one of the store slug is kept in
	if !has || !isVersion || !ours || v.Store != "" || !pg.CanSeeInHistory(user, rel) {
		return "", "", false
	}
	ctx := context.Background()
	to, version, ok := removedBy(ctx, h, v.ID, rel)
	if !ok || !pg.movedOut(DeletedPage{Slug: slug, to: strings.TrimSuffix(to, ".md")}) || !pg.CanSeeInHistoryAt(user, rel, string(version)) {
		return "", "", false
	}
	text, err := h.TextAt(ctx, version, rel)
	return version, text, err == nil
}

// removedBy: whether the commit sha took the file rel away (its first
// parent has it, sha hasn't), where to (to, its new path; "" for a
// deletion), and rel's last version before sha (the newest commit in its
// first parent's line that changed rel). ok false otherwise, and where the
// history couldn't say whether sha has rel (a failed read is no "absent"),
// where it went or which version was its last.
func removedBy(ctx context.Context, h storage.History, sha storage.Version, rel string) (to string, version storage.Version, ok bool) {
	c, err := h.Change(ctx, sha)
	if err != nil || len(c.Parents) == 0 {
		return "", "", false
	}
	if _, err := h.TextAt(ctx, c.ID, rel); !errors.Is(err, storage.ErrNotExist) {
		return "", "", false // sha has it, or couldn't say
	}
	if _, err := h.TextAt(ctx, c.Parents[0], rel); err != nil {
		return "", "", false
	}
	for _, f := range c.Files {
		if f.How == storage.Moved && f.From == rel {
			to = f.Rel
		}
	}
	err = h.Log(ctx, storage.LogAsk{Rel: rel, Upto: c.Parents[0], Max: 1}, func(v storage.Change) bool {
		version = v.ID
		return false
	})
	return to, version, err == nil && version != ""
}

// DeletedTitle: a deleted page's title as its last version (at parent)
// has it, read only where the history gives user that version
// (CanSeeInHistoryAt); its name's otherwise, and where it couldn't be read.
func (pg *Pages) DeletedTitle(user access.Asker, parent, slug string) string {
	if h, ok := pg.deletedHistory(slug + ".md"); ok && pg.CanSeeInHistoryAt(user, slug+".md", parent) {
		if text, err := h.TextAt(context.Background(), storage.Version(parent), slug+".md"); err == nil {
			return mdtext.PageTitle(text, slug)
		}
	}
	return mdtext.SlugDisplayName(slug)
}

// DeletedPageShown: a deleted page as Deleted Pages shows it to its user,
// NoRestore why Restore would be refused where they read the
// page's place but don't write there (NoRestoreWhy: an ended space).
type DeletedPageShown struct {
	DeletedPage
	NoRestore string
}

// DeletedPagesFor: the deleted pages (ListDeletedPages) Deleted Pages
// shows rq's user, newest deletion first: those they read as they were
// last (readsDeleted) and that sharing mode shows (SeesPast), of the parts
// whose past they may see (PastFolders). Every door that lists them asks
// this. The error where a place they see can't be listed (ShownStats), as
// a page there would read as deleted, and where the history of one of
// those parts can't say; any other part stops nothing.
func (pg *Pages) DeletedPagesFor(rq *shared.Req) ([]DeletedPageShown, error) {
	there, whole, err := rq.ShownStats(pg.Shared)
	if err != nil {
		return nil, err
	}
	folders, err := pg.PastFolders(rq.User)
	if err != nil {
		return nil, err
	}
	deleted, err := pg.ListDeletedPages(folders, there)
	if err != nil {
		return nil, err
	}
	// Sharing mode: a deleted page's tags are gone with it; its folder still
	// counts.
	var pages []DeletedPageShown
	for _, p := range deleted {
		if !pg.SeesPast(rq, p.Slug) || !pg.readsDeleted(rq.User, p) {
			continue
		}
		if !whole {
			if live, err := pg.liveUnlisted(rq, p.Slug); err != nil {
				return nil, err
			} else if live {
				continue
			}
		}
		pages = append(pages, DeletedPageShown{DeletedPage: p, NoRestore: pg.NoRestoreWhy(rq.User, p.Slug)})
	}
	return pages, nil
}

// liveUnlisted: the page slug, whose past rq's user reads, is there now
// though the pages of the places they see lack it (ShownStats, not whole):
// one in a folder that is no place of theirs now (a private space without
// a file), which was not listed and is looked at by itself.
func (pg *Pages) liveUnlisted(rq *shared.Req, slug string) (bool, error) {
	if pg.Sees(pg.PlaceOf(slug), rq.User) {
		return false, nil // listed, and not among them
	}
	_, err := pg.PageStore().Stat(rq.Context(), slug)
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// NoRestoreWhy: why a page at slug, deleted or of an older version, can't
// come back for user, who reads its past there: they don't write in its
// place (Writes), as WriteRefused says (an ended space is restored first,
// who reads a space alone asks its owners); "" where Restore is theirs to
// try (its own refusals say the rest).
func (pg *Pages) NoRestoreWhy(user access.Asker, slug string) string {
	if p := pg.PlaceOf(slug); !pg.Writes(p, user) {
		return pg.WriteRefused(user, p).String()
	}
	return ""
}

// readsDeleted: user may read the page p of Deleted Pages in the history
// as it was last (CanSeeInHistoryAt of its last version, whose title the
// list shows): the list shows no other.
func (pg *Pages) readsDeleted(user access.Asker, p DeletedPage) bool {
	return pg.CanSeeInHistoryAt(user, p.Slug+".md", string(p.parent))
}
