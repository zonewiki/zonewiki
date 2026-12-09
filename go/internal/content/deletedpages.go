// Deleted Pages (Deleted Pages in docs/spec/navigation.md): the pages the
// history holds that aren't on disk, newest deletion first, each with the
// commit that took it away, its title and its last version, and who may
// read one of them (ReadsDeleted).

package content

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// DeletedPage is a page in git history but not on disk.
type DeletedPage struct {
	Slug, Title, Sha, Date string
	parent                 string // the commit before the deletion, which has the page's last text
	// to: the page the commit Sha renamed it to ("" for a delete): a move
	// to another place is a delete in the place it left, a rename inside
	// one place none (movedOut), and hides no older delete of the name.
	to string
}

// movedOut: the page p went away from its place: deleted, or renamed into
// another place, as the history reads the two names (HistoryPlaceOf: a
// page of private/<user>/ that became spaces/~/<user>/ stayed with its
// user); judged as it is asked, so a change of the users counts at once.
func (cn *Content) movedOut(p DeletedPage) bool {
	return p.to == "" || cn.HistoryPlaceOf(p.Slug) != cn.HistoryPlaceOf(p.to)
}

// ListDeletedPages: the deleted pages (not on disk now), newest deletion
// first; a page moved to another place is deleted in the one it left
// (movedOut).
func (cn *Content) ListDeletedPages() []DeletedPage {
	if !cn.Cfg.GitEnabled {
		return nil
	}
	head, _ := cn.Head() // "" too where git couldn't say: none listed
	if head == "" {
		return nil
	}
	cn.deletions.Lock()
	defer cn.deletions.Unlock()
	if cn.deletions.wiki != cn.Cfg.Data {
		cn.deletions.wiki, cn.deletions.head, cn.deletions.pages, cn.deletions.titles = cn.Cfg.Data, "", nil, nil
	}
	if head != cn.deletions.head {
		all, removals, ok := cn.RemovalsSince(cn.deletions.head, head)
		if !ok {
			return nil
		}
		newer := deletedPagesOf(removals)
		if all { // the first look, or a history that was rewritten
			cn.deletions.pages = nil
		}
		// A name deleted in what is new has nothing older to keep; one only
		// renamed there keeps its older events behind the new.
		taken := map[string]bool{}
		for _, p := range newer {
			taken[p.Slug] = taken[p.Slug] || p.to == ""
		}
		cn.deletions.pages = append(newer, slices.DeleteFunc(cn.deletions.pages, func(p DeletedPage) bool { return taken[p.Slug] })...)
		cn.deletions.head = head
	}
	existing := cn.SlugSet()
	var out []DeletedPage
	listed := map[string]bool{}
	for _, p := range cn.deletions.pages {
		// A name's newest event that took a page out of its place: a rename
		// inside it hides nothing older than itself.
		if !existing[p.Slug] && !listed[p.Slug] && cn.movedOut(p) {
			listed[p.Slug] = true
			out = append(out, p)
		}
	}
	cn.addDeletedTitles(out)
	return out
}

// deletedPagesOf: the pages among the files the removals took away (the
// store's RemovalsSince, newest first, renames found as git finds them),
// each slug's renames down to its latest deletion and that deletion, with
// the commit before each (DeletedPage.parent: its tree has the last text)
// and, for a rename, the name it went to (DeletedPage.to): whether a
// rename left the page's place is asked as the list is (movedOut), which
// lists a slug's newest event that did. The same walk of the history as
// deletions alone took: git finds the renames to tell them from deletions
// either way.
func deletedPagesOf(removals []store.Removal) []DeletedPage {
	deleted := map[string]bool{}
	var out []DeletedPage
	for _, rm := range removals {
		if !strings.HasSuffix(rm.Path, ".md") || strings.HasPrefix(rm.Path, ".") {
			continue
		}
		slug := strings.TrimSuffix(rm.Path, ".md")
		if deleted[slug] || !deletedPageName(slug) {
			continue
		}
		deleted[slug] = rm.To == ""
		out = append(out, DeletedPage{Slug: slug, Sha: rm.Sha, Date: rm.Date, parent: rm.Parent, to: strings.TrimSuffix(rm.To, ".md")})
	}
	return out
}

// deletedPageName: slug, a deleted file's path without .md, names a page
// as the wiki's walk finds pages (WalkPages): every part of it a page's,
// no folder of it hidden or beginning with "_" (an upload's folder, a
// task's files' at the top and in every space), a user's mark only where
// it may be. Anything else git holds as .md is no page Deleted Pages lists
// or brings back.
func deletedPageName(slug string) bool {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		if !pagefiles.PagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return false
		}
	}
	return place.UserMarkPlaced(slug)
}

// addDeletedTitles gives each page its title as its last version has it
// (DeletedTitle), those not known yet asked of git in one call (kept for
// the next look unless that call failed: asked again then); under
// deletions' lock.
func (cn *Content) addDeletedTitles(pages []DeletedPage) {
	if cn.deletions.titles == nil {
		cn.deletions.titles = map[string]string{}
	}
	var ask []store.Removal
	for _, p := range pages {
		// A name with a line break can't be asked in a batch (a line a name).
		if _, ok := cn.deletions.titles[p.parent+":"+p.Slug]; !ok && !strings.ContainsAny(p.Slug, "\n\r") {
			ask = append(ask, store.Removal{Parent: p.parent, Path: p.Slug + ".md"})
		}
	}
	titles := cn.deletions.titles
	if len(ask) > 0 {
		texts, ok := cn.RemovedTexts(ask)
		if !ok {
			titles = maps.Clone(titles)
		}
		for i, rm := range ask {
			slug := strings.TrimSuffix(rm.Path, ".md")
			if titles[rm.Parent+":"+slug] = ""; texts[i] != "" {
				titles[rm.Parent+":"+slug] = mdtext.PageTitle(texts[i], slug)
			}
		}
	}
	for i := range pages {
		if t := titles[pages[i].parent+":"+pages[i].Slug]; t != "" {
			pages[i].Title = t
		} else {
			pages[i].Title = mdtext.SlugDisplayName(pages[i].Slug)
		}
	}
}

// LastDeletion: what Deleted Pages lists for the page slug: the newest
// commit that took a page of that name out of its place (sha: deleted it,
// or moved it to another place; a rename inside one is passed by,
// movedOut), the commit before it (which has its last text) and the day;
// ok false when git has none, for a name of no page (deletedPageName),
// and for user where the history doesn't give them that last text
// (CanSeeInHistoryAt), as for a name that never had a page. A log of the
// one file sees every rename away as a deletion: each is asked what it
// renamed the file to, newest first, until one left the place.
func (cn *Content) LastDeletion(user access.Asker, slug string) (sha, parent, date string, ok bool) {
	rel := slug + ".md"
	if !cn.Cfg.GitEnabled || strings.ContainsAny(rel, "\n\r") || !deletedPageName(slug) || !cn.CanSeeInHistory(user, rel) {
		return "", "", "", false
	}
	rm, found := cn.LastRemoval(rel, func(rm store.Removal) bool {
		return cn.movedOut(DeletedPage{Slug: slug, to: strings.TrimSuffix(rm.To, ".md")})
	})
	if !found {
		return "", "", "", false
	}
	return rm.Sha, rm.Parent, rm.Date, cn.CanSeeInHistoryAt(user, rel, rm.Parent)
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
// false when sha took no page of that name out of its place, or for a
// version user may not read.
func (cn *Content) DeletedVersion(user access.Asker, slug, sha string) (version, text string, ok bool) {
	rel := slug + ".md"
	if !cn.Cfg.GitEnabled || !history.ShaRE.MatchString(sha) || strings.ContainsAny(rel, "\n\r") || !deletedPageName(slug) || !cn.CanSeeInHistory(user, rel) {
		return "", "", false
	}
	to, version, ok := cn.Removed(sha, rel)
	if !ok || !cn.movedOut(DeletedPage{Slug: slug, to: strings.TrimSuffix(to, ".md")}) || !cn.CanSeeInHistoryAt(user, rel, version) {
		return "", "", false
	}
	text, ok = cn.GitShow(version, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return version, text, ok
}

// DeletedTitle: a deleted page's title as its last version (at parent)
// has it, read only where the history gives user that version
// (CanSeeInHistoryAt); its name's otherwise.
func (cn *Content) DeletedTitle(user access.Asker, parent, slug string) string {
	if cn.CanSeeInHistoryAt(user, slug+".md", parent) {
		if text, ok := cn.GitShow(parent, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))); ok {
			return mdtext.PageTitle(text, slug)
		}
	}
	return mdtext.SlugDisplayName(slug)
}

// DeletedPageShown: a deleted page as Deleted Pages shows it to its user,
// Past when only its past is the user's (SeesPast), which offers no
// Restore; NoRestore why Restore would be refused where they read the
// page's place but don't write there (NoRestoreWhy: an ended space).
type DeletedPageShown struct {
	DeletedPage
	Past      bool
	NoRestore string
}

// DeletedPagesFor: the deleted pages (ListDeletedPages) Deleted Pages
// shows rq's user, newest deletion first: those they read as they were
// last (ReadsDeleted) and that sharing mode shows (SeesPast). Every door
// that lists them asks this.
func (cn *Content) DeletedPagesFor(rq *Req) []DeletedPageShown {
	// Sharing mode: a deleted page's tags are gone with it; its folder still
	// counts. One whose past alone is the user's (SeesPast: a page deleted
	// in private/ or groups/, before spaces/) can't come back there.
	var pages []DeletedPageShown
	for _, p := range cn.ListDeletedPages() {
		if shown, past := cn.SeesPast(rq, p.Slug); shown && cn.ReadsDeleted(rq.User, p) {
			pages = append(pages, DeletedPageShown{DeletedPage: p, Past: past, NoRestore: cn.NoRestoreWhy(rq.User, p.Slug)})
		}
	}
	return pages
}

// NoRestoreWhy: why a page at slug, deleted or of an older version, can't
// come back for user, who reads its past there: they don't write in its
// place (Writes), as WriteRefused says (an ended space is restored first,
// who reads a space alone asks its owners); "" where Restore is theirs to
// try (its own refusals say the rest).
func (cn *Content) NoRestoreWhy(user access.Asker, slug string) string {
	if p := cn.PlaceOf(slug); !cn.Writes(p, user) {
		return cn.WriteRefused(user, p).String()
	}
	return ""
}

// ReadsDeleted: user may read the page p of Deleted Pages in the history
// as it was last (CanSeeInHistoryAt of its last version, whose title the
// list shows): the list shows no other.
func (cn *Content) ReadsDeleted(user access.Asker, p DeletedPage) bool {
	return cn.CanSeeInHistoryAt(user, p.Slug+".md", p.parent)
}
