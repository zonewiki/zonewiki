// What Commit all commits: the uncommitted files a request sees
// (UncommittedShown) and its user may commit, told whole or not at all
// (CommitAllFiles).

package content

import (
	"fmt"
	"slices"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
)

// UncommittedShown: of files, uncommitted ones, those the request may see:
// pages as PastHiddenTold says, other files (uploads, a .md one too, whose name no
// page has: SafeSlug; tasks files) as CanSeePath, a .md one asked of
// sharing mode by its slug (ShownFileTo), as Changes asks (ShownAt: a folder not for
// sharing hides the .md file of its own name too, and a tag in its text
// hides it as it does a page);
// and apart (notShared) those of the others that sharing mode hides, whose
// names no answer may tell. A page it hides is in neither. untold: the first
// error for which a file is in neither though the request may well see it:
// whose task's file it is (TaskFileTold), or whether the page is for sharing
// (PastHiddenTold), couldn't be read.
func (cn *Content) UncommittedShown(rq *shared.Req, files []history.UncommittedFile) (shown, notShared []history.UncommittedFile, untold error) {
	for _, f := range files {
		_, isPage := cn.SafeSlug(f.Slug)
		seen, hidden := cn.ShownFileTo(rq.User, rq.Sharing && !isPage, f.Filepath, func() bool { return cn.CanSeePath(rq.User, f.Filepath) })
		out, err := !seen, error(nil)
		switch {
		case !seen:
			err = cn.TaskFileTold(rq.User, f.Filepath)
		case isPage:
			out, err = cn.PastHiddenTold(rq, f.Slug)
		}
		if err != nil && untold == nil {
			untold = fmt.Errorf("%s: %w", f.Filepath, err)
		}
		switch {
		case out:
		case hidden:
			notShared = append(notShared, f)
		default:
			shown = append(shown, f)
		}
	}
	return shown, notShared, untold
}

// CommitAllFiles: the files Commit all commits for rq, those the
// uncommitted list names and those it counts (notShared), under one set of
// settings. An error where any of the user's spaces couldn't be looked at,
// so that a file of theirs may be missing: which spaces are theirs
// (PlacesTold), what isn't committed there (nor what lies in a folder that
// can't be opened), whether they see a file (UncommittedShown). It may name
// a file: for the log alone.
func (cn *Content) CommitAllFiles(rq *shared.Req) (shown, notShared []history.UncommittedFile, err error) {
	cn.UnderOneSet(rq.User, func(*people.Settings) { shown, notShared, err = cn.commitAllOnce(rq) })
	return shown, notShared, err
}

// commitAllOnce: CommitAllFiles, of the settings of its moment.
func (cn *Content) commitAllOnce(rq *shared.Req) (shown, notShared []history.UncommittedFile, err error) {
	if err := cn.PlacesTold(rq.User); err != nil {
		return nil, nil, err
	}
	entries, err := cn.UncommittedEntries(rq.User)
	if err != nil {
		return nil, nil, err
	}
	if shown, notShared, err = cn.UncommittedShown(rq, entries); err != nil {
		return nil, nil, err
	}
	mayNot := func(f history.UncommittedFile) bool { return !cn.MayCommit(rq.User, f.Filepath) }
	return slices.DeleteFunc(shown, mayNot), slices.DeleteFunc(notShared, mayNot), nil
}
