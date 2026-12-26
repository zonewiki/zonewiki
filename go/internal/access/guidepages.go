// Which pages are guides, and who may change one (GuideRefused): the wiki's
// guide, a folder's AGENTS.md or CLAUDE.md, and the pages those pull in
// (GuidePage), with the one reading of what the spaces' guides pull in
// (SpaceGuidesReading). How a guide's text is read and its "@other.md"
// lines followed is guides.go's; that a page's write asks here is
// access.go's (CanWrite).

package access

import (
	"cmp"
	"context"
	"path"
	"path/filepath"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// GuideRefused: slug is a guide (guidePage) that user doesn't
// write (writesGuide): the wiki's guide is an admin's, a space's
// guide its owners', a personal space's its user's. A guide is what an
// assistant is told to follow (mcpguides.go: the wiki's guide in its
// instructions, a folder's before a write there), so whoever writes it
// steers every assistant that reads it: a member, or an assistant that
// read a prompt injection, could have them copy what they read into the
// open.
//
// Where a guide couldn't be read (a reading that failed), a page it may
// pull in is taken for one, so a write of it is refused to who doesn't
// write that guide (writesUnread), while who reads it stays as read
// (fewer pulls: fewer readers).
func (ac *Access) GuideRefused(user Asker, slug string) bool {
	return !ac.UnderBoth(user, func(u Asker) bool {
		p := ac.PlaceOf(slug)
		return (!ac.GuidePage(slug) || ac.writesGuide(p, u)) && ac.writesUnread(slug, p, u)
	})
}

// writesUnread: user may write slug (in its place p) as far as the guide
// readings that failed go: where the wiki's guide couldn't be read, a page
// of the main space's folder only who writes the wiki's guide; where the
// spaces' guides couldn't be listed, or a page one of p's guides pulls
// in couldn't be read, a page of p, where its guide steers someone
// (othersFollow), only who writes p's guides. One place's guide that
// can't be read leaves the others' pages as they are.
func (ac *Access) writesUnread(slug string, p place.Place, user Asker) bool {
	file := slug + ".md" // as spelled: no rel is cleaned
	wikiFailed := ac.WikiGuideReading().unreadAny()
	spacesFailed := ac.SpaceGuidesReading().unread(p)
	switch {
	case wikiFailed && mayBeMains(file, p) && !ac.writesGuide(ac.PlaceOf(place.MainFolder()+"/"+GuideSlug), user):
		return false
	case spacesFailed && othersFollow(p) && !ac.writesGuide(p, user):
		return false
	}
	return true
}

// GuidePage: slug is a guide: the wiki's (wiki-guide), a folder's
// (AGENTS.md, CLAUDE.md), or a page one of those pulls in with a line
// "@other.md" (guideText), there or not yet: what the wiki's guide pulls
// in by its place (PlaceOf: WikiGuidePulls, the one reading of it), what a
// space's guide pulls in by the spaces' reading (SpaceGuidesReading).
func (ac *Access) GuidePage(slug string) bool {
	clean := path.Clean(slug)
	// In any case: where file names don't tell case apart, Wiki-Guide is wiki-guide.
	if strings.EqualFold(clean, GuideSlug) || GuideFiles[strings.ToLower(path.Base(clean))+".md"] || ac.PlaceOf(slug).WikiGuide() {
		return true
	}
	// By the page's key, on a store that keeps no file as on git: the
	// pulls are read through the store, so they are there on both.
	p := ac.PagePathKey(slug)
	return p != "" && ac.SpaceGuidesReading().Counts(p)
}

// othersFollow: a guide kept at p steers an assistant: the wiki's guide's,
// a space's (the main one, a made one, a personal one): what it pulls in
// is written by who writes the guide (GuideRefused). One no one sees
// steers no one.
func othersFollow(p place.Place) bool {
	return p.WikiGuide() || p.Shared() || p.ForMembers() || p.Personal()
}

// SpaceGuidesReading: how the spaces' guides are read (GuideReading): what
// they pull in (a folder's AGENTS.md or CLAUDE.md but those at the top,
// which are the wiki's guide's: WikiGuideReading), pages of the guide's own
// place, as the check counts them; kept a second (spacePulls). What the
// listing of the guides left out, and why, is said in the log when it
// changes or ends, not at each reading.
// Open to the doors: an assistant is given of the spaces' guides what this
// counts, no more.
//
//zone:door
func (ac *Access) SpaceGuidesReading() GuideReading {
	return ac.spacePulls.get(func(last GuideReading) GuideReading {
		r := ac.spaceGuidesReading()
		if r.missed != last.missed {
			oplog.Logf("%s", cmp.Or(r.missed, "the guides can all be listed again"))
		}
		return r
	})
}

// spaceGuidesReading: SpaceGuidesReading read now. Read nearest first
// (PullsNearestFirst), from every space's guides at once: a guide pulls in
// only pages of its own place, so what one space's guides pull in is
// theirs alone. Where the wiki can't be listed as a whole, each part is by
// itself (EveryPart): one that fails leaves its own places unread, no
// other's. Every place is where the parts can't be told.
func (ac *Access) spaceGuidesReading() GuideReading {
	root, r := ac.WikiRoot(), guideReader{ac: ac, placeOf: ac.PlaceOf}
	textOf := func(file string) (string, bool) { return r.text(root, file) }
	// A space's guide: a folder's AGENTS.md or CLAUDE.md but those at the
	// top (not one straight in spaces/ itself either: no one's), where an
	// assistant follows one (othersFollow): one no one sees (a folder in
	// spaces/ of no user or space) steers no one.
	var starts []string
	guide := func(slug string) bool {
		return GuideFiles[strings.ToLower(path.Base(slug))+".md"] && strings.Contains(slug, "/") && !guideAtTop(slug) &&
			othersFollow(ac.PlaceOf(slug))
	}
	list := func(in storage.Scope) error {
		return ac.wikiPages().Names(context.Background(), in, func(slug string) bool {
			if guide(slug) {
				starts = append(starts, filepath.Join(root, filepath.FromSlash(slug)+".md")) // one met again by its part is the same start
			}
			return true
		})
	}
	r.keepListing(list, guide)
	// A guide pulls in only pages of its own place.
	pulls := func(from, target string) bool { return ac.samePlace(root, from, target) }
	start := map[string]bool{}
	for _, s := range starts {
		start[s] = true
	}
	return r.reading(start, PullsNearestFirst(root, starts, textOf, pulls), pulls)
}

// samePlace: the files a and b (absolute, resolved) are in the wiki
// (root, resolved) and in one place (PlaceOf of their paths from it):
// what a guide at a may pull in from b.
func (ac *Access) samePlace(root, a, b string) bool {
	ra, okA := pagefiles.RelInside(root, a)
	rb, okB := pagefiles.RelInside(root, b)
	return okA && okB && ac.PlaceOf(filepath.ToSlash(ra)) == ac.PlaceOf(filepath.ToSlash(rb))
}
