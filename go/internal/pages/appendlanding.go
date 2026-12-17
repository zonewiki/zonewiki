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
// the append may be made: a refused one commits nothing. Returns the
// section's anchor, and whether it kept any of the note's (kept) and of
// the page's (keptPage).
func (pg *Pages) AppendQuicknote(ph shared.PagesHeld, user access.Asker, slug, target, heading, suffix string) (anchor string, kept, keptPage bool, err error) {
	if err := pg.CheckHeld(ph, "AppendQuicknote"); err != nil {
		return "", false, false, err
	}
	slug, target = entryName(slug), entryName(target)
	oldPath, err := pg.NotePath(user, slug)
	if err != nil {
		return "", false, false, err
	}
	a, err := pg.appendAsked(user, slug, oldPath, target, heading)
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
	keep := pg.othersFirst(ph, user, func() (err error) {
		if keptPage, err = pg.KeepPending(ph, a.path, target); err == nil {
			kept, err = pg.KeepPending(ph, oldPath, slug)
		}
		return err
	}, pg.writtenBy(append(slices.Collect(maps.Keys(over)), pg.TaskFilesRewritten(rewrite)...)))
	failed, err := pg.landAppend(ph, user, files, to, rewrite, commitwords.NoteAppended.Say(slug, target)+suffix, keep)
	switch {
	case pagefiles.WrittenAnyway(err):
		return anchor, kept, keptPage, err
	case pg.ChangedMeanwhile(err):
		oplog.Logf("an append by %s: %v", user.Name, err)
		return "", kept, keptPage, refusal.RefuseAs(refusal.RefusedConflict, MsgPageChangedMeanwhile, target)
	case err != nil:
		return "", kept, keptPage, err
	}
	_, theirErr := pg.landTheirs(ph, user, theirLinks{pages: theirs, at: at, rewrite: rewrite,
		mine: func(o access.Owner) bool { return pg.moverWritesTasks(user, o, to) }}, commitwords.LinksRepointed.Say(target))
	return anchor, kept, keptPage, moreLinksLeft(pg.linkErrors(user, append(errs, failed)), theirErr)
}

// landAppend: the append's own landing (AppendQuicknote): files, and the
// task files beside the page whose links user writes (moverTasks, under
// the task files' lock), with message, first done before it. failed:
// the MayFail pages that failed and the task files that couldn't be
// planned (their links left).
func (pg *Pages) landAppend(ph shared.PagesHeld, user access.Asker, files []shared.FileLand, to []place.Place, rewrite func(access.Owner, string) string, message string, first func() error) (failed, err error) {
	pg.TaskFiles.Lock()
	defer pg.TaskFiles.Unlock()
	tasks, taskErr := pg.moverTasks(user, to, rewrite)
	_, landed, err := pg.LandFiles(ph, user, files, shared.FileWrites{First: first, Asked: true, Tasks: tasks}, store.Landing{User: user.Name, Message: message})
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	return errors.Join(taskErr, landed.Failed), err
}

// pathsOf: the paths of files, in their order.
func pathsOf(files []pagefiles.FileWrite) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}
