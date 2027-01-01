// The stores whose history, or a part of whose pages, couldn't be read for
// the pages' last commits (LastCommits, lastchange.go): passed over, so
// that one space that is broken takes nobody else's names and news, what
// was known of them kept, and tried again after a wait, beside the
// requests, never by a timer: the next request after it starts it.

package pages

import (
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// unreadStore: a store the last commits lack something of: its history
// (whole), or the pages in parts of it that weren't listed when it was
// scanned, kept while its history fails too: they are still to be scanned.
// Tried again at next, wait after the last failure.
type unreadStore struct {
	whole bool
	parts []string
	next  time.Time
	wait  time.Duration
}

// places: the folders told as unread of the store key, u: the parts, or
// the store's own where it is whole ("" a wiki kept in one).
func (u unreadStore) places(key storage.StoreKey) []string {
	if u.whole {
		return []string{string(key)}
	}
	return u.parts
}

// storeScan: what was read of one store: its head and stamp, and the last
// commit of each page looked for with the last-change table's rows (a
// scan), or what changed since it was read before (since, not nil:
// storeMoved); or why it couldn't be read.
type storeScan struct {
	at    lastAt
	pages map[string]history.LastCommit
	first map[string]firstChange
	since map[string]pageChange
	err   error
}

// unreadLocked notes that the store key couldn't be read now (err: its
// history; nil: only parts of it, that aren't listed), to be tried
// again after a wait longer than the last; logged at the first failure.
// Under LastCommits' lock.
func (pg *Pages) unreadLocked(key storage.StoreKey, err error, parts []string) {
	lc := &pg.LastCommits
	u, before := lc.unread[key]
	if err != nil {
		if !before || !u.whole {
			oplog.Logf("could not read who changed the pages of %s last (tried again after a minute, then less often): %v", storeSaid(key), err)
		}
	}
	if u.whole = err != nil; !u.whole {
		u.parts = parts
	}
	u.wait = shared.RetryWait(u.wait)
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
		if s.since != nil {
			pg.takeSince(key, s)
			if _, before := lc.unread[key]; before {
				delete(lc.unread, key)
				oplog.Logf("who changed the pages of %s last can be read again", storeSaid(key))
			}
			continue
		}
		read[key] = slices.DeleteFunc(slices.Clone(failed), func(part string) bool { return !shared.InFolder(part, string(key)) })
	}
	for key, parts := range read {
		pg.dropPages([]string{string(key)}, parts)
		for rel, c := range scans[key].pages {
			pg.takeLast(rel, c)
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

// takeSince takes what changed in the store key since it was read before
// (storeMoved) into LastCommits, under its lock.
func (pg *Pages) takeSince(key storage.StoreKey, s storeScan) {
	lc := &pg.LastCommits
	lc.at[key] = s.at
	for rel, c := range s.since {
		if c.gone {
			pg.dropLast(rel)
		} else {
			pg.takeLast(rel, c.LastCommit)
		}
	}
}

// takeLast takes c as the last commit of the page whose file is rel, under
// LastCommits' lock.
func (pg *Pages) takeLast(rel string, c history.LastCommit) {
	pg.LastCommits.Pages[rel] = c
	if access.GuideAtTop(path.Base(rel)) {
		pg.LastCommits.guides[rel] = true
	}
}

// dropLast drops the last commit of the page whose file is rel, under
// LastCommits' lock.
func (pg *Pages) dropLast(rel string) {
	delete(pg.LastCommits.Pages, rel)
	delete(pg.LastCommits.guides, rel)
}

// GuideCommits: the pages with a guide's name that take says yes to, by
// slug, each with its last commit, as the last commits are known
// (LastCommitsNow): from memory, one question a page of such a name,
// however many pages the wiki has. take judges each: which are guides, and
// who may be told.
func (pg *Pages) GuideCommits(take func(slug string) bool) map[string]history.LastCommit {
	lc := &pg.LastCommits
	lc.RLock()
	defer lc.RUnlock()
	out := map[string]history.LastCommit{}
	for rel := range lc.guides {
		if slug := strings.TrimSuffix(rel, ".md"); take(slug) {
			out[slug] = lc.Pages[rel]
		}
	}
	return out
}

// dropPages drops what is known of the pages in the folders in, those in
// but kept, under LastCommits' lock.
func (pg *Pages) dropPages(in, but []string) {
	lc := &pg.LastCommits
	for rel := range lc.Pages {
		if inOneOf(rel, in) && !inOneOf(rel, but) {
			pg.dropLast(rel)
			delete(lc.first, rel)
		}
	}
}

// inOneOf: rel is one of folders or lies in one.
func inOneOf(rel string, folders []string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return shared.InFolder(rel, f) })
}

// forgetStores drops what is kept of the stores that are no longer among
// marks (a space gone or renamed) or are there under another mark (another
// store made at the key: its people may be others), their pages' last
// commits too; marks are those kept from now on.
func (pg *Pages) forgetStores(marks map[storage.StoreKey]uint64) {
	lc := &pg.LastCommits
	lc.Lock()
	defer lc.Unlock()
	var gone []string
	for key, was := range lc.marks {
		if mark, ok := marks[key]; !ok || mark != was {
			delete(lc.at, key)
			delete(lc.unread, key)
			gone = append(gone, string(key))
		}
	}
	lc.marks = marks
	if len(gone) == 0 {
		return
	}
	pg.dropPages(gone, nil)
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
	was, scan, wiki, done := maps.Clone(lc.at), lc.done, lc.Wiki, make(chan struct{})
	lc.again = done
	go func() {
		defer close(done)
		scans, failed := pg.readAgain(due, was)
		// After a look at the stores' moves that runs now, which would
		// else write an older head over this one's.
		lc.moves.Lock()
		defer lc.moves.Unlock()
		lc.Lock()
		defer lc.Unlock()
		lc.again = nil
		if lc.done != scan || lc.Wiki != wiki {
			return // a scan began meanwhile; tried again at the next request
		}
		for key := range due {
			if _, still := lc.unread[key]; !still {
				delete(due, key) // gone or replaced meanwhile: nothing of it is taken
				delete(scans, key)
			}
		}
		pg.takeScans(scans, failed)
		for key := range due {
			if _, scanned := scans[key]; !scanned { // nothing of it to read yet
				u := lc.unread[key]
				u.wait = shared.RetryWait(u.wait)
				u.next = pg.Now().Add(u.wait)
				lc.unread[key] = u
			}
		}
	}()
}

// readAgain reads the stores of due again, whose heads and stamps were was
// where they were read before, and gives the parts of the wiki that aren't
// listed: one whose history alone failed from where it was read to
// (storeMoved); the others by a scan, their heads read before the pages
// are listed, so that a page landed meanwhile is in the listing or comes
// after the head. A store whose parts all still can't be listed has
// nothing new to read, and none has where the listing failed: not among
// the scans.
func (pg *Pages) readAgain(due map[storage.StoreKey]unreadStore, was map[storage.StoreKey]lastAt) (scans map[storage.StoreKey]storeScan, failed []string) {
	scans = map[storage.StoreKey]storeScan{}
	var keys []storage.StoreKey
	for key, u := range due {
		if at, known := was[key]; known && u.whole && len(u.parts) == 0 {
			if s, again := pg.storeMoved(key, at); !again {
				scans[key] = s
				continue
			}
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return scans, nil
	}
	hs := pg.openStores(keys)
	pg.readHeads(hs)
	// Its own listing, by no request: none waits for it, and none that
	// ends cuts it short.
	files, unlisted, err := (*shared.Req)(nil).PagesApart(pg.Shared)
	if err != nil {
		return scans, nil
	}
	for key := range hs {
		if u := due[key]; !u.whole && !slices.ContainsFunc(u.parts, func(part string) bool { return !unlisted.Failed(part) }) {
			delete(hs, key)
		}
	}
	maps.Copy(scans, pg.scanStores(hs, pg.scanWants(files, hs)))
	return scans, unlisted.FailedParts()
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
	for key, u := range lc.unread {
		out = append(out, u.places(key)...)
	}
	return out
}
