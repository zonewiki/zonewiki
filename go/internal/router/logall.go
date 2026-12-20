// The whole wiki's log over its stores (the router design's section 4):
// each store's Log pulled in batches and merged newest first, each
// store's own order kept.

package router

import (
	"cmp"
	"context"
	"strings"
	"zonewiki/internal/storage"
)

// logAllBatch: how many versions a store is asked for at a time where
// the logs of several are merged.
const logAllBatch = 64

// LogAll: the versions of the stores ask.In reaches (in any case where
// ask.Fold) handed to see with their store (storage.LogAll), newest
// first by their time, ties by store key then id, each store's own order
// kept (a version never before its children), from after ask.Cursor, at
// most ask.Max, until see answers false. Where one store is reached and
// the cursor is none or its, one Log of that store with the ask as is:
// no batch, no merge. Facts only: who sees which version is judged by
// the caller. A store that can't be opened or can't give its log fails
// the whole call (failed: naming no store but ""), never "nothing there".
func (r *Router) LogAll(ctx context.Context, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error {
	keys := r.logAllKeys(ask)
	if len(keys) == 1 && (ask.Cursor.Version.IsZero() || ask.Cursor.Version.Store == keys[0]) {
		return r.logOne(ctx, keys[0], ask, see)
	}
	lines := make([]*logAllLine, 0, len(keys))
	for _, key := range keys {
		h, err := r.HistoryOf(key)
		if err != nil {
			return err
		}
		l := &logAllLine{key: key, h: h, ask: logAllAsk(ask, key)}
		if !ask.Cursor.Version.IsZero() && ask.Cursor.Version.Store != key {
			l.skip = &ask.Cursor
		}
		lines = append(lines, l)
	}
	for n := 0; ask.Max == 0 || n < ask.Max; n++ {
		next, err := r.logAllNext(ctx, lines)
		if err != nil || next == nil {
			return err
		}
		c := next.buf[0]
		next.buf = next.buf[1:]
		if !see(storage.VersionAt{Store: next.key, ID: c.ID}, c) {
			return nil
		}
	}
	return nil
}

// logOne: LogAll of the one store key reached: its one Log, ask as is.
func (r *Router) logOne(ctx context.Context, key Key, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error {
	h, err := r.HistoryOf(key)
	if err != nil {
		return err
	}
	a := logAllAsk(ask, key)
	a.Max = ask.Max
	if err := h.Log(ctx, a, func(c storage.Change) bool { return see(storage.VersionAt{Store: key, ID: c.ID}, c) }); err != nil {
		return r.failed(key, err)
	}
	return nil
}

// logAllNext: the line whose next version comes first in the merge; nil
// where all are done; an error where a store couldn't give its log.
func (r *Router) logAllNext(ctx context.Context, lines []*logAllLine) (*logAllLine, error) {
	var next *logAllLine
	for _, l := range lines {
		ok, err := l.fill(ctx)
		if err != nil {
			return nil, r.failed(l.key, err)
		}
		if ok && (next == nil || logAllNewer(l.at(), next.at())) {
			next = l
		}
	}
	return next, nil
}

// logAllKeys: the keys of the stores ask.In reaches, in keys' order (the
// store "" always: it holds what no other does).
func (r *Router) logAllKeys(ask storage.LogAll) []Key {
	var keys []Key
	for _, key := range r.keys() {
		if key != "" {
			if _, reached := Below(folderOf(key)).Scope(ask.In, ask.Fold); !reached {
				continue
			}
		}
		keys = append(keys, key)
	}
	return keys
}

// logAllAsk: what LogAll asks of the store key: ask's own words, its
// After for key, and Before the cursor where it is key's version.
func logAllAsk(ask storage.LogAll, key Key) storage.LogAsk {
	a := storage.LogAsk{In: ask.In, Fold: ask.Fold, Author: ask.Author, Since: ask.Since,
		Files: ask.Files, Moves: ask.Moves, After: ask.After[key]}
	if ask.Cursor.Version.Store == key {
		a.Before = ask.Cursor.Version.ID
	}
	return a
}

// logAllLine: one store's part of a merged log: its versions not yet
// handed out (buf), pulled a batch at a time, the next batch asked
// before the last one pulled.
type logAllLine struct {
	key  Key
	h    storage.History
	ask  storage.LogAsk
	buf  []storage.Change
	done bool
	// skip: the cursor of another store; the line's versions the merged
	// log had before it (those at or before it in the merge's order) are
	// passed over, up to the first after it.
	skip *storage.Cursor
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
		a := l.ask
		a.Max = logAllBatch
		n := 0
		err := l.h.Log(ctx, a, func(c storage.Change) bool {
			l.buf = append(l.buf, c)
			n++
			return true
		})
		if err != nil {
			return false, err
		}
		if n < logAllBatch {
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
