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
		lc.Pages, lc.at, lc.first, lc.unread = nil, nil, nil, nil
	}
	if lc.done == nil {
		// A listing that failed (the request ended) starts nothing: the
		// scan's "no page has a last commit" would stay for every request.
		if files, unlisted, err := rq.PagesApart(pg.Shared); err == nil {
			pg.startScan(files, unlisted, pg.HistoryKeys())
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
	for _, u := range pg.LastCommits.unread {
		ok = ok && !inOneOf(slug, u.places)
	}
	pg.LastCommits.RUnlock()
	// Git keeps whole seconds: a file written in the second it was
	// committed is as committed.
	if !ok || mtime.Unix() > c.At {
		return ""
	}
	if before && first.root == c.Sha {
		c = first.was // who changed it before the format, not Zonewiki's first commit
		if mtime.Unix() > c.At {
			return "" // written since its old commit, as before the format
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
// store new is scanned, what is known of one gone dropped. A store that
// can't be read is passed over, what was known of it kept, and is tried
// again after a wait (tryUnreadAgain, LastCommitsUnread). False when they
// aren't known: no scan done, or no history read yet.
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
	keys := pg.HistoryKeys()
	pg.forgetStores(keys)
	if rescan := pg.storesMoved(keys); len(rescan) > 0 && !pg.scanAgain(rq, rescan) {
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
	next, failed := make(map[storage.StoreKey]lastAt, len(keys)), map[storage.StoreKey]error{}
	for _, key := range keys {
		if unread[key].whole {
			continue
		}
		at, known := was[key]
		if !known {
			rescan = append(rescan, key)
			continue
		}
		switch at, again, err := pg.storeMoved(key, at); {
		case err != nil:
			failed[key] = err
		case again:
			rescan = append(rescan, key)
		default:
			next[key] = at
		}
	}
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki == pg.Cfg.Data {
		maps.Copy(lc.at, next)
		for key, err := range failed {
			pg.unreadLocked(key, err, nil)
		}
	}
	return rescan
}

// storeMoved: the store key's history brought from was (its head and
// stamp when last asked) to now: was itself where its stamp is the same;
// else the versions since its head taken in (movedSince) and its head
// and stamp now; again where it must be scanned again; an error where it
// couldn't say.
func (pg *Pages) storeMoved(key storage.StoreKey, was lastAt) (at lastAt, again bool, err error) {
	h, err := pg.HistoryIn(key)
	if err != nil {
		return lastAt{}, false, err
	}
	stamp := stampOf(h)
	if stamp != "" && stamp == was.stamp {
		return was, false, nil
	}
	now, err := pg.headOf(h)
	if err != nil {
		return lastAt{}, false, err
	}
	again, err = pg.movedSince(h, was.head, now)
	return lastAt{head: now, stamp: stamp}, again, err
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

// movedSince: the versions after head up to now taken in
// (lastCommitsSince), or rescan where the history must be scanned again:
// it had no version at the scan, has none now, or head is no longer in
// now's line (ErrNoVersion); an error where the history couldn't say.
func (pg *Pages) movedSince(h storage.History, head, now string) (rescan bool, err error) {
	switch {
	case now == head:
		return false, nil
	case head == "" || now == "":
		return true, nil
	}
	err = pg.lastCommitsSince(h, head, now)
	if errors.Is(err, storage.ErrNoVersion) {
		return true, nil
	}
	return false, err
}

// scanAgain starts the scan of the stores keys, for rq's pages (none where
// they couldn't be listed), and says whether it was done by its deadline
// (scanGave).
func (pg *Pages) scanAgain(rq *shared.Req, keys []storage.StoreKey) bool {
	lc := &pg.LastCommits
	lc.Lock()
	if files, unlisted, err := rq.PagesApart(pg.Shared); err == nil && lc.Wiki == pg.Cfg.Data {
		pg.startScan(files, unlisted, keys)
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
// stores keys, for these pages (the ones it looks for: each in its store;
// unlisted: what their listing left out); under LastCommits' lock. Until
// it is done the pages' last commits are not known (scanGave); then the
// stores' pages are as it read them (takeScans).
func (pg *Pages) startScan(pages []pagefiles.PageFile, unlisted access.Unlisted, keys []storage.StoreKey) {
	lc := &pg.LastCommits
	lc.gen++
	gen, wiki, done := lc.gen, lc.Wiki, make(chan struct{})
	want := pg.scanWants(pages, keys)
	lc.done, lc.deadline = done, time.Now().Add(history.LastCommitWait)
	hs := pg.scanHistories(want) // taken here, the wiki's own (review 6.4-C2 L2)
	go func() {
		defer close(done)
		scans := pg.scanStores(hs, want)
		lc.Lock()
		defer lc.Unlock()
		if lc.gen != gen || lc.Wiki != wiki {
			return // another wiki's (a test's), or another scan's
		}
		if lc.Pages == nil || lc.at == nil || lc.first == nil {
			lc.Pages, lc.at, lc.first = map[string]history.LastCommit{}, map[storage.StoreKey]lastAt{}, map[string]firstChange{}
		}
		pg.takeScans(scans, unlisted.FailedParts())
	}()
}

// scanWants: the pages' files a scan of the stores keys looks for, by
// store: each in the store its rel lies in, none of a store not among
// keys (every key has its set, empty too).
func (pg *Pages) scanWants(pages []pagefiles.PageFile, keys []storage.StoreKey) map[storage.StoreKey]map[string]bool {
	want := make(map[storage.StoreKey]map[string]bool, len(keys))
	for _, key := range keys {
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

// openedHistory: a store's history, or why it can't be opened.
type openedHistory struct {
	h   storage.History
	err error
}

// scanHistories: the history of each store of want, taken before the
// scan's goroutine runs, so that it reads the stores the wiki was in when
// it started.
func (pg *Pages) scanHistories(want map[storage.StoreKey]map[string]bool) map[storage.StoreKey]openedHistory {
	hs := make(map[storage.StoreKey]openedHistory, len(want))
	for key := range want {
		h, err := pg.HistoryIn(key)
		hs[key] = openedHistory{h, err}
	}
	return hs
}

// scanStores: scanLastCommits of each store of want (its history in hs)
// for its pages wanted, with each one's head and stamp, and the
// last-change table's rows of its pages whose last commit is its first
// (lastChangeRows); a store that couldn't be opened or read has its error
// and stops no other.
func (pg *Pages) scanStores(hs map[storage.StoreKey]openedHistory, want map[storage.StoreKey]map[string]bool) map[storage.StoreKey]storeScan {
	scans := make(map[storage.StoreKey]storeScan, len(want))
	for key, w := range want {
		if err := hs[key].err; err != nil {
			scans[key] = storeScan{err: err}
			continue
		}
		stamp := stampOf(hs[key].h)
		head, pages, roots, err := pg.scanLastCommits(hs[key].h, w)
		if err != nil {
			scans[key] = storeScan{err: err}
			continue
		}
		scans[key] = storeScan{at: lastAt{head: head, stamp: stamp}, pages: pages, first: pg.lastChangeRows(key, roots, pages)}
	}
	return scans
}

// scanLastCommits: the last commit of each of the pages wanted, from the
// history newest first (a version never before its children), read
// until every one of them is seen (a page never committed: to the
// history's start), within history.ScanTimeout; and the commit it is as
// of. A page whose last change in the history deleted it (a file on disk
// that git no longer has) has none; a merge is no page's last change, as
// git's log without -m gave it no files. An error where the history
// couldn't say which commit HEAD is at or couldn't be read, never pages
// without their last commits. roots: the
// pages whose last commit is the history's first (it has no parent).
func (pg *Pages) scanLastCommits(h storage.History, want map[string]bool) (head string, pages map[string]history.LastCommit, roots []string, err error) {
	pages = map[string]history.LastCommit{}
	head, err = pg.headOf(h)
	if err != nil {
		return "", nil, nil, err
	}
	if head == "" || len(want) == 0 {
		return head, pages, nil, nil // no commit yet, or no page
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
		return "", nil, nil, err
	}
	return head, pages, roots, nil
}

// lastCommitsSince takes the versions after head up to now into
// LastCommits: newest first, a page's first is its last; a page deleted
// is no longer there; a merge changes none, as git's log without -m gave
// it no files. ErrNoVersion where head is not in now's line (a reset, a
// rewrite: the scan again); another error where the history couldn't
// say, or the pages' last commits are another wiki's or not known.
func (pg *Pages) lastCommitsSince(h storage.History, head, now string) error {
	type change struct {
		history.LastCommit
		gone bool
	}
	changes := map[string]change{}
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
			changes[f.Rel] = change{last, f.How == storage.Removed}
		}
		return true
	})
	if err != nil {
		return err
	}
	lc := &pg.LastCommits
	lc.Lock()
	defer lc.Unlock()
	if lc.Wiki != pg.Cfg.Data || lc.Pages == nil {
		return errors.New("the pages' last commits are not known")
	}
	for name, c := range changes {
		if c.gone {
			delete(lc.Pages, name)
		} else {
			lc.Pages[name] = c.LastCommit
		}
	}
	return nil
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
// (.zone/last-change/<key>.json, design-6c 8: written by the format from
// the old history) keeps of each by its rel inside the store; none for a
// wiki kept whole (key "": its first commit is no format's), a page the
// table doesn't name, a table not there, or one whose Root isn't the
// repository's first commit (made again since the format: its pages'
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
		oplog.Logf("could not read who changed the pages of %s before the format (%v): search results name no one for them", key, err)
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
