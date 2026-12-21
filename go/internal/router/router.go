// The router: a wiki kept in several stores, one per space's folder,
// seen as one (design-router 1.1). A rel or slug names its store; a
// listing asks each store its scope reaches; a landing is one store's.

package router

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// Key: one of the stores a wiki is kept in, its folder in the wiki ("" the
// one store of a wiki kept whole): the prefix of every rel it holds.
type Key = storage.StoreKey

// Layout: the store a wiki rel is kept in, and the rel inside it; false
// where it is no one's. A pure function: the wiki hands in place's
// (place.StoreOf under its layout).
type Layout func(rel string) (key Key, inner string, ok bool)

// Opener: the store of key opened, holding the wiki's folder prefix, on
// rules (the wiki's, Below the prefix) and on Below(prefix)'s Hooks of
// the wiki's.
type Opener func(key Key, prefix string, rules storage.NameRules) (storage.Store, error)

// ErrStore: a listing, a size or a folder's question over several stores
// that one of them couldn't answer. Its text names no store and none of
// its cause's words (a caller may show it to someone who can't see that
// store); the cause is wrapped for errors.Is and errors.As, and logged
// with the store's key.
var ErrStore = errors.New("a part of the wiki can't be read now")

// Router: the wiki's stores, by key (keys, a test's fixed list or the
// wiki's), each opened by open on its first call and kept; one that
// couldn't be opened fails its own key's calls with why and every
// listing that reaches it (never a part of the list), tried again on the
// next call; the other keys answer. A rel in no store (layout's false, or
// a key not among keys) is not there to a read, a bad name to a write,
// and nothing to a listing. It is storage.Pages, Taken, PagePath, Files
// and Size; never a storage.History: a history is one store's
// (HistoryOf, HistoryAt).
type Router struct {
	layout Layout
	keys   func() []Key
	open   Opener
	rules  storage.NameRules

	// unmade: the folder of a store the wiki lists that isn't made yet
	// (WithUnmade); nil: such a key is no one's, as any not among keys.
	unmade Unmade
	// way: the way to a store's folder judged before every call handed
	// to it (WithWay); nil: no way to judge (a test's stores).
	way Way
	// keeps: the files a store keeps for itself, which hold nothing of
	// its space (WithKeeps); nil: every file holds something.
	keeps Keeps

	mu     sync.Mutex
	opened map[Key]Entry
	closed bool // Close: no store opened again (ErrClosed)
}

// ErrClosed: a call to a router after its Close: it opens no store
// again, and every call that would ask one fails with this.
var ErrClosed = errors.New("the wiki's stores are closed")

// folderOf: the folder of the store key in the wiki ("" for the store
// ""): the prefix of every rel it holds. The one place the router turns
// a key into its folder; place.StoreFolder's mapping, which the store's
// repositories use (the router may not import place; the store's test
// pins the two together).
func folderOf(key Key) string { return string(key) }

// Entry: an opened store of the router.
type Entry struct {
	Key    Key
	Prefix string        // "" or the space's folder
	Raw    storage.Store // as opened: the names below Prefix
	// Store: Raw with the wiki's names (under); Raw itself for Prefix "".
	Store storage.Store
	// Rels: how Raw's names differ from the wiki's, for a landing made
	// through Raw itself (a store made ready for one landing, a landing
	// of files on disk).
	Rels Rels
}

// Rels: how the names of a store that holds the wiki's folder differ
// from the wiki's (Below's); the zero Rels, the store ""'s, changes
// nothing: its store is handed out as it is.
type Rels struct{ n *Names }

// RelsOf: the Rels of the store key, whose folder in the wiki is its
// prefix (the zero Rels for the store "").
func RelsOf(key Key) Rels {
	if key == "" {
		return Rels{}
	}
	n := Below(folderOf(key))
	return Rels{&n}
}

// Store: st, a store of the entry's (its Raw made ready for one
// landing), seen with the wiki's names (under); st itself for the store "".
func (r Rels) Store(st storage.Store) storage.Store {
	if r.n == nil {
		return st
	}
	return Renamed(st, *r.n)
}

// Hooks: h, as the entry's store is to call it: told of each landing in
// the wiki's names; h itself for the store "".
func (r Rels) Hooks(h storage.Hooks) storage.Hooks {
	if r.n == nil {
		return h
	}
	return r.n.Hooks(h)
}

// Inner: the store's rel of the wiki rel rel; false where rel isn't the
// store's.
func (r Rels) Inner(rel string) (string, bool) {
	if r.n == nil {
		return rel, true
	}
	return r.n.Inner(rel)
}

// Out: d, what the store says it landed, in the wiki's names.
func (r Rels) Out(d storage.Landed) storage.Landed {
	if r.n == nil {
		return d
	}
	return r.n.landed(d)
}

// New: the router over the stores keys names, a rel's store told by
// layout, each opened by open on rules.Below of its folder.
func New(layout Layout, keys func() []Key, open Opener, rules storage.NameRules) *Router {
	return &Router{layout: layout, keys: keys, open: open, rules: rules, opened: map[Key]Entry{}}
}

// Unmade: the folder the store key would have, which keys lacks: one
// the wiki lists that its first write makes, nothing at its place yet;
// an error where it is no such store (storage.ErrNotExist: not listed)
// or that can't be told. It makes nothing.
type Unmade func(key Key) (root string, err error)

// WithUnmade: r, its PagePath answering for a store not made yet by
// unmade's folder (the pages' router alone: a name there is the first
// write's to make); set before r is handed out.
func (r *Router) WithUnmade(unmade Unmade) *Router {
	r.unmade = unmade
	return r
}

// Way: nil where the way to the store key's folder may be taken now; an
// error where it can't (a link on it: no store is reached through one),
// never storage.ErrNotExist. It follows and changes nothing.
type Way func(key Key) error

// WithWay: r, its Store judging the way to a store's folder by way
// before every call, a store opened earlier too; set before r is handed
// out.
func (r *Router) WithWay(way Way) *Router {
	r.way = way
	return r
}

// Keeps: the wiki's rel is a file the store holding it keeps for
// itself, no content of its space (the wiki hands in place.StoreKeeps
// under its layout). A pure function.
type Keeps func(rel string) bool

// WithKeeps: r, its listing above the stores (Folders) counting no file
// keeps names as something a store holds; set before r is handed out.
func (r *Router) WithKeeps(keeps Keeps) *Router {
	r.keeps = keeps
	return r
}

// joinKey: the wiki's rel of the rel inner inside the store key.
func joinKey(key Key, inner string) string {
	if key == "" {
		return inner
	}
	return folderOf(key) + "/" + inner
}

// Keys: the stores the wiki is kept in, as keys names them now.
func (r *Router) Keys() []Key { return r.keys() }

// Rules: the name rules the router opens its stores on, for a router
// opened again on the same (a store made on its first write).
func (r *Router) Rules() storage.NameRules { return r.rules }

// Store: the store of key, opened now if it wasn't; an error naming key
// where it can't be, or isn't one of the wiki's, or where the way to its
// folder is refused (Way, asked each call without r.mu, before an opened
// store answers, which stays opened: the way may be put right again);
// ErrClosed after Close.
func (r *Router) Store(key Key) (Entry, error) {
	if !slices.Contains(r.keys(), key) {
		return Entry{}, fmt.Errorf("%q is none of the wiki's stores: %w", key, storage.ErrNotExist)
	}
	if r.way != nil {
		if err := r.way(key); err != nil {
			return Entry{}, fmt.Errorf("the store of %q couldn't be opened: %w", key, reachable(err))
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Entry{}, ErrClosed
	}
	if e, ok := r.opened[key]; ok {
		return e, nil
	}
	prefix := folderOf(key)
	raw, err := r.open(key, prefix, r.rules.Below(prefix))
	switch {
	case err != nil && key == "":
		return Entry{}, fmt.Errorf("the pages' store couldn't be opened: %w", reachable(err)) // as before the router
	case err != nil:
		return Entry{}, fmt.Errorf("the store of %q couldn't be opened: %w", key, reachable(err))
	}
	e := Entry{Key: key, Prefix: prefix, Raw: raw, Store: under(prefix, raw), Rels: RelsOf(key)}
	r.opened[key] = e
	return e, nil
}

// Close: every store opened closed where it holds something open
// (io.Closer), and forgotten; the first error. The router is closed for
// good: a later call opens no store but fails (ErrClosed).
func (r *Router) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	var first error
	for key, e := range r.opened {
		if c, ok := e.Raw.(io.Closer); ok {
			if err := c.Close(); err != nil && first == nil {
				first = fmt.Errorf("the store of %q couldn't be closed: %w", key, err)
			}
		}
		delete(r.opened, key)
	}
	return first
}

// keyOf: the store rel is kept in; false where it is no one's.
func (r *Router) keyOf(rel string) (Key, bool) {
	key, _, ok := r.layout(rel)
	return key, ok && slices.Contains(r.keys(), key)
}

// storeOf: the store rel is kept in, with the wiki's names; false where
// rel is no one's; an error where its store can't be opened, or where
// its store isn't made and its place can't be told empty (unmadeRead).
func (r *Router) storeOf(ctx context.Context, rel string) (storage.Store, bool, error) {
	key, ok := r.keyOf(rel)
	if !ok {
		return nil, false, r.unmadeRead(ctx, rel)
	}
	e, err := r.Store(key)
	return e.Store, true, err
}

// HistoryOf: the history of the store key, its rels the wiki's; an
// error naming key where it is none of the wiki's, and where it can't
// be opened one naming no store (failed: the cause logged, as it can
// hold the store's path), but the one of a wiki kept whole.
func (r *Router) HistoryOf(key Key) (storage.History, error) {
	e, err := r.Store(key)
	switch {
	case err != nil && slices.Contains(r.keys(), key):
		return nil, r.failed(key, err)
	case err != nil:
		return nil, err
	}
	return e.Store, nil
}

// HistoryAt: the store rel is kept in and its history; storage.ErrNotExist
// where rel is no one's.
func (r *Router) HistoryAt(rel string) (Key, storage.History, error) {
	key, ok := r.keyOf(rel)
	if !ok {
		return "", nil, storage.ErrNotExist
	}
	h, err := r.HistoryOf(key)
	return key, h, err
}

// EachHistory: ask of the history of each store ask.In reaches (in
// keys' order, its rels the wiki's), its folders compared in any case
// where ask.Fold (as a store's Log reads them), each to answer its part
// of ask; the first error ends it, the whole call's (failed: naming no
// store but "").
func (r *Router) EachHistory(ask storage.LogAsk, each func(key Key, h storage.History) error) error {
	for _, key := range r.keys() {
		if key != "" {
			if _, reached := Below(folderOf(key)).Scope(ask.In, ask.Fold); !reached {
				continue
			}
		}
		e, err := r.Store(key)
		if err == nil {
			err = each(key, e.Store)
		}
		if err != nil {
			return r.failed(key, err)
		}
	}
	return nil
}

// Version: the version text names (storage.ParseVersionAt) and its
// store's history, where its store is one of the wiki's (a bare id: the
// store "" of a wiki kept whole, none where there are several) and the
// id is written as that store names its versions (storage.VersionForm).
// Of the form alone: whether the store has it, its ErrNoVersion says.
// False for anything else, a store that can't be opened too, alike, so
// an unknown store reads as an unknown version; no other store is asked.
func (r *Router) Version(text string) (storage.VersionAt, storage.History, bool) {
	v, ok := storage.ParseVersionAt(text)
	if !ok || !slices.Contains(r.keys(), v.Store) {
		return storage.VersionAt{}, nil, false
	}
	h, err := r.HistoryOf(v.Store)
	if err != nil || !storage.VersionForm(h, string(v.ID)) {
		return storage.VersionAt{}, nil, false
	}
	return v, h, true
}

// For: the one store every rel of l lies in (its Writes' Rel and From,
// its Expects', its Also); storage.ErrAcrossStores where they lie in two,
// naming both and a rel of each; storage.ErrBadName for a rel in no
// store, or a landing that names none. It writes nothing.
func (r *Router) For(l storage.Landing) (Key, error) {
	var rels []string
	for _, w := range l.Writes {
		rels = append(rels, w.Rel)
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	for _, e := range l.Expect {
		rels = append(rels, e.Rel)
	}
	rels = append(rels, l.Also...)
	if len(rels) == 0 {
		return "", fmt.Errorf("a change that names no file: %w", storage.ErrBadName)
	}
	var key Key
	var keyRel string
	for _, rel := range rels {
		k, ok := r.keyOf(rel)
		switch {
		case !ok:
			return "", fmt.Errorf("%q is in none of the wiki's stores: %w", rel, storage.ErrBadName)
		case keyRel == "":
			key, keyRel = k, rel
		case k != key:
			return "", fmt.Errorf("%q is in the store %q, %q in %q: %w", keyRel, key, rel, k, storage.ErrAcrossStores)
		}
	}
	return key, nil
}

// Read: the page slug from its store; storage.ErrNotExist where it is no one's.
func (r *Router) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	st, ok, err := r.storeOf(ctx, slug)
	switch {
	case err != nil:
		return "", storage.Stamp{}, err
	case !ok:
		return "", storage.Stamp{}, storage.ErrNotExist
	}
	return st.Read(ctx, slug)
}

// Stat: the page slug from its store; storage.ErrNotExist where it is no one's.
func (r *Router) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	st, ok, err := r.storeOf(ctx, slug)
	switch {
	case err != nil:
		return storage.PageInfo{}, err
	case !ok:
		return storage.PageInfo{}, storage.ErrNotExist
	}
	return st.Stat(ctx, slug)
}

// PagePath: the file of the page slug in its store (the store's own
// PagePath, of slug's name there), or in a store not made yet
// (unmadePath); storage.ErrNotExist where slug is no one's,
// storage.ErrNoFile where its store keeps no page as a file.
func (r *Router) PagePath(ctx context.Context, slug string) (string, error) {
	key, inner, ok := r.layout(slug)
	switch {
	case !ok:
		return "", storage.ErrNotExist
	case !slices.Contains(r.keys(), key):
		return r.unmadePath(ctx, key, inner)
	}
	e, err := r.Store(key)
	if err != nil {
		return "", err
	}
	p, ok := e.Raw.(interface {
		PagePath(ctx context.Context, slug string) (string, error)
	})
	if !ok {
		return "", storage.ErrNoFile
	}
	return p.PagePath(ctx, inner)
}

// unmadePath: the file of the page inner in the store key, which keys
// lacks, where unmade names its folder: there or not, as a made git
// store's PagePath gives it (the name rules below key pass inner, as its
// judge asks). storage.ErrNotExist without unmade and for a name the
// rules refuse; ErrClosed after Close (a store made since closes the
// router, which mustn't say "not made" for it); unmade's error. unmade
// is asked without r.mu.
func (r *Router) unmadePath(ctx context.Context, key Key, inner string) (string, error) {
	if r.unmade == nil {
		return "", storage.ErrNotExist
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if r.isClosed() {
		return "", ErrClosed
	}
	if !r.rules.Below(folderOf(key)).PageOK(inner) {
		return "", fmt.Errorf("%q: %w", inner, storage.ErrNotExist)
	}
	root, err := r.unmade(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.FromSlash(inner)+".md"), nil
}

// unmadeRead: why a read of rel, in no store of keys, isn't "nothing
// there" (nil where it is): where the layout names its store and unmade
// is set, unmade's error but its storage.ErrNotExist (no list names
// the store): something at the store's place, or a registry that can't
// judge, so a write resting on the read (an upload's) never writes over
// a file put there by hand once the first write makes the store;
// ErrClosed after Close; ctx's error. unmade is asked without r.mu.
func (r *Router) unmadeRead(ctx context.Context, rel string) error {
	key, _, ok := r.layout(rel)
	switch {
	case !ok || r.unmade == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case r.isClosed():
		return ErrClosed
	}
	if _, err := r.unmade(key); err != nil && !errors.Is(err, storage.ErrNotExist) {
		return err
	}
	return nil
}

// isClosed: Close was called (read under r.mu).
func (r *Router) isClosed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}

// Names: the page names within in of every store it reaches.
func (r *Router) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	return r.fanOut(in, func(e Entry, more *bool) error {
		return e.Store.Names(ctx, in, func(slug string) bool { *more = see(slug); return *more })
	})
}

// List: the pages within in of every store it reaches.
func (r *Router) List(ctx context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	return r.fanOut(in, func(e Entry, more *bool) error {
		return e.Store.List(ctx, in, func(p storage.PageInfo) bool { *more = see(p); return *more })
	})
}

// Texts: the pages and their texts within in of every store it reaches.
func (r *Router) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	return r.fanOut(in, func(e Entry, more *bool) error {
		return e.Store.Texts(ctx, in, func(p storage.PageInfo, text string) bool { *more = see(p, text); return *more })
	})
}

// Grep: the lines of the pages in ask.In matching ask.Pattern
// (storage.Grepper) of every store ask.In reaches, asked in keys' order
// under one storage.GrepTimeout: each store's own grep given its part of
// the scope, its hits in the wiki's names (renamed's Grep), all of them
// by slug, then line, as Grepper's (keys' order isn't: main-x/a comes
// before main/a). A store whose
// Raw has no grep of its own fails the whole (errNoGrep), never Go's
// regexp beside another store's grep in one answer: the wiki hands a
// router of such stores out without its grep. Any store's error is the
// whole's (fanOut's failed), no hits; their skips joined, with the hits
// of what could be read.
func (r *Router) Grep(ctx context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	ctx, cancel := context.WithTimeout(ctx, storage.GrepTimeout)
	defer cancel()
	var hits []storage.GrepHit
	err := r.fanOut(ask.In, func(e Entry, _ *bool) error {
		if _, ok := storage.GrepperOf(e.Raw); !ok {
			return errNoGrep
		}
		// Store: Raw itself (the store "") or renamed over it, a Grepper.
		g, ok := storage.GrepperOf(e.Store)
		if !ok {
			return errNoGrep
		}
		found, err := g.Grep(ctx, ask)
		hits = append(hits, found...)
		return err
	})
	if err != nil && !storage.OnlySkipped(err) {
		return nil, err
	}
	slices.SortStableFunc(hits, func(a, b storage.GrepHit) int {
		return cmp.Or(strings.Compare(a.Slug, b.Slug), cmp.Compare(a.Number, b.Number))
	})
	return hits, err
}

// errNoGrep: a store asked to grep that has no grep of its own (Grep).
var errNoGrep = errors.New("the store has no grep of its own")

// fanOut: ask of each store in reaches, in keys' order, until one's
// see answered false (more): their skips joined (storage.Skipped, each
// without the store's name, its entries the wiki's rels; the store ""'s
// error as it is); any other error, or a store that can't be opened, the
// whole call's (failed).
func (r *Router) fanOut(in storage.Scope, ask func(e Entry, more *bool) error) error {
	more := true
	var skips []error
	for _, key := range r.keys() {
		if !more {
			break
		}
		if key != "" {
			if _, reached := Below(folderOf(key)).Scope(in, false); !reached {
				continue
			}
		}
		e, err := r.Store(key)
		if err == nil {
			err = ask(e, &more)
		}
		if err == nil {
			continue
		}
		sk, ok := storage.SkippedOf(err)
		switch {
		case !ok:
			return r.failed(key, err)
		case key == "":
			skips = append(skips, err)
		default:
			skips = append(skips, sk)
		}
	}
	if len(skips) == 1 {
		return skips[0]
	}
	return errors.Join(skips...)
}

// failed: err, the store key's in a question over several stores,
// logged with key and handed back as ErrStore (storeError); the store
// ""'s as it is: the one store of a wiki kept whole names no space, and
// its errors stay what they were before the router.
func (r *Router) failed(key Key, err error) error {
	if key == "" {
		return err
	}
	oplog.Logf("the store of %q couldn't answer: %v", key, err)
	return &storeError{err}
}

// storeError: a store's error in a question over several: ErrStore's
// words alone, the cause wrapped.
type storeError struct{ cause error }

// Error: ErrStore's text, naming no store and no word of the cause.
func (e *storeError) Error() string { return ErrStore.Error() }

// Unwrap: ErrStore and the cause, for errors.Is and errors.As; the
// cause only if it isn't storage.ErrNotExist, which over several stores
// would read as "nothing there" (fails closed; the log keeps it).
func (e *storeError) Unwrap() []error {
	if errors.Is(e.cause, storage.ErrNotExist) {
		return []error{ErrStore}
	}
	return []error{ErrStore, e.cause}
}

// reachable: err to wrap for errors.Is and errors.As, unless it is
// storage.ErrNotExist: a store's folder not there must not read as "no
// page"; then only its words.
func reachable(err error) error {
	if errors.Is(err, storage.ErrNotExist) {
		return errors.New(err.Error())
	}
	return err
}

// Folders: the folders directly in under holding something: its store's
// where under is a store's folder or below one; else from the keys, the
// next folder toward each store's, where that store holds something
// ("" → "main", "dev", "~"; "~" → each user's; "~/alice" → her
// spaces'). A store that can't say fails the whole (failed).
func (r *Router) Folders(ctx context.Context, under string) ([]string, error) {
	if key, ok := r.folderKey(under); ok {
		e, err := r.Store(key)
		if err != nil {
			return nil, err
		}
		return e.Store.Folders(ctx, under)
	}
	var out []string
	for _, key := range r.keys() {
		next, ok := nextToward(under, folderOf(key))
		if !ok || slices.Contains(out, next) {
			continue
		}
		holds, err := r.holds(ctx, key)
		if err != nil {
			return nil, r.failed(key, err)
		}
		if holds {
			out = append(out, next)
		}
	}
	return out, nil
}

// folderKey: the store whose folder is folder or holds it; false where
// folder lies above every store's, or beside them.
func (r *Router) folderKey(folder string) (Key, bool) {
	for _, key := range r.keys() {
		k := folderOf(key)
		if k == "" || folder == k || strings.HasPrefix(folder, k+"/") {
			return key, true
		}
	}
	return "", false
}

// nextToward: the folder directly in under on the way to the folder
// key, a store's ("" none, the top), where key lies below under.
func nextToward(under, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	rest := key
	if under != "" {
		var ok bool
		if rest, ok = strings.CutPrefix(key, under+"/"); !ok {
			return "", false
		}
	}
	first, _, _ := strings.Cut(rest, "/")
	if under == "" {
		return first, true
	}
	return under + "/" + first, true
}

// holds: the store key holds a page or a file somewhere (a folder below
// its top that holds one, a file at its top, or a task file, which lies
// in a _tasks folder no page folder's rule takes: a removed private
// space with its tasks alone still holds them); an error where it can't
// say, never false then. A file at its top that the store keeps for
// itself (WithKeeps: a space's store's .gitignore, made with its
// history) is none.
func (r *Router) holds(ctx context.Context, key Key) (bool, error) {
	e, err := r.Store(key)
	if err != nil {
		return false, err
	}
	folders, err := e.Raw.Folders(ctx, "")
	if err != nil || len(folders) > 0 {
		return err == nil, err
	}
	files, err := e.Raw.Files().List(ctx, "")
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(files, func(f storage.FileInfo) bool { return r.keeps == nil || !r.keeps(joinKey(key, f.Rel)) }) {
		return true, nil
	}
	tasks := false
	err = e.Raw.Files().Entries(ctx, storage.Whole(), func(en storage.Entry) bool {
		tasks = en.Kind == storage.KindTask
		return !tasks
	})
	return tasks && err == nil, err
}

// Taken: something lies at rel or below it under a name equal to rel's
// in any case (storage.Store's Taken): where rel is a store's folder or
// above one (each part compared with strings.EqualFold), that store's
// folder; below one, that store's answer. Any store's error is the
// error (failed), never false; a rel no store's folder is like, nothing.
// The store "" holds every rel: its answer as it is.
func (r *Router) Taken(ctx context.Context, rel string) (bool, error) {
	if slices.Contains(r.keys(), "") {
		e, err := r.Store("")
		if err != nil {
			return false, err
		}
		return e.Raw.Taken(ctx, rel)
	}
	if !storage.CleanRel(rel) {
		return false, fmt.Errorf("%q: %w", rel, storage.ErrBadName)
	}
	parts := strings.Split(rel, "/")
	var first error
	for _, key := range r.keys() {
		kp := strings.Split(folderOf(key), "/")
		switch {
		case len(parts) <= len(kp) && foldedLead(parts, kp):
			return true, nil // the store's folder lies at rel or below it
		case len(parts) <= len(kp) || !foldedLead(kp, parts):
			continue
		}
		e, err := r.Store(key)
		taken := false
		if err == nil {
			inner := strings.Join(parts[len(kp):], "/")
			taken, err = e.Raw.Taken(ctx, inner)
		}
		switch {
		case err != nil && first == nil:
			first = r.failed(key, err)
		case taken:
			return true, nil
		}
	}
	return false, first
}

// foldedLead: lead's parts lead all's, compared in any case.
func foldedLead(lead, all []string) bool {
	for i, p := range lead {
		if !strings.EqualFold(p, all[i]) {
			return false
		}
	}
	return true
}

// Size: the bytes every store's content holds now, summed; any store's
// error is the error (failed), never a smaller figure.
func (r *Router) Size(ctx context.Context) (int64, error) {
	var sum int64
	for _, key := range r.keys() {
		e, err := r.Store(key)
		var n int64
		if err == nil {
			n, err = e.Store.Size(ctx)
		}
		if err != nil {
			return 0, r.failed(key, err)
		}
		sum += n
	}
	return sum, nil
}

// Files: the stores' files, by the wiki's rels.
func (r *Router) Files() storage.Files { return routerFiles{r} }

// routerFiles: the router's Files.
type routerFiles struct{ r *Router }

// Open: the file rel in its store; storage.ErrNotExist where rel is no one's.
func (f routerFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	st, ok, err := f.r.storeOf(ctx, rel)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, storage.ErrNotExist
	}
	return st.Files().Open(ctx, rel)
}

// Stat: the file rel in its store; storage.ErrNotExist where rel is no one's.
func (f routerFiles) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	st, ok, err := f.r.storeOf(ctx, rel)
	switch {
	case err != nil:
		return storage.FileInfo{}, err
	case !ok:
		return storage.FileInfo{}, storage.ErrNotExist
	}
	return st.Files().Stat(ctx, rel)
}

// List: the files directly in folder, its store's; none where folder lies
// above every store's folder, or beside them (no one's file lies there).
func (f routerFiles) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	key, ok := f.r.folderKey(folder)
	if !ok {
		return nil, nil
	}
	e, err := f.r.Store(key)
	if err != nil {
		return nil, err
	}
	return e.Store.Files().List(ctx, folder)
}

// Entries: the entries within in of every store it reaches.
func (f routerFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	return f.r.fanOut(in, func(at Entry, more *bool) error {
		return at.Store.Files().Entries(ctx, in, func(e storage.Entry) bool { *more = see(e); return *more })
	})
}
