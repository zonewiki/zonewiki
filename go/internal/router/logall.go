// The whole wiki's log over its stores (the router design's section 4):
// each store's Log pulled in batches and merged newest first, each
// store's own order kept.

package router

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"zonewiki/internal/storage"
)

// logAllBatch: how many versions a store is asked for first where the
// logs of several are merged; each later batch is twice the one before, at
// most logAllBatchMost, so a caller that keeps few of a long history (a
// filter that matches little) doesn't cost it a git for every 64. The most
// bounds what is held of a store at once.
const (
	logAllBatch     = 64
	logAllBatchMost = 4096
)

// LogAll: the versions of the stores ask.In reaches (in any case where
// ask.Fold) handed to see with their store (storage.LogAll), newest
// first by their time, ties by store key then id, each store's own order
// kept (a version never before its children), from after ask.Cursor, at
// most ask.Max, until see answers false. Where one store is reached and
// the cursor is none or its, one Log of that store with the ask as is:
// no batch, no merge. Over several, a store's batches are asked only
// once the merge has reached its bound (logAllMerge): a store with
// nothing newer than the rows handed out is never read past one version.
// Facts only: who sees which version is judged by the caller. A store
// that can't be opened or can't give its log, or went meanwhile (whole,
// at ask.Max too, but where see ended it), fails the whole call
// (failed: naming no store but ""), never "nothing there".
func (r *Router) LogAll(ctx context.Context, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error {
	ls, err := r.list()
	if err != nil {
		return err
	}
	ls = reachedOf(ls, ask.In, ask.Fold)
	more := true
	seen := func(v storage.VersionAt, c storage.Change) bool { more = see(v, c); return more }
	if len(ls) == 1 && (ask.Cursor.Version.IsZero() || ask.Cursor.Version.Store == ls[0].Key) {
		err = r.logOne(ctx, ls[0], ask, seen)
	} else {
		err = r.logMerged(ctx, ls, ask, seen)
	}
	if err != nil || !more {
		return err
	}
	for _, l := range ls {
		r.said.Answered(string(l.Key), askedHistory)
	}
	return r.whole(ls...)
}

// logMerged: LogAll over the stores ls, their logs merged.
func (r *Router) logMerged(ctx context.Context, ls []Listed, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error {
	var m logAllMerge
	for _, one := range ls {
		h, err := r.historyOf(one)
		if err != nil {
			return err
		}
		l := &logAllLine{key: one.Key, h: h, ask: logAllAsk(ask, one.Key)}
		if !ask.Cursor.Version.IsZero() && ask.Cursor.Version.Store != one.Key {
			l.skip = &ask.Cursor
		}
		m.add(ctx, l)
	}
	slices.SortFunc(m.waiting, func(a, b *logAllLine) int { // as logAllNewer: newer first, then by key
		return cmp.Or(b.bound.At.Compare(a.bound.At), strings.Compare(string(a.key), string(b.key)))
	})
	for n := 0; ask.Max == 0 || n < ask.Max; n++ {
		next, err := m.next(ctx)
		if err != nil {
			return r.failed(next.key, askedHistory, err)
		}
		if next == nil {
			return nil
		}
		c := next.buf[0]
		next.buf = next.buf[1:]
		if !see(storage.VersionAt{Store: next.key, ID: c.ID}, c) {
			return nil
		}
	}
	return nil
}

// logOne: LogAll of the one store l reached: its one Log, ask as is.
func (r *Router) logOne(ctx context.Context, l Listed, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error {
	h, err := r.historyOf(l)
	if err != nil {
		return err
	}
	a := logAllAsk(ask, l.Key)
	a.Max = ask.Max
	if err := h.Log(ctx, a, func(c storage.Change) bool { return see(storage.VersionAt{Store: l.Key, ID: c.ID}, c) }); err != nil {
		return r.failed(l.Key, askedHistory, err)
	}
	return nil
}

// logAllMerge: the lines of a merged log: those started (asked for a
// batch, or whose bound couldn't be read), and those waiting, sorted by
// their bound, newest first.
type logAllMerge struct {
	started, waiting []*logAllLine
}

// add: l to the merge, waiting where its bound could be read, started
// where not (asked as without a bound: fails closed), left out where its
// store's log hands out nothing it asks.
func (m *logAllMerge) add(ctx context.Context, l *logAllLine) {
	switch some, err := l.readBound(ctx); {
	case err != nil:
		m.started = append(m.started, l)
	case some:
		m.waiting = append(m.waiting, l)
	}
}

// next: the line whose next version comes first in the merge, a waiting
// line started only where its bound isn't after the started lines' next
// version; nil where all are done; an error, with the line whose store
// couldn't give its log.
func (m *logAllMerge) next(ctx context.Context) (*logAllLine, error) {
	var next *logAllLine
	pick := func(l *logAllLine) error {
		ok, err := l.fill(ctx)
		if ok && (next == nil || logAllNewer(l.at(), next.at())) {
			next = l
		}
		return err
	}
	for _, l := range m.started {
		if err := pick(l); err != nil {
			return l, err
		}
	}
	for len(m.waiting) > 0 && (next == nil || !logAllNewer(next.at(), m.waiting[0].bound)) {
		l := m.waiting[0]
		m.waiting = m.waiting[1:]
		m.started = append(m.started, l)
		if err := pick(l); err != nil {
			return l, err
		}
	}
	return next, nil
}

// logAllAsk: what LogAll asks of the store key: ask's own words, and
// Before the cursor where it is key's version.
func logAllAsk(ask storage.LogAll, key Key) storage.LogAsk {
	a := storage.LogAsk{In: ask.In, Fold: ask.Fold, Author: ask.Author, Since: ask.Since,
		Files: ask.Files, Moves: ask.Moves}
	if ask.Cursor.Version.Store == key {
		a.Before = ask.Cursor.Version.ID
	}
	return a
}

// logAllLine: one store's part of a merged log: its versions not yet
// handed out (buf), pulled a batch at a time, the next batch asked
// before the last one pulled.
type logAllLine struct {
	key Key
	h   storage.History
	// ask: its Max is the last batch's size (0 before the first).
	ask  storage.LogAsk
	buf  []storage.Change
	done bool
	// skip: the cursor of another store; the line's versions the merged
	// log had before it (those at or before it in the merge's order) are
	// passed over, up to the first after it.
	skip *storage.Cursor
	// bound: no version the line hands out comes before it in the merge
	// (readBound); nil where not read.
	bound *storage.Cursor
}

// readBound: the line's bound, the time of the first version its ask
// picks (one Log of one version, no files), with the line's key and no
// id: what the line hands out first, after the versions skip passes
// over too, is never newer. Exact, so safe where a version is dated
// ahead of the store's other marks (a clock ahead, a fetch, a reset),
// which a cheaper bound, the time .git/logs/HEAD was written, is not.
// False where the log hands out none (the line is done); an error where
// the store couldn't say, the line then asked as without a bound.
func (l *logAllLine) readBound(ctx context.Context) (bool, error) {
	a := l.ask
	a.Max, a.Files, a.Moves = 1, false, false
	var first *storage.Change
	if err := l.h.Log(ctx, a, func(c storage.Change) bool { first = &c; return false }); err != nil {
		return false, err
	}
	if first == nil {
		l.done = true
		return false, nil
	}
	l.bound = &storage.Cursor{At: first.At, Version: storage.VersionAt{Store: l.key}}
	return true, nil
}

// fill: the line has a version to hand out (buf[0]); an error where its
// store couldn't give its log.
func (l *logAllLine) fill(ctx context.Context) (bool, error) {
	for {
		for l.skip != nil && len(l.buf) > 0 {
			if logAllNewer(l.skip, l.at()) {
				l.skip = nil
				break
			}
			l.buf = l.buf[1:]
		}
		if len(l.buf) > 0 || l.done {
			return len(l.buf) > 0, nil
		}
		l.ask.Max = min(max(logAllBatch, 2*l.ask.Max), logAllBatchMost)
		n := 0
		err := l.h.Log(ctx, l.ask, func(c storage.Change) bool {
			l.buf = append(l.buf, c)
			n++
			return true
		})
		if err != nil {
			return false, err
		}
		if n < l.ask.Max {
			l.done = true
		}
		if n > 0 {
			l.ask.Before = l.buf[len(l.buf)-1].ID
		}
	}
}

// at: the line's next version as a place in the merge.
func (l *logAllLine) at() *storage.Cursor {
	return &storage.Cursor{At: l.buf[0].At, Version: storage.VersionAt{Store: l.key, ID: l.buf[0].ID}}
}

// logAllNewer: a comes before b in a merged log: newer, or as new and of
// a store key, or a version id, that sorts first.
func logAllNewer(a, b *storage.Cursor) bool {
	if !a.At.Equal(b.At) {
		return a.At.After(b.At)
	}
	if c := strings.Compare(string(a.Version.Store), string(b.Version.Store)); c != 0 {
		return c < 0
	}
	return cmp.Less(a.Version.ID, b.Version.ID)
}
