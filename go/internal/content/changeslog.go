// The wiki's log as Changes lists it, read from the history
// (storage.History, B6.4b1): the commits since a day, of some paths,
// each with the files its reader sees, the others kept hidden or outside
// (changesLog, store.GitLogAll's loop moved here); the latest commits as
// the undo offers ask them (recentCommits); one commit by its id
// (commitOf).

package content

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// changesLog: the wiki's commits, newest first (a commit never before its
// children), at most limit; since a day (YYYY-MM-DD, from its start in
// the server's zone; "" for all), of these paths (a file, or a folder
// with a "/" after it; none for all). The paths choose the commits and
// which of their files are listed; all of each commit's files are read
// all the same, and those the paths leave out are kept as outside: a
// commit's message may name any of its files, so what is hidden in it
// must not depend on the paths. Of each commit only the files see takes
// (given the commit and the path; nil: all), and a commit with none of
// them is left out (but Zonewiki's own that took .zone/ out of git:
// history.OwnStateCommit), as is one keep refuses (nil: none; it is given
// the commit with the files see took). A merge has no files here, as
// git's log without -m listed none. A log the history couldn't give is an
// error, a missing .git too; a wiki with no commit yet has none.
func (cn *Content) changesLog(since string, paths []string, limit int, see func(sha, path string) bool, keep func(history.LogEntry) bool) ([]history.LogEntry, error) {
	if !cn.Cfg.GitEnabled || limit < 1 {
		return nil, nil
	}
	h, ok := storage.HistoryOf(cn.PageStore())
	if !ok {
		return nil, errors.New("the wiki's store keeps no history")
	}
	ask := storage.LogAsk{In: changesScope(paths), Files: true}
	if since != "" {
		day, ok := dayStart(since)
		if !ok {
			return nil, nil // no such day: nothing since it
		}
		ask.Since = day
	}
	asked := history.PathsOf(paths)
	now := time.Now()
	var entries []history.LogEntry
	err := h.Log(context.Background(), ask, func(c storage.Change) bool {
		files := c.Files
		if len(c.Parents) > 1 {
			files = nil // a merge: none, as git's log without -m listed
		}
		e := cn.changesEntry(c, now)
		for _, f := range files {
			n, kind := f.Rel, string(rune(f.How))
			switch {
			case n == "" || kind == "":
			case !asked.Takes(n):
				e.Outside = append(e.Outside, history.FileChange{Path: n, Kind: kind[0]})
			case see == nil || see(e.Sha, n):
				e.Files = append(e.Files, n)
				e.Kinds += kind[:1]
			default:
				e.AddHidden(history.FileChange{Path: n, Kind: kind[0]})
			}
		}
		if see != nil && history.OwnStateCommit(e) {
			e.Author, e.CommitMark = "", history.CommitMark{} // Zonewiki's, in its words alone
		}
		if (see == nil || len(e.Files) > 0 || history.OwnStateCommit(e)) && (keep == nil || keep(e)) {
			entries = append(entries, e)
		}
		return len(entries) < limit
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// changesEntry: the version c as a row of Changes has it, its files not
// yet sorted: when its author wrote it in the server's zone and how long
// before now (git's %ad and %ar), who (Zonewiki itself: no one), its
// subject, when it was committed, and its trailers' marks.
func (cn *Content) changesEntry(c storage.Change, now time.Time) history.LogEntry {
	return history.LogEntry{Sha: string(c.ID), Time: c.AuthorAt.In(time.Local).Format("2006-01-02 15:04"),
		Rel: history.RelativeAge(c.AuthorAt, now), Author: cn.CommitAuthor(c.Author), Email: c.Email,
		Msg: history.Subject(c.Message), At: c.At.Unix(),
		CommitMark: history.CommitMarkOfMessage(c.Message), TaskMark: history.TaskMarkOfMessage(c.Message)}
}

// changesScope: the part of the wiki the paths of changesLog lie in: a
// folder's ("x/") all below it, a file's the files beside it (no scope
// names one file; changesLog keeps those outside the paths apart), none
// the whole wiki.
func changesScope(paths []string) storage.Scope {
	if len(paths) == 0 {
		return storage.Whole()
	}
	var in storage.Scope
	for _, p := range paths {
		folder, isFolder := strings.CutSuffix(p, "/")
		switch dir := path.Dir(p); {
		case isFolder && folder == "":
			return storage.Whole()
		case isFolder:
			in = in.And(storage.Under(folder))
		case dir == ".":
			in = in.And(storage.In(""))
		default:
			in = in.And(storage.In(dir))
		}
	}
	return in
}

// dayStart: the start of the day (YYYY-MM-DD) in the server's zone, as
// git's --since read "day 00:00": a day past its month's end runs on into
// the next (2026-02-30 is 2026-03-02); false for a month or a day git
// takes for no date (0, 13, 32).
func dayStart(day string) (time.Time, bool) {
	parts := strings.Split(day, "-")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return time.Time{}, false
		}
		n[i] = v
	}
	if n[1] < 1 || n[1] > 12 || n[2] < 1 || n[2] > 31 {
		return time.Time{}, false
	}
	return time.Date(n[0], time.Month(n[1]), n[2], 0, 0, 0, 0, time.Local), true
}

// recentCommits: the wiki's latest history.UndoWindow commits as Changes
// asks whether something was changed again (UndoOffers): of each that
// changed files, which, and the tasks it names. A merge's files are none
// of them, as git's log without -m listed none; a commit that changed no
// file isn't among them, so no undo of it is offered. None where the
// history couldn't give them: nothing is offered then.
func (cn *Content) recentCommits() history.RecentCommits {
	out := history.RecentCommits{Files: map[string][]string{}, Tasks: map[string]history.TaskMark{}}
	latest, err := cn.latestVersions(context.Background(), history.UndoWindow)
	if err != nil {
		return out
	}
	for _, c := range latest {
		if len(c.Parents) > 1 || len(c.Files) == 0 {
			continue
		}
		sha := string(c.ID)
		out.Tasks[sha] = history.TaskMarkOfMessage(c.Message)
		for _, f := range c.Files {
			out.Files[f.Rel] = append(out.Files[f.Rel], sha)
		}
	}
	return out
}

// commitOf: the commit a version names (a sha or its start, at least 7
// digits), whole, and what it says it did (history.CommitWhat: its
// subject, an assistant's without its mark); false for none, and where
// the history couldn't say.
func (cn *Content) commitOf(version string) (sha, what string, ok bool) {
	if !history.ShaRE.MatchString(version) {
		return "", "", false
	}
	h, has := storage.HistoryOf(cn.PageStore())
	if !has {
		return "", "", false
	}
	c, err := h.Change(context.Background(), storage.Version(version))
	if err != nil {
		return "", "", false
	}
	return string(c.ID), history.CommitWhat(history.Subject(c.Message), history.CommitMarkOfMessage(c.Message)), true
}
