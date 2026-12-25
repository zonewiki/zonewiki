// A note appended to a page (AppendQuicknote): the page, the note taken
// away and the links beside the page in one landing of the appender's,
// as a move's (movelanding.go); the links of every other place after it.

package pages

import (
	"errors"
	"maps"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// AppendQuicknote appends a note to the page target as a `## heading`
// section (its tags into the page's frontmatter) and deletes the note;
// links to the note point at that section: all in one landing of user's
// (the page, the note taken away, the links beside the page user writes,
// pages and task files), each file expecting the stamp it was read at,
// so a page or the note changed meanwhile refuses the append, nothing
// written (MsgPageChangedMeanwhile); the links of every other place in
// a landing of Zonewiki's a place right after (landTheirs). What the
// note and the page held uncommitted is committed first (keepPending),
// by either door, so the commit holds only the append, and only once
// the append may be made: a refused one commits nothing. Into another
// place it is the note's move there, asked first (yes as for
// CheckRename), the uploads the section shows copied there; into another
// store it lands as a page's move does (a sequence: the page's store
// gains, NoteAppendedHere, naming the page alone; the note's loses,
// NoteAppendedAway, naming the note alone), an old copy of the note
// kept told as a move's (oldCopiesKept). Returns the section's anchor,
// and whether it kept any of the note's (kept) and of the page's
// (keptPage).
func (pg *Pages) AppendQuicknote(ph shared.PagesHeld, user access.Asker, slug, target, heading string, suffix commitwords.Subject, yes string) (anchor string, kept, keptPage bool, err error) {
	if err := pg.CheckHeld(ph, "AppendQuicknote"); err != nil {
		return "", false, false, err
	}
	slug, target = entryName(slug), entryName(target)
	oldPath, err := pg.NotePath(user, slug)
	if err != nil {
		return "", false, false, err
	}
	a, err := pg.appendAsked(user, slug, oldPath, target, heading, yes)
	if err != nil {
		return "", false, false, err
	}
	anchor = mdtext.SectionAnchor(a.heading)
	into, to := pg.linksInto(user, map[string]string{slug: target}), pg.placesOf(target)
	refs, at, errs := pg.referenceWrites(user, into, slug, target, a.heading, map[string]*string{a.path: &a.text, oldPath: nil})
	files := []shared.FileLand{{Path: a.path, Text: &a.text, At: a.at}, {Path: oldPath, At: a.noteAt}}
	var repointed, theirs []pagefiles.FileWrite
	for _, f := range refs {
		if f.Path == a.path {
			files[0].Text = f.Text
		} else {
			repointed = append(repointed, f)
		}
	}
	mine, _ := pg.RepointedApart(user, to, nil, pathsOf(repointed))
	for _, f := range repointed {
		if slices.Contains(mine, f.Path) {
			files = append(files, shared.FileLand{Path: f.Path, Text: f.Text, At: at[f.Path], MayFail: true})
		} else {
			theirs = append(theirs, f)
		}
	}
	// Asked at once of all it writes, here and in the other places.
	over := map[string]*string{a.path: files[0].Text, oldPath: nil}
	for _, f := range repointed {
		over[f.Path] = f.Text
	}
	if err := pg.GuidePullsRefused(user, over); err != nil {
		return "", false, false, err
	}
	defer func() { pg.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	// Once the append may be made: what the page and the note held
	// uncommitted (another user's draft of the page too), then the other
	// users' drafts of the pages and task files whose links to the note it
	// re-points, and of nothing else.
	rewrite := pg.taskReferences(into, slug, target, a.heading)
	own, links := append([]string{a.path, oldPath}, mine...), append(pathsOf(theirs), pg.TaskFilesRewritten(into, rewrite)...)
	var unasked []string
	keep := pg.othersFirst(ph, user, func() (err error) {
		if keptPage, err = pg.KeepPending(ph, a.path, target); err == nil {
			kept, err = pg.KeepPending(ph, oldPath, slug)
		}
		return err
	}, own, links, &unasked)
	copies, expect, there := pg.copyLands(a.uploads)
	across := pg.movedAcrossSaid(slug, target, commitwords.NoteAppendedAway.Say(slug), commitwords.NoteAppendedHere.Say(target))
	l := store.Landing{User: user.Name, Message: commitwords.NoteAppended.Say(slug, target) + suffix, Expect: expect, Also: there}
	failed, old, err := pg.landAppend(ph, user, append(files, copies...), to, rewrite, l, keep, pg.moveSequence(nil, across), slug)
	switch {
	case pagefiles.WrittenAnyway(err):
		return anchor, kept, keptPage, err
	case pg.ChangedMeanwhile(err):
		oplog.Logf("an append by %s: %v", user.Name, err)
		return "", kept, keptPage, refusal.RefuseAs(refusal.RefusedConflict, MsgPageChangedMeanwhile, target)
	case moveWaits(err) != nil:
		oplog.Logf("an append by %s: %v", user.Name, err)
		return "", kept, keptPage, moveWaits(err)
	case err != nil:
		return "", kept, keptPage, err
	}
	_, _, theirErr := pg.landTheirs(ph, user, theirLinks{pages: theirs, at: at, rewrite: rewrite, unasked: unasked,
		mine: pg.notTheirs(user, into, to)}, target)
	return anchor, kept, keptPage, moreLinksLeft(pg.linkErrors(user, append(errs, failed)), theirErr, old)
}

// landAppend: the append's own landing (AppendQuicknote): files, and the
// task files beside the page whose links user writes (moverTasks, under
// the task files' lock), as l, first done before it; across stores as
// seq. failed: the MayFail pages that failed and the task files that
// couldn't be planned (their links left); old: the note's old copy it
// left (oldCopiesKept, naming the note), the append made (as a move's,
// landMove).
func (pg *Pages) landAppend(ph shared.PagesHeld, user access.Asker, files []shared.FileLand, to []place.Place, rewrite func(access.Owner, string) string, l store.Landing, first func() error, seq *store.Sequence, note string) (failed, old, err error) {
	pg.TaskFiles.Lock()
	defer pg.TaskFiles.Unlock()
	tasks, taskErr := pg.moverTasks(user, to, rewrite)
	_, landed, err := pg.LandFiles(ph, user, files, shared.FileWrites{First: first, Asked: true, Tasks: tasks, Sequence: seq}, l)
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	if old = oldCopiesKept(landed.Sequence, note); old != nil && !errors.Is(err, storage.ErrNotCommitted) {
		oplog.Logf("an append by %s, made: %v", user.Name, err)
		err = nil
	}
	return errors.Join(taskErr, landed.Failed), old, err
}

// pathsOf: the paths of files, in their order.
func pathsOf(files []pagefiles.FileWrite) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}
