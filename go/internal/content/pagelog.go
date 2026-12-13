// A page's log as its history view lists it, read from the history
// (storage.History, B6.4b1b2): the versions of one file at one name,
// each with all of the version's files and moves, from one log a name
// (pageVersions, store.FileLog's git and its CommitsChanges and
// CommitsRenames moved onto the history's Log). GitLog follows the file
// back through renames by them (changes.go).

package content

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// pageVersion: a version of a page's file as its log reads it: the row
// (GitEntry, as store.FileLog gave it), every file of the version (a move
// a removal and an addition, as CommitsChanges gave them), what it moved
// (old -> new, as CommitsRenames gave it), the file the row's file was
// moved from (from) and whether the row's file was moved away (away).
type pageVersion struct {
	history.GitEntry
	files   []history.FileChange
	renames map[string]string
	from    string
	away    bool
}

// pageVersions: the versions of the file rel, newest first (a version
// never before its children), from the newest (before "") or from those
// before the version before on, at most max (0: all), each as
// pageVersionOf reads it, the lines of a move to or from rel counted as
// FileLog counted them where it isn't the rename GitLog follows
// (renameCut). An error where the history couldn't give them, a missing
// .git too; a wiki with no version yet has none.
func pageVersions(ctx context.Context, h storage.History, before, rel string, max int, zone *time.Location, author func(string) string) ([]pageVersion, error) {
	ask := storage.LogAsk{Rel: rel, Before: storage.Version(before), Max: max, Files: true, Moves: true, Lines: true}
	var out []pageVersion
	now := time.Now()
	err := h.Log(ctx, ask, func(c storage.Change) bool {
		out = append(out, pageVersionOf(c, rel, now, zone, author))
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// pageVersionOf: the version c of the file rel as a page's log reads it:
// when its author wrote it, on the author's own day (git's %as), how long
// before now (%ar) and in the wiki's zone (%ad format-local, git run
// with the wiki's TZ: Store.ZoneEnv), its
// subject, who (author: CommitAuthor), its trailers' mark; whether it
// made the file (added it, or moved it there) and the lines it added and
// deleted in it. A merge made nothing and counted nothing, as git's log
// without -m showed it, and moved nothing (CommitsRenames); its files are
// those against each parent, each once.
func pageVersionOf(c storage.Change, rel string, now time.Time, zone *time.Location, author func(string) string) pageVersion {
	v := pageVersion{GitEntry: history.GitEntry{Sha: string(c.ID), Date: c.AuthorAt.Format("2006-01-02"),
		Rel: history.RelativeAge(c.AuthorAt, now), Time: c.AuthorAt.In(zone).Format("2006-01-02 15:04"),
		Msg: history.Subject(c.Message), Author: author(c.Author), Email: c.Email,
		CommitMark: history.CommitMarkOfMessage(c.Message), Path: rel}, files: pageFiles(c)}
	if len(c.Parents) > 1 {
		return v
	}
	for _, f := range c.Files {
		switch {
		case f.Rel == rel:
			v.Created = f.How == storage.Added || f.How == storage.Moved
			v.Added, v.Deleted = max(f.Added, 0), max(f.Deleted, 0)
			if f.How == storage.Moved {
				v.from = f.From
			}
		case f.How == storage.Moved && f.From == rel:
			v.away = true
		}
		if f.How == storage.Moved {
			if v.renames == nil {
				v.renames = map[string]string{}
			}
			v.renames[f.From] = f.Rel
		}
	}
	return v
}

// pageFiles: the files of the version c (none for one that changed no
// file), a move as the removal of its old name and the addition of its
// new one, each file once, sorted by path but a merge's (in the order its
// parents gave them), as store.CommitsChanges gave them.
func pageFiles(c storage.Change) []history.FileChange {
	var out []history.FileChange
	listed := map[string]bool{}
	add := func(rel string, how storage.How) {
		if !listed[rel] {
			listed[rel] = true
			out = append(out, history.FileChange{Path: rel, Kind: byte(how)})
		}
	}
	for _, f := range c.Files {
		if f.How == storage.Moved {
			add(f.From, storage.Removed)
			f.How = storage.Added
		}
		add(f.Rel, f.How)
	}
	if len(c.Parents) < 2 {
		slices.SortStableFunc(out, func(a, b history.FileChange) int { return strings.Compare(a.Path, b.Path) })
	}
	return out
}

// relLines: the lines the version sha added and deleted in the file rel
// as a log of rel alone counts them (a move to it all added, one from it
// all deleted; 0 where binary), as store.FileLog counted them; an error
// where the history couldn't say.
func relLines(ctx context.Context, h storage.History, sha, rel string) (added, deleted int, err error) {
	err = h.Log(ctx, storage.LogAsk{Rel: rel, Upto: storage.Version(sha), Max: 1, Lines: true}, func(c storage.Change) bool {
		for _, f := range c.Files {
			if f.Rel == rel && string(c.ID) == sha {
				added, deleted = max(f.Added, 0), max(f.Deleted, 0)
			}
		}
		return false
	})
	return added, deleted, err
}

// pageHistory: the wiki's history; an error where its store keeps none.
func (cn *Content) pageHistory() (storage.History, error) {
	h, ok := storage.HistoryOf(cn.PageStore())
	if !ok {
		return nil, errors.New("the wiki's store keeps no history")
	}
	return h, nil
}
