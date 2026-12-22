// The wiki's log as Changes lists it, read from the history
// (storage.History, B6.4b1): the commits since a day, of some paths,
// each with the files its reader sees, the others kept hidden or outside
// (changesLog, store.GitLogAll's loop moved here).

package content

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// changesLog: the wiki's commits, newest first (a commit never before its
// children), at most limit; since a day (YYYY-MM-DD, from its start in
// the wiki's zone, Store.Zone; "" for all), of these paths (a file, or a folder
// with a "/" after it; none for all). The paths choose the commits and
// which of their files are listed; all of each commit's files are read
// all the same, and those the paths leave out are kept as outside: a
// commit's message may name any of its files, so what is hidden in it
// must not depend on the paths. Only the history of folders is asked, the
// parts its reader may see the past of (PastFolders; "" the whole wiki),
// narrowed to the paths (changesIn): paths in none of them list nothing,
// as a folder that isn't there. Of each commit only the files see takes
// (given the commit and the path; nil: all), and a commit with none of
// them is left out (but Zonewiki's own that took .zone/ out of git:
// history.OwnStateCommit), as is one keep refuses (nil: none; it is given
// the commit with the files see took). A merge has no files here, as
// git's log without -m listed none. A log the history couldn't give is an
// error, a missing .git too; a wiki with no commit yet has none.
func (cn *Content) changesLog(since string, paths, folders []string, limit int, see func(sha, path string) bool, keep func(history.LogEntry) bool) ([]history.LogEntry, error) {
	if !cn.Cfg.Caps.History || limit < 1 {
		return nil, nil
	}
	if len(paths) > 0 {
		if paths = changesPaths(paths); len(paths) == 0 {
			return nil, nil
		}
	}
	ask := storage.LogAll{In: changesScope(changesIn(paths, folders)), Files: true}
	if ask.In.Empty() {
		return nil, nil
	}
	if since != "" {
		day, ok := dayStart(since, cn.Zone())
		if !ok {
			return nil, nil // no such day: nothing since it
		}
		ask.Since = day
	}
	asked, now := history.PathsOf(paths), time.Now()
	var entries []history.LogEntry
	err := cn.LogOfStores(context.Background(), ask, func(v storage.VersionAt, c storage.Change) bool {
		if e, listed := cn.changesRow(v, c, now, asked, see); listed && (keep == nil || keep(e)) {
			entries = append(entries, e)
		}
		return len(entries) < limit
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// changesRow: the version c (v, with its store) as changesLog lists it (asked: its paths;
// see: the files its reader sees), and whether it is listed: one with a
// file see took, Zonewiki's own untrack commit (no author, no mark), or
// any where see is nil. A merge has no files here, as git's log without
// -m listed none.
func (cn *Content) changesRow(v storage.VersionAt, c storage.Change, now time.Time, asked interface{ Takes(string) bool }, see func(sha, path string) bool) (history.LogEntry, bool) {
	files := c.Files
	if len(c.Parents) > 1 {
		files = nil // a merge: none, as git's log without -m listed
	}
	e := cn.changesEntry(v, c, now)
	for _, f := range files {
		n, kind := f.Rel, string(rune(f.How))
		switch {
		case n == "" || kind == "":
		case !asked.Takes(n):
			e.Outside = append(e.Outside, history.FileChange{Path: n, Kind: kind[0]})
		case see == nil || see(string(e.Sha.ID), n):
			e.Files = append(e.Files, n)
			e.Kinds += kind[:1]
		default:
			e.AddHidden(history.FileChange{Path: n, Kind: kind[0]})
		}
	}
	if see != nil && history.OwnStateCommit(e) {
		e.Author, e.CommitMark = "", history.CommitMark{} // Zonewiki's, in its words alone
	}
	return e, see == nil || len(e.Files) > 0 || history.OwnStateCommit(e)
}

// changesEntry: the version c (v, with its store) as a row of Changes has it, its files not
// yet sorted: when its author wrote it in the wiki's zone and how long
// before now (git's %ad and %ar), who (Zonewiki itself: no one), its
// subject, when it was committed, and its trailers' marks.
func (cn *Content) changesEntry(v storage.VersionAt, c storage.Change, now time.Time) history.LogEntry {
	return history.LogEntry{Sha: v,
		Time: c.AuthorAt.In(cn.Zone()).Format("2006-01-02 15:04"),
		Rel:  history.RelativeAge(c.AuthorAt, now), Author: cn.CommitAuthor(c.Author), Email: c.Email,
		Msg: history.Subject(c.Message), At: c.At.Unix(),
		CommitMark: history.CommitMarkOfMessage(c.Message), TaskMark: history.TaskMarkOfMessage(c.Message)}
}

// changesPaths: the paths that may match a file, cleaned as git cleaned
// a literal pathspec ("./a.md" and "x/../a.md" are a.md, "x/" stays a
// folder's, "/" the whole wiki); one that is no rel once cleaned (a
// hand-edited watch file's "/x" or "x/..", which git refused or matched
// nothing with) is left out.
func changesPaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		if p == "/" {
			out = append(out, p)
			continue
		}
		rel := path.Clean(strings.TrimSuffix(p, "/"))
		if !storage.CleanRel(rel) {
			continue
		}
		if strings.HasSuffix(p, "/") {
			rel += "/"
		}
		out = append(out, rel)
	}
	return out
}

// changesIn: paths (none: all) as they lie in folders ("" the whole
// wiki), for what the history is asked: a path in one of them stays, of a
// folder above some those are left, any other goes. Each as changesLog's
// paths are written, a folder with a "/" after it; "/" the whole wiki.
func changesIn(paths, folders []string) []string {
	if len(paths) == 0 {
		paths = []string{"/"}
	}
	if slices.Contains(folders, "") {
		return paths
	}
	var out []string
	for _, p := range paths {
		if slices.ContainsFunc(folders, func(f string) bool { return strings.HasPrefix(p, f+"/") }) {
			out = append(out, p)
			continue
		}
		for _, f := range folders {
			if p == "/" || strings.HasSuffix(p, "/") && strings.HasPrefix(f+"/", p) {
				out = append(out, f+"/")
			}
		}
	}
	return out
}

// changesScope: the part of the wiki the paths (changesIn's) lie in: a
// folder's ("x/") all below it, a file's the files beside it (no scope
// names one file; changesLog keeps those outside the paths apart), "/"
// the whole wiki, none nothing.
func changesScope(paths []string) storage.Scope {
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

// dayStart: the start of the day (YYYY-MM-DD) in zone (the wiki's), as
// git's --since read "day 00:00": a day past its month's end runs on into
// the next (2026-02-30 is 2026-03-02); false for a month or a day git
// takes for no date (0, 13, 32).
func dayStart(day string, zone *time.Location) (time.Time, bool) {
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
	return time.Date(n[0], time.Month(n[1]), n[2], 0, 0, 0, 0, zone), true
}
