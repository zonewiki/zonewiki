// The stores whose history, or a part of whose pages, couldn't be read for
// the pages' last commits (LastCommits, lastchange.go): passed over, so
// that one space that is broken takes nobody else's names and news, what
// was known of them kept, and tried again after a wait, beside the
// requests, never by a timer: the next request after it starts it.

package pages

import (
	"slices"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// unreadStore: a store the last commits lack something of: its history
// (whole), or the pages in places, parts of it that weren't listed when it
// was scanned. places: the folders their pages lie in, the store's own
// where it is whole ("" a wiki kept in one). Tried again at next, wait
// after the last failure.
type unreadStore struct {
	whole  bool
	places []string
	next   time.Time
	wait   time.Duration
}

// storeScan: what a scan read of one store: its head and stamp, the last
// commit of each page looked for, and the last-change table's rows; or
// why it couldn't be read.
type storeScan struct {
	at    lastAt
	pages map[string]history.LastCommit
	first map[string]firstChange
	err   error
}

// unreadLocked notes that the store key couldn't be read now (err: its
// history; nil: only places, parts of it that aren't listed), to be tried
// again after a wait longer than the last; logged at the first failure.
// Under LastCommits' lock.
func (pg *Pages) unreadLocked(key storage.StoreKey, err error, places []string) {
	lc := &pg.LastCommits
	u, before := lc.unread[key]
	if err != nil {
		places = []string{string(key)}
		if !before || !u.whole {
			oplog.Logf("could not read who changed the pages of %s last (tried again after a minute, then less often): %v", storeSaid(key), err)
		}
	}
	u.whole, u.places, u.wait = err != nil, places, shared.RetryWait(u.wait)
	u.next = pg.Now().Add(u.wait)
	if lc.unread == nil {
		lc.unread = map[storage.StoreKey]unreadStore{}
	}
	lc.unread[key] = u
}

// storeSaid: a store as the log names it.
func storeSaid(key storage.StoreKey) string {
	if key == "" {
		return "the wiki"
	}
	return string(key)
}

// takeScans takes what the scans read into LastCommits, each store's pages
// in the place of those known of it before. A store that failed, and the
// pages in a part that wasn't listed (failed), keep what was known, and
// are tried again (unreadLocked). Under LastCommits' lock.
func (pg *Pages) takeScans(scans map[storage.StoreKey]storeScan, failed []string) {
	lc := &pg.LastCommits
	read := map[storage.StoreKey][]string{} // the stores read, each with its parts not listed
	for key, s := range scans {
		if s.err != nil {
			pg.unreadLocked(key, s.err, nil)
			continue
		}
		read[key] = slices.DeleteFunc(slices.Clone(failed), func(part string) bool { return !shared.InFolder(part, string(key)) })
	}
	for rel := range lc.Pages {
		for key, parts := range read {
			if shared.InFolder(rel, string(key)) && !inOneOf(rel, parts) {
				delete(lc.Pages, rel)
				delete(lc.first, rel)
			}
		}
	}
	for key, parts := range read {
		for rel, c := range scans[key].pages {
			lc.Pages[rel] = c
			if was, ok := scans[key].first[rel]; ok {
				lc.first[rel] = was
			}
		}
		lc.at[key] = scans[key].at
		u, before := lc.unread[key]
		if len(parts) > 0 {
			pg.unreadLocked(key, nil, parts)
		} else {
			delete(lc.unread, key)
		}
		if before && (u.whole || len(parts) == 0) {
			oplog.Logf("who changed the pages of %s last can be read again", storeSaid(key))
		}
	}
}

// inOneOf: rel is one of folders or lies in one.
func inOneOf(rel string, folders []string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return shared.InFolder(rel, f) })
}

// forgetStores drops what is kept of the stores that are no longer among
// keys (a space gone or renamed), their pages' last commits too.
func (pg *Pages) forgetStores(keys []storage.StoreKey) {
	lc := &pg.LastCommits
	lc.Lock()
	defer lc.Unlock()
	gone := false
	for key := range lc.at {
		if !slices.Contains(keys, key) {
			delete(lc.at, key)
			gone = true
		}
	}
	for key := range lc.unread {
		if !slices.Contains(keys, key) {
			delete(lc.unread, key)
			gone = true
		}
	}
	if !gone {
		return
	}
	for rel := range lc.Pages {
		if !slices.ContainsFunc(keys, func(key storage.StoreKey) bool { return shared.InFolder(rel, string(key)) }) {
			delete(lc.Pages, rel)
			delete(lc.first, rel)
		}
	}
}

// tryUnreadAgain starts reading the stores whose wait has passed again, in
// the background and one such look at a time: no request waits for it, and
// what was known stays until it is done. Under LastCommits' moves.
func (pg *Pages) tryUnreadAgain() {
	lc := &pg.LastCommits
	lc.Lock()
	defer lc.Unlock()
	if len(lc.unread) == 0 || lc.again != nil {
		return
	}
	now, due := pg.Now(), map[storage.StoreKey]unreadStore{}
	for key, u := range lc.unread {
		if !now.Before(u.next) {
			due[key] = u
		}
	}
	if len(due) == 0 {
		return
	}
	gen, wiki, done := lc.gen, lc.Wiki, make(chan struct{})
	lc.again = done
	go func() {
		defer close(done)
		// Its own listing, by no request: none waits for it, and none
		// that ends cuts it short.
		files, unlisted, err := (*shared.Req)(nil).PagesApart(pg.Shared)
		scans := map[storage.StoreKey]storeScan{}
		if err == nil {
			scans = pg.scanDue(due, files, unlisted)
		}
		// After a look at the stores' moves that runs now, which would
		// else write an older head over this one's.
		lc.moves.Lock()
		defer lc.moves.Unlock()
		lc.Lock()
		defer lc.Unlock()
		lc.again = nil
		if lc.gen != gen || lc.Wiki != wiki {
			return // a scan began meanwhile; tried again at the next request
		}
		pg.takeScans(scans, unlisted.FailedParts())
		for key, u := range due {
			if _, scanned := scans[key]; !scanned { // nothing of it to read yet
				u.wait = shared.RetryWait(u.wait)
				u.next = pg.Now().Add(u.wait)
				lc.unread[key] = u
			}
		}
	}()
}

// scanDue scans the stores of due for files: one whose history failed, and
// one of whose parts that weren't listed at least one is now; the others
// have nothing new to read.
func (pg *Pages) scanDue(due map[storage.StoreKey]unreadStore, files []pagefiles.PageFile, unlisted access.Unlisted) map[storage.StoreKey]storeScan {
	var keys []storage.StoreKey
	for key, u := range due {
		if u.whole || slices.ContainsFunc(u.places, func(part string) bool { return !unlisted.Failed(part) }) {
			keys = append(keys, key)
		}
	}
	want := pg.scanWants(files, keys)
	return pg.scanStores(pg.scanHistories(want), want)
}

// LastCommitsUnread: the folders whose pages' last commits may lack what
// happened since, or are not known, as they couldn't be read ("" the
// whole wiki); none in a wiki that is read whole. For who judges what it
// may say to whom: it names spaces its asker may not see.
func (pg *Pages) LastCommitsUnread() []string {
	lc := &pg.LastCommits
	lc.RLock()
	defer lc.RUnlock()
	var out []string
	for _, u := range lc.unread {
		out = append(out, u.places...)
	}
	return out
}
