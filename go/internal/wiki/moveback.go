// Bringing a move back whole (docs/spec/rendering.md, A move brought back
// whole): the pages one commit moved out of their place (a folder's move,
// Make this a space…), back at their old names there, each as it was
// last, in one commit; what moved stays where it went. Each page is read
// as Deleted Pages' Restore reads one (DeletedVersion), and only by who
// writes its place now.

package wiki

import (
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
)

// MoveBack: what bringing a move back did: the move's commit, the pages
// it restored, those that were back already as they were, and how many
// had text kept first.
type MoveBack struct {
	Sha      string
	Restored []string
	Back     []string
	Kept     int
}

// moveBackPlan: what bringing back the move sha would write (pages, new
// at their old names), what is back already (back), and what stands in
// the way (taken: a page of other text at its old name).
type moveBackPlan struct {
	sha                string
	pages              []pageWrite
	back, taken, slugs []string
}

// planMoveBack: the pages the commit version moved out of their place
// (renamed to another place, as git finds renames in it against its
// first parent: movedOut) under from (a folder, with or without its "/",
// or a page; "" for all of them), of those user may bring back: the
// place they left is user's to write now (CanWrite) and the version the
// commit took away theirs to read (DeletedVersion, Deleted Pages' rule,
// asked of each page). Refused as a commit that moved nothing out, alike,
// when none is left; with the pages that stand in the way when a page of
// other text is at an old name (a page's restore brings nothing back over
// a page, RestoreDeletedOp); as unchanged when every one is back as it
// was.
func (wk *Wiki) planMoveBack(user Asker, version, from string) (moveBackPlan, error) {
	short := mdtext.RunePrefix(strings.TrimSpace(version), 12)
	if !wk.Cfg.GitEnabled {
		return moveBackPlan{}, RefuseAs(RefusedNotFound, msgPageNoHistory)
	}
	none := RefuseAs(RefusedNotFound, msgNoMoveToBringBack, short)
	sha, _, ok := wk.CommitOf(strings.ToLower(strings.TrimSpace(version)))
	if !ok {
		return moveBackPlan{}, none
	}
	from = strings.Trim(strings.TrimSpace(from), "/")
	plan := moveBackPlan{sha: sha}
	r := wk.RunGit("diff-tree", "-M", "-r", "--name-status", "-z", sha+"^", sha)
	f := strings.Split(strings.TrimSuffix(r.Stdout, "\x00"), "\x00")
	for r.Code == 0 && len(f) >= 3 {
		if !strings.HasPrefix(f[0], "R") {
			f = f[2:]
			continue
		}
		old, went := f[1], f[2]
		f = f[3:]
		slug, isPage := strings.CutSuffix(old, ".md")
		to, _ := strings.CutSuffix(went, ".md")
		switch {
		case !isPage || !deletedPageName(slug) || !wk.movedOut(DeletedPage{Slug: slug, to: to}),
			from != "" && slug != from && !strings.HasPrefix(slug, from+"/"),
			!wk.CanWrite(user, slug):
			continue
		}
		path := wk.SafePath(slug)
		_, text, ok := wk.DeletedVersion(user, slug, sha)
		if path == "" || !ok {
			continue
		}
		switch now, _ := CurrentText(path); {
		case now == nil:
			plan.pages = append(plan.pages, pageWrite{slug: slug, text: text, isNew: true})
			plan.slugs = append(plan.slugs, slug)
		case now != nil && *now == text:
			plan.back = append(plan.back, slug)
		default:
			plan.taken = append(plan.taken, slug)
		}
	}
	switch {
	case len(plan.pages)+len(plan.back)+len(plan.taken) == 0:
		return moveBackPlan{}, none
	case len(plan.taken) > 0:
		return moveBackPlan{}, RefuseAs(RefusedExists, msgMoveBackTaken, strings.Join(plan.taken, ", "))
	case len(plan.pages) == 0:
		return moveBackPlan{}, RefuseAs(RefusedUnchanged, msgMoveBackAlready)
	}
	return plan, nil
}

// CheckMoveBack: why user can't bring back the move version under from
// (planMoveBack), if not.
func (wk *Wiki) CheckMoveBack(user Asker, version, from string) error {
	_, err := wk.planMoveBack(user, version, from)
	return err
}

// RestoreMoveOp brings back the pages the commit version moved out of
// their place under from, as planMoveBack finds them, each as it was
// last, at its old name, as pages of their own: what moved stays where it
// went, and the two go on apart. One commit in Zonewiki's words, "Restore
// <the folder>/ from before <the move>", which names nothing of where the
// pages went. check is asked with the pages before anything is written
// (nil: nothing more; an assistant's guides). The uploads the pages show
// that their space still has are there: a move took copies along.
func (wk *Wiki) RestoreMoveOp(user Asker, version, from, suffix string, check func(slugs []string) error) (MoveBack, error) {
	plan, err := wk.planMoveBack(user, version, from)
	if err != nil {
		return MoveBack{}, err
	}
	if check != nil {
		if err := check(plan.slugs); err != nil {
			return MoveBack{}, err
		}
	}
	what := plan.slugs[0]
	if len(plan.slugs) > 1 {
		if what = commonFolder(plan.slugs); what == "" {
			what = strconv.Itoa(len(plan.slugs)) + " pages"
		}
	}
	message := "Restore " + what + " from before " + mdtext.RunePrefix(plan.sha, 7) + suffix
	kept, err := wk.writePagesOp(user, pagesWrite{pages: plan.pages, message: message})
	return MoveBack{Sha: plan.sha, Restored: plan.slugs, Back: plan.back, Kept: kept}, err
}

// MoveBackOffers: for each commit of listed (newest first, as user sees
// them) that moved pages out of a place user writes in now, where one of
// them isn't at its old name again, what its Restore names (planMoveBack's
// from): the page, or the folder they had in common with its "/" ("" for
// pages of no one folder), by sha. Asked cheaply, from the commit's files
// as the list has them (LogEntry.whole) and the renames git finds in it
// (renamesOf, once for the list); the operation checks again, exactly.
// Nothing tells where the pages went: the offer is of the place they left.
func (wk *Wiki) MoveBackOffers(user Asker, listed []LogEntry) map[string]string {
	offers := map[string]string{}
	if !wk.Cfg.GitEnabled || user.Name == Visitor {
		return offers
	}
	gone := map[string][]string{} // sha → the pages it took away that user sees
	var asks []string
	for _, e := range listed {
		e = e.whole(wk, user)
		for i, f := range e.Files {
			if i < len(e.Kinds) && e.Kinds[i] == 'D' && strings.HasSuffix(f, ".md") && !IsTaskFile(f) {
				gone[e.Sha] = append(gone[e.Sha], f)
			}
		}
		if len(gone[e.Sha]) > 0 {
			asks = append(asks, e.Sha)
		}
	}
	rn := wk.renamesOf(asks)
	for _, sha := range asks {
		moves := rn.of(sha)
		var slugs []string
		missing := false
		for _, f := range gone[sha] {
			slug := strings.TrimSuffix(f, ".md")
			to, ok := moves[f]
			if !ok || !deletedPageName(slug) || !wk.movedOut(DeletedPage{Slug: slug, to: strings.TrimSuffix(to, ".md")}) ||
				!wk.CanWrite(user, slug) || !wk.CanSeeInHistory(user, f) {
				continue
			}
			slugs = append(slugs, slug)
			if path := wk.SafePath(slug); path != "" && !Exists(path) {
				missing = true
			}
		}
		switch {
		case !missing:
		case len(slugs) == 1:
			offers[sha] = slugs[0]
		default:
			offers[sha] = commonFolder(slugs)
		}
	}
	return offers
}

// MoveBackSays: what a move brought back did, in a sentence or two.
func MoveBackSays(done MoveBack) string {
	out := "Restored " + strconv.Itoa(len(done.Restored)) + " pages as they were before the move."
	if len(done.Restored) == 1 {
		out = "Restored " + done.Restored[0] + " as it was before the move."
	}
	if len(done.Back) > 0 {
		out += " Back already: " + strings.Join(done.Back, ", ") + "."
	}
	return out
}
