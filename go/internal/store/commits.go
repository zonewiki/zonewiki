// The wiki's history as the layers of the store read it: the git store's
// History (storage.History), each read within GitTimeout. What a version
// holds and did is asked of it directly (Access.HistoryIn, the history of
// the version's store; versionreads.go lists a version's files). And how
// it shows a commit's author, an uncommitted file and how long ago a
// time was.

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// historyNames: the name rules of the git store the history is read
// through (storeHistory): no page's, as it reads no page, only versions.
var historyNames = storage.NameRules{Page: func(string) bool { return false }}

// storeHistory: the history of the wiki in the folder dir (the git
// store's), its Unversioned naming each draft's writer from drafts (the
// wiki's, the repository ""'s drafts); an error where the folder can't be opened, and
// without drafts: a history read without them would name every draft's
// writer nobody.
func storeHistory(dir string, drafts *gitstore.DraftMap) (storage.History, error) {
	if drafts == nil {
		return nil, errors.New("history: opened without the wiki's drafts")
	}
	gs, err := gitstore.Open(dir, historyNames, gitstore.Options{Drafts: drafts})
	if err != nil {
		return nil, err
	}
	return gs, nil
}

// history: the wiki's history as its folder is now: its store ""'s,
// the one OpenPages opened (keptHistory), or before it is, the git
// store's opened for it (storeHistory; the store openStore names: an
// error), and a context within GitTimeout to ask it in; cancel ends it.
// errSeveralStores where the wiki is kept in several: none is the whole's.
func (st *Store) history() (h storage.History, ctx context.Context, cancel context.CancelFunc, err error) {
	ctx, cancel = context.WithTimeout(context.Background(), history.GitTimeout)
	if h, ok := st.keptHistory(); ok {
		return h, ctx, cancel, nil
	}
	if keys, err := st.storeKeys(); err != nil {
		cancel()
		return nil, ctx, cancel, err
	} else if len(keys) != 1 || keys[0] != "" {
		cancel()
		return nil, ctx, cancel, errSeveralStores // not the folder above the stores' as a history
	}
	if openStore != nil {
		s, ok := st.pagesOpened()
		if !ok {
			cancel()
			return nil, ctx, cancel, errors.New("the wiki's store isn't open: no history to read")
		}
		return s, ctx, cancel, nil
	}
	if h, err = storeHistory(st.Cfg.Data, &st.repoOf("").drafts); err != nil {
		cancel()
	}
	return h, ctx, cancel, err
}

// CommitAuthor: who a commit is by, as the history shows it: a user's
// name, or whoever committed by hand; "" for Zonewiki's own (and for
// "Zone", its name before 2026-11-23, in an older wiki's history).
func (st *Store) CommitAuthor(name string) string {
	if name == AppName || name == "Zone" {
		return ""
	}
	return name
}

// UncommittedFileOf: the uncommitted file u as the History page lists it:
// its name as its title, its last change's day (in the wiki's zone) and how
// long ago, a link's its own, not its target's. Gone: the store says it was
// removed, and no file is at its name again (one git was told to forget, "git
// rm --cached", is still there; a folder is none). One not removed that can't
// be looked at has its name alone.
func (st *Store) UncommittedFileOf(u storage.Unversioned) UncommittedFile {
	f := UncommittedFile{Filepath: u.Rel, Title: u.Rel}
	fi, err := os.Lstat(filepath.Join(st.Cfg.Data, u.Rel))
	if f.Gone = u.How == storage.Removed && (err != nil || fi.IsDir()); err == nil && !f.Gone {
		f.Mtime, f.Rel = fi.ModTime().In(st.Zone()).Format("2006-01-02"), st.RelativeTime(fi.ModTime())
	}
	return f
}

// RelativeTime: "2 days ago".
// Open as the clock, no page.
//
//zone:door web
func (st *Store) RelativeTime(t time.Time) string {
	seconds := int(st.Now().Sub(t).Seconds())
	unit := func(n int, name string) string {
		if n != 1 {
			name += "s"
		}
		return strconv.Itoa(n) + " " + name + " ago"
	}
	switch {
	case seconds < 60:
		return "just now"
	case seconds < 3600:
		return unit(seconds/60, "minute")
	case seconds < 86400:
		return unit(seconds/3600, "hour")
	case seconds < 2592000:
		return unit(seconds/86400, "day")
	case seconds < 31536000:
		return unit(seconds/2592000, "month")
	}
	return unit(seconds/31536000, "year")
}
