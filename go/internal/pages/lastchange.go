// Who changed a page last, for the line under a search result: its last
// commit's author, and whether an assistant made it and which (Who changed
// a page last, in docs/spec/search.md). Kept in memory by the page's path,
// from one pass over the history, newest first, until every page is seen,
// and then from the commits since, which a search asks git for once the
// repository moved: never git per result, nor the history per search.
// Beside it what git says of a page for its view (ChangeFacts).

package pages

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// LastCommitsSoon starts the scan of the history if it hasn't started (in
// this wiki), without waiting for it: a search starts it before it ranks,
// so that the two overlap.
func (pg *Pages) LastCommitsSoon(rq *shared.Req) {
	if !pg.Cfg.Caps.History {
		return
	}
	lc := &pg.LastCommits
	lc.RLock()
	started := lc.Wiki == pg.Cfg.Data && lc.done != nil
	lc.RUnlock()
	if started {
		return
	}
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != pg.Cfg.Data {
		lc.Wiki, lc.done = pg.Cfg.Data, nil
		lc.Pages, lc.guides, lc.at, lc.first, lc.unread, lc.marks = nil, nil, nil, nil, nil, nil
	}
	if lc.done == nil {
		// A listing that failed (the request ended) starts nothing: the
		// scan's "no page has a last commit" would stay for every request.
		// Nor do stores that can't be told.
		marks, err := pg.HistoryMarks()
		if err != nil {
			return
		}
		hs := pg.openStores(slices.Collect(maps.Keys(marks)))
		if files, unlisted, err := rq.PagesApart(pg.Shared); err == nil {
			lc.marks = marks
			pg.startScan(files, unlisted, hs)
		}
	}
}

// WhoChanged: a function saying who made a page's last change (changedBy)
// to rq's user, with the pages' last commits brought up to date with the
// repository first; nil when they aren't known (no git, the scan not done
// in time, or no history read yet).
func (pg *Pages) WhoChanged(rq *shared.Req) func(slug string, mtime time.Time) string {
	if !pg.Cfg.Caps.History || !pg.LastCommitsNow(rq) {
		return nil
	}
	who := rq.Who()
	return func(slug string, mtime time.Time) string { return pg.changedBy(who, slug, mtime) }
}

// changedBy: "by anna", "by anna and bob" (its co-writers after
// the author and their assistant, history.WrittenBy), "by anna through Claude" (an assistant whose
// connection gave its name, worded as on Changes: CommitMark.Via), "by
// anna's assistant" (a token's, or one that gave none), "by an assistant":
// who made the last commit of the page, as who may be told; "" when that
// isn't known, when the file changed after it (text not committed, a
// checkout: whose isn't known), or when there is nobody to name and no
// assistant (Zonewiki's own commit: CommitAuthor), or while its history
// can't be read: it may have been changed again since. A
// public wiki's visitor learns no user's name, the author's nor a
// co-writer's (visitorsWith), as in a page's history (PageLog), but
// whether an assistant made it, and which.
func (pg *Pages) changedBy(who access.Asker, slug string, mtime time.Time) string {
	pg.LastCommits.RLock()
	c, ok := pg.LastCommits.Pages[slug+".md"]
	first, before := pg.LastCommits.first[slug+".md"]
	for key, u := range pg.LastCommits.unread {
		ok = ok && !inOneOf(slug, u.places(key))
	}
	pg.LastCommits.RUnlock()
	// Git keeps whole seconds: a file written in the second it was
	// committed is as committed.
	if !ok || mtime.Unix() > c.At {
		return ""
	}
	if before && first.root == c.Sha {
		c = first.was // who changed it before the change to format 4, not Zonewiki's first commit
		if mtime.Unix() > c.At {
			return "" // written since its old commit, as before that change
		}
	}
	name, with := pg.CommitAuthor(c.Author), c.With
	if who.Name == store.Visitor {
		if !history.WrittenFor(people.VisitorAuthor, c.Author, c.Email) {
			name = ""
		}
		with = visitorsWith(with)
	}
	if m := (history.CommitMark{Assistant: c.Assistant}); m.ByAssistant() {
		switch {
		case name == "":
			name = "an assistant"
		case m.Via() == "":
			name += "'s assistant"
		}
		if m.Via() != "" {
			name += " through " + m.Via()
		}
	}
	if name = history.WrittenBy(name, c.Author, with); name == "" {
		return ""
	}
	return "by " + name
}

// LastCommitsNow brings LastCommits up to date with the repositories:
// the first time, a scan of each store's history (scanLastCommits,
// waited for until its deadline); after that, each store whose stamp
// moved has the commits since its head taken in (lastCommitsSince), or
// is scanned again alone where its head is no longer in its history (a
// reset, a rewrite); a store whose stamp is the same is not asked; a
// store new is scanned, what is known of one gone or replaced dropped. A store that
// can't be read is passed over, what was known of it kept, and is tried
// again after a wait (tryUnreadAgain, LastCommitsUnread). False when they
// aren't known: no scan done, no history read yet, or the stores can't be
// told (what is known of them stays then).
func (pg *Pages) LastCommitsNow(rq *shared.Req) bool {
	lc := &pg.LastCommits
	lc.moves.Lock()
	defer lc.moves.Unlock()
	pg.LastCommitsSoon(rq)
	lc.RLock()
	done, deadline := lc.done, lc.deadline
	lc.RUnlock()
	if !pg.scanGave(done, deadline) {
		return false
	}
	marks, err := pg.HistoryMarks()
	if err != nil {
		return false
	}
	pg.forgetStores(marks)
	if rescan := pg.storesMoved(slices.Sorted(maps.Keys(marks))); len(rescan) > 0 && !pg.scanAgain(rq, rescan) {
		return false
	}
	pg.tryUnreadAgain()
	lc.RLock()
	defer lc.RUnlock()
	return len(lc.at) > 0 || len(lc.unread) == 0
}

// storesMoved brings each store of keys that was read before up to now
// (storeMoved) and gives those to scan: the new ones, and those whose
// head is no longer in their history. One whose history can't be read
// waits for its next try (unreadLocked) and isn't asked meanwhile.
func (pg *Pages) storesMoved(keys []storage.StoreKey) (rescan []storage.StoreKey) {
	lc := &pg.LastCommits
	lc.RLock()
	was, unread := maps.Clone(lc.at), maps.Clone(lc.unread)
	lc.RUnlock()
	moved := make(map[storage.StoreKey]storeScan, len(keys))
	for _, key := range keys {
		if unread[key].whole {
			continue
		}
		at, known := was[key]
		if !known {
			rescan = append(rescan, key)
			continue
		}
		if s, again := pg.storeMoved(key, at); again {
			rescan = append(rescan, key)
		} else {
			moved[key] = s
		}
	}
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki == pg.Cfg.Data {
		for key, s := range moved {
			if s.err != nil {
				pg.unreadLocked(key, s.err, nil)
			} else {
				pg.takeSince(key, s)
			}
		}
	}
	return rescan
}

// storeMoved: what happened in the store key since was (its head and stamp
// when last asked): nothing where its stamp is the same; else the versions
// since its head (movedSince) and its head and stamp now, or the error
// where it couldn't say; again where it must be scanned again. Takes
// nothing into LastCommits (takeSince).
func (pg *Pages) storeMoved(key storage.StoreKey, was lastAt) (s storeScan, again bool) {
	h, err := pg.HistoryIn(key)
	if err != nil {
		return storeScan{err: err}, false
	}
	stamp := stampOf(h)
	if stamp != "" && stamp == was.stamp {
		return storeScan{at: was, since: map[string]pageChange{}}, false
	}
	now, err := pg.headOf(h)
	if err != nil {
		return storeScan{err: err}, false
	}
	since, again, err := pg.movedSince(h, was.head, now)
	return storeScan{at: lastAt{head: now, stamp: stamp}, since: since, err: err}, again
}

// lastAt: a store's head the pages' last commits are as of ("" for an
// empty repository) and its history's stamp when it was asked
// (storage.History.Stamp), written down.
type lastAt struct{ head, stamp string }

// stampOf: h's stamp written down; "" where it failed, which no stamp
// read later equals (moved).
func stampOf(h storage.History) string {
	if at, err := h.Stamp(context.Background()); err == nil {
		return at.String()
	}
	return ""
}

// movedSince: what the versions after head up to now changed
// (lastCommitsSince), or again where the history must be scanned again:
// it had no version at the scan, has none now, or head is no longer in
// now's line (ErrNoVersion); an error where the history couldn't say.
func (pg *Pages) movedSince(h storage.History, head, now string) (since map[string]pageChange, again bool, err error) {
	switch {
	case now == head:
		return map[string]pageChange{}, false, nil
	case head == "" || now == "":
		return nil, true, nil
	}
	since, err = pg.lastCommitsSince(h, head, now)
	if errors.Is(err, storage.ErrNoVersion) {
		return nil, true, nil
	}
	return since, false, err
}

// scanAgain starts the scan of the stores keys, for rq's pages (none where
// they couldn't be listed), and says whether it was done by its deadline
// (scanGave).
func (pg *Pages) scanAgain(rq *shared.Req, keys []storage.StoreKey) bool {
	lc := &pg.LastCommits
	lc.Lock()
	hs := pg.openStores(keys)
	if files, unlisted, err := rq.PagesApart(pg.Shared); err == nil && lc.Wiki == pg.Cfg.Data {
		pg.startScan(files, unlisted, hs)
	}
	done, deadline := lc.done, lc.deadline
	lc.Unlock()
	return pg.scanGave(done, deadline)
}

// scanGave: whether the scan that closes done (nil: none started) ended
// by its deadline.
func (pg *Pages) scanGave(done chan struct{}, deadline time.Time) bool {
	if done == nil || !history.WaitUntil(done, deadline) {
		return false
	}
	lc := &pg.LastCommits
	lc.RLock()
	defer lc.RUnlock()
	return lc.done == done
}

// startScan starts a scan of the history in the background, of the
// stores hs, opened before these pages were listed (the ones it looks
// for: each in its store; unlisted: what their listing left out); under
// LastCommits' lock. Until it is done the pages' last commits are not
// known (scanGave); then the stores' pages are as it read them (takeScans).
func (pg *Pages) startScan(pages []pagefiles.PageFile, unlisted access.Unlisted, hs map[storage.StoreKey]openedStore) {
	lc := &pg.LastCommits
	wiki, done := lc.Wiki, make(chan struct{})
	want := pg.scanWants(pages, hs)
	lc.done, lc.deadline = done, time.Now().Add(history.LastCommitWait)
	go func() {
		defer close(done)
		if pg.readHeads(hs) {
			// A page landed after the listing and before its store's head
			// was read would be looked for by no one: listed after it.
			var files []pagefiles.PageFile
			var err error
			if files, unlisted, err = (*shared.Req)(nil).PagesApart(pg.Shared); err != nil {
				for key := range hs {
					hs[key] = openedStore{err: err}
				}
			}
			want = pg.scanWants(files, hs)
		}
		scans := pg.scanStores(hs, want)
		lc.Lock()
		defer lc.Unlock()
		if lc.done != done || lc.Wiki != wiki {
			return // another wiki's (a test's), or another scan's
		}
		if lc.Pages == nil || lc.at == nil || lc.first == nil {
			lc.Pages, lc.guides, lc.at, lc.first = map[string]history.LastCommit{}, map[string]bool{}, map[storage.StoreKey]lastAt{}, map[string]firstChange{}
		}
		pg.takeScans(scans, unlisted.FailedParts())
	}()
}

// scanWants: the pages' files a scan of the stores hs looks for, by
// store: each in the store its rel lies in, none of a store not among
// them (every one has its set, empty too).
func (pg *Pages) scanWants(pages []pagefiles.PageFile, hs map[storage.StoreKey]openedStore) map[storage.StoreKey]map[string]bool {
	want := make(map[storage.StoreKey]map[string]bool, len(hs))
	for key := range hs {
		want[key] = map[string]bool{}
	}
	for _, p := range pages {
		rel := p.Slug + ".md"
		// A store that couldn't be opened just now may be when it is read:
		// its pages are looked for, or it would be known without them.
		if key, _, err := pg.HistoryOfRel(rel); (err == nil || key != "") && want[key] != nil {
			want[key][rel] = true
		}
	}
	return want
}

// openedStore: a store's history with its head and stamp as of which it is
// to be scanned, or why it can't be.
type openedStore struct {
	h   storage.History
	at  lastAt
	err error
}

// openStores: the history of each of the stores keys, taken before the
// scan's goroutine runs, so that it reads the stores the wiki was in when
// it started (review 6.4-C2 L2), with its stamp, its head not yet read.
func (pg *Pages) openStores(keys []storage.StoreKey) map[storage.StoreKey]openedStore {
	hs := make(map[storage.StoreKey]openedStore, len(keys))
	for _, key := range keys {
		h, err := pg.HistoryIn(key)
		if err != nil {
			hs[key] = openedStore{err: err}
			continue
		}
		hs[key] = openedStore{h: h, at: lastAt{stamp: stampOf(h)}}
	}
	return hs
}

// readHeads reads the head of each store of hs, and says whether one may
// have moved between its opening, whose stamp it keeps, and that head: then
// what was listed before may lack a page the head has.
func (pg *Pages) readHeads(hs map[storage.StoreKey]openedStore) (moved bool) {
	for key, o := range hs {
		if o.err != nil {
			continue
		}
		head, err := pg.headOf(o.h)
		if err != nil {
			hs[key] = openedStore{err: err}
			continue
		}
		moved = moved || o.at.stamp == "" || stampOf(o.h) != o.at.stamp
		o.at.head = head
		hs[key] = o
	}
	return moved
}

// scanStores: scanLastCommits of each store of hs up to its head there,
// for its pages wanted, and the last-change table's rows of its pages
// whose last commit is its first (lastChangeRows); a store that couldn't
// be opened or read has its error and stops no other. What comes after the
// head is taken in later (storeMoved), so the pages wanted are to be
// listed after it was read.
func (pg *Pages) scanStores(hs map[storage.StoreKey]openedStore, want map[storage.StoreKey]map[string]bool) map[storage.StoreKey]storeScan {
	scans := make(map[storage.StoreKey]storeScan, len(hs))
	for key, o := range hs {
		if o.err != nil {
			scans[key] = storeScan{err: o.err}
			continue
		}
		pages, roots, err := pg.scanLastCommits(o.h, o.at.head, want[key])
		if err != nil {
			scans[key] = storeScan{err: err}
			continue
		}
		scans[key] = storeScan{at: o.at, pages: pages, first: pg.lastChangeRows(key, roots, pages)}
	}
	return scans
}

// scanLastCommits: the last commit of each of the pages wanted, from the
// history newest first (a version never before its children) from head on,
// read until every one of them is seen (a page never committed: to the
// history's start), within history.ScanTimeout. A page whose last change
// in the history deleted it (a file on disk that git no longer has) has
// none; a merge is no page's last change, as git's log without -m gave it
// no files. An error where the history couldn't be read, never pages
// without their last commits. roots: the pages whose last commit is the
// history's first (it has no parent).
func (pg *Pages) scanLastCommits(h storage.History, head string, want map[string]bool) (pages map[string]history.LastCommit, roots []string, err error) {
	pages = map[string]history.LastCommit{}
	if head == "" || len(want) == 0 {
		return pages, nil, nil // no commit yet, or no page
	}
	names := map[string]string{}
	pg.lastCommitGits.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), history.ScanTimeout)
	defer cancel()
	err = h.Log(ctx, storage.LogAsk{In: storage.Whole(), Upto: storage.Version(head), Files: true}, func(c storage.Change) bool {
		pg.scannedCommits.Add(1)
		if len(c.Parents) > 1 {
			return true
		}
		last := history.LastCommitOf(c, names)
		for _, f := range c.Files {
			if !want[f.Rel] {
				continue
			}
			delete(want, f.Rel) // seen: older commits of it are no news
			if f.How != storage.Removed {
				pages[f.Rel] = last
				if len(c.Parents) == 0 {
					roots = append(roots, f.Rel)
				}
			}
		}
		return len(want) > 0
	})
	if err != nil {
		return nil, nil, err
	}
	return pages, roots, nil
}

// pageChange: a page's newest change among some versions: its commit, or
// gone where that deleted it.
type pageChange struct {
	history.LastCommit
	gone bool
}

// lastCommitsSince: what the versions after head up to now changed, by
// the page's file: newest first, a page's first is its last; a merge
// changes none, as git's log without -m gave it no files. ErrNoVersion
// where head is not in now's line (a reset, a rewrite: the scan again);
// another error where the history couldn't say.
func (pg *Pages) lastCommitsSince(h storage.History, head, now string) (map[string]pageChange, error) {
	changes := map[string]pageChange{}
	names := map[string]string{}
	pg.lastCommitGits.Add(1)
	ask := storage.LogAsk{In: storage.Whole(), After: storage.Version(head), Upto: storage.Version(now), Files: true}
	err := h.Log(context.Background(), ask, func(c storage.Change) bool {
		if len(c.Parents) > 1 {
			return true
		}
		last := history.LastCommitOf(c, names)
		for _, f := range c.Files {
			if _, seen := changes[f.Rel]; seen || !strings.HasSuffix(f.Rel, ".md") {
				continue
			}
			changes[f.Rel] = pageChange{last, f.How == storage.Removed}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return changes, nil
}

// headOf: the version the history is at; "" for none yet, an error where
// it couldn't say. Counted.
func (pg *Pages) headOf(h storage.History) (string, error) {
	pg.lastCommitGits.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	v, err := h.Head(ctx)
	return string(v), err
}

// firstChange: the last-change table's row of a page (was), shown in
// place of its last commit while that is root, its repository's first.
type firstChange struct {
	root string
	was  history.LastCommit
}

// lastChangeRows: of the pages roots of the store key, whose last commit
// (in pages) is its repository's first, the row the last-change table
// (.zone/last-change/<key>.json, design-6c 8: written by Zonewiki 0.9's
// change to format 4 from the old history) keeps of each by its rel inside the store; none for a
// wiki kept whole (key "": its first commit is not that change's), a page the
// table doesn't name, a table not there, or one whose Root isn't the
// repository's first commit (made again since: its pages'
// writers aren't the table's). A table that can't be read
// gives none, logged: its pages name no one, as Zonewiki's commit does.
func (pg *Pages) lastChangeRows(key storage.StoreKey, roots []string, pages map[string]history.LastCommit) map[string]firstChange {
	if key == "" || len(roots) == 0 {
		return nil
	}
	p := filepath.Join(pg.StatePath(history.LastChangeDir), filepath.FromSlash(string(key))+".json")
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var table history.LastChangeTable
	if err == nil {
		err = json.Unmarshal(b, &table)
	}
	if err != nil {
		oplog.Logf("could not read who changed the pages of %s before the change to format 4 (%v): search results name no one for them", key, err)
		return nil
	}
	out := map[string]firstChange{}
	for _, rel := range roots {
		// The store's folder is its key (router.folderOf): a page's rel
		// inside it is the wiki's rel after it.
		inner, ok := strings.CutPrefix(rel, string(key)+"/")
		if row, named := table.Pages[inner]; ok && named && table.Root != "" && pages[rel].Sha == table.Root {
			out[rel] = firstChange{root: pages[rel].Sha, was: row.Commit()}
		}
	}
	return out
}
