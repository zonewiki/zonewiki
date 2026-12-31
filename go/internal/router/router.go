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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"zonewiki/internal/clientregex"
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

// ErrGone: a store of the wiki that a call was to ask, or asked, isn't
// one of its stores any more, or left and came back meanwhile (a space
// moved, ended or made private): what the call has may lack its part.
// Never storage.ErrNotExist, and its text names no store.
var ErrGone = errors.New("a store of the wiki went while it was asked")

// Listed: a store as the wiki lists it now: its key, and the mark it
// got when it entered the list, another each time it enters, so a store
// that left and came back isn't taken for the one before. Closed: the wiki
// has its space, but it is none of its stores now (Way says why): what asks
// that store, or lists it with others, fails with why; what is asked of the
// stores together leaves it out (Keys, Marks, Folders above the stores, Size).
type Listed struct {
	Key    Key
	Mark   uint64
	Closed bool
}

// Stores: how the router asks for the wiki's stores as they are now; an
// error where they can't be told: every call fails with it then, never as
// over no stores.
type Stores struct {
	// All: every store, keys and marks read together, a list nobody
	// changes after.
	All func() ([]Listed, error)
	// One: the store key as All has it (the first of that key), without
	// making the list, as it is asked before each store of a listing;
	// false where All hasn't it, All's error where that fails.
	One func(key Key) (Listed, bool, error)
}

// Fixed: the stores keys names, the same for the router's life: a
// question over the stores of one moment, a test's.
func Fixed(keys ...Key) Stores {
	ls := make([]Listed, len(keys))
	for i, key := range keys {
		ls[i].Key = key
	}
	return Stores{
		All: func() ([]Listed, error) { return ls, nil },
		One: func(key Key) (Listed, bool, error) {
			l, ok := listedAs(ls, key)
			return l, ok, nil
		},
	}
}

// Router: the wiki's stores, by key, each opened by open on its first
// call and kept; one that couldn't be opened fails its own key's calls
// with why and every listing that reaches it (never a part of the list),
// tried again on the next call; the other keys answer. The list of them
// (stores) may change while the router lives: a call works on the list
// as it began (list), and one that reaches a store gone from it since
// fails (ErrGone). A store that left and came back (its mark) is opened
// anew, the one opened before only dropped, not closed: it may still be
// asked, and the git store holds nothing open. So a wiki whose list
// changes must have no store that does (an io.Closer), as such a one is
// closed by Close alone. A rel in no store (layout's false, or a key not
// listed) is not there to a read, a bad name to a write, and nothing to a
// listing, but where the wiki says otherwise (Absent). It is storage.Pages, Taken, PagePath, Files and Size; never a
// storage.History: a history is one store's (HistoryOf, HistoryAt).
type Router struct {
	layout Layout
	stores Stores // read by list and one alone
	open   Opener
	rules  storage.NameRules

	// absent: why a store that isn't listed isn't simply not there
	// (WithAbsent); nil: any such key is no one's.
	absent Absent
	// way: the way to a store's folder judged before every call handed
	// to it (WithWay); nil: no way to judge (a test's stores).
	way Way
	// keeps: the files a store keeps for itself, which hold nothing of
	// its space (WithKeeps); nil: every file holds something.
	keeps Keeps

	said oplog.Said // the stores that couldn't answer, as the log has them (failed)

	mu     sync.Mutex
	opened map[Key]Entry
	closed bool // Close: no store opened again (ErrClosed)
	// frozen: the list as Close found it, which a closed router keeps:
	// its stores answer ErrClosed, never "none".
	frozen atomic.Pointer[frozenList]
}

// frozenList: what a closed router's list answers.
type frozenList struct {
	stores []Listed
	err    error
}

// ErrNotMade: why a store that isn't listed is no one's all the same
// (Absent): the wiki has its space, and nothing was ever in it. A read
// there is "not there", a write refused with it.
var ErrNotMade = errors.New("the store isn't made yet")

// ErrNotOurs: why a closed store (Listed) can't be asked, where that is
// known to hide nothing of the wiki's: something else lies at its place, and
// it never had a repository. A question of the whole wiki's history leaves
// such a one out (EachHistory).
var ErrNotOurs = errors.New("no history of this wiki lies there")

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

	mark uint64 // its Listed's as it was opened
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

// New: the router over stores, a rel's store told by layout, each
// opened by open on rules.Below of its folder. stores is asked in every
// call, without r.mu but for its own lock.
func New(layout Layout, stores Stores, open Opener, rules storage.NameRules) *Router {
	return &Router{layout: layout, stores: stores, open: open, rules: rules, opened: map[Key]Entry{}}
}

// Absent: why the store key, which isn't listed, isn't simply not there:
// ErrNotMade where the wiki has its space and nothing was ever in it, any
// other error where that can't be told; nil where it is no one's. It makes
// nothing.
type Absent func(key Key) error

// WithAbsent: r, asking absent of each store named that isn't listed; set
// before r is handed out.
func (r *Router) WithAbsent(absent Absent) *Router {
	r.absent = absent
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

// list: the stores as they are now (stores), or as Close found them; an
// error where they can't be told, never one that reads as "not there".
// The one reader of the whole list: a call reads it once, as it begins, and
// again only to see whether the stores it asked are still listed (whole) or
// one was made meanwhile (storeOf, PagePath); before each store it asks for
// that one alone (one). The list now is read before the
// frozen one, so a list changed after Close is never taken for the
// router's. A page moved while a listing runs, from a store it has not
// asked yet into one made since, is in neither part and no error says so,
// as with a move between two stores listed all along.
func (r *Router) list() ([]Listed, error) {
	ls, err := r.stores.All()
	if f := r.frozen.Load(); f != nil {
		ls, err = f.stores, f.err
	}
	if err != nil {
		return nil, reachable(err)
	}
	return ls, nil
}

// one: the store key as list has it now, the list not made for it; false
// where it isn't there, list's error where that can't be told.
func (r *Router) one(key Key) (Listed, bool, error) {
	l, ok, err := r.stores.One(key)
	if f := r.frozen.Load(); f != nil {
		l, ok = listedAs(f.stores, key)
		err = f.err
	}
	if err != nil {
		return Listed{}, false, reachable(err)
	}
	return l, ok, nil
}

// notClosed: ls without the closed ones.
func notClosed(ls []Listed) []Listed {
	return slices.DeleteFunc(slices.Clone(ls), func(l Listed) bool { return l.Closed })
}

// Keys: the stores the wiki is kept in now, no closed one; where that can't be told, the
// one key "", whose every call fails with why: never none, which would
// read as an empty wiki.
func (r *Router) Keys() []Key {
	ls, err := r.list()
	if err != nil {
		return []Key{""}
	}
	keys := []Key{}
	for _, l := range notClosed(ls) {
		keys = append(keys, l.Key)
	}
	return keys
}

// Marks: each store of Keys with its mark (Listed), for
// who keeps something of a store: under another mark it is another store.
// An error where they can't be told, which says nothing of any store.
func (r *Router) Marks() (map[Key]uint64, error) {
	ls, err := r.list()
	if err != nil {
		return nil, err
	}
	marks := make(map[Key]uint64, len(ls))
	for _, l := range notClosed(ls) {
		marks[l.Key] = l.Mark
	}
	return marks, nil
}

// listedAs: the store key in ls; false where it isn't there.
func listedAs(ls []Listed, key Key) (Listed, bool) {
	i := slices.IndexFunc(ls, func(l Listed) bool { return l.Key == key })
	if i < 0 {
		return Listed{}, false
	}
	return ls[i], true
}

// reachedOf: the stores of ls that hold names in reaches (compared in
// any case where fold), in ls' order; the store "" always: it holds what
// no other does. Which one is asked in full (Below, which checks the scope
// again for each) only where in's folders are near it: each user's own part
// of a question asked of all of them looks through every store.
func reachedOf(ls []Listed, in storage.Scope, fold bool) []Listed {
	if fold {
		in = in.Folded()
	}
	pres := in.Prefixes()
	if in.Valid(storage.NameRules{}, storage.AnyFile) != nil {
		pres = []string{""} // refused: every store's to say
	}
	var out []Listed
	for _, l := range ls {
		if l.Key != "" {
			at := folderOf(l.Key) + "/"
			if fold {
				at = storage.FoldRel(at)
			}
			if !slices.ContainsFunc(pres, func(pre string) bool { return strings.HasPrefix(at, pre) || strings.HasPrefix(pre, at) }) {
				continue
			}
			if _, reached := Below(folderOf(l.Key)).Scope(in, fold); !reached {
				continue
			}
		}
		out = append(out, l)
	}
	return out
}

// gone: ErrGone where l, from a call's list, isn't listed any more or
// entered again since (its mark); the list's error.
func (r *Router) gone(l Listed) error {
	now, ok, err := r.one(l.Key)
	if err == nil && (!ok || now != l) {
		err = ErrGone
	}
	return err
}

// goneOf: gone of all of asked, in one reading of the list, with the key
// of the first that went.
func (r *Router) goneOf(asked []Listed) (Key, error) {
	switch len(asked) {
	case 0:
		return "", nil
	case 1:
		return asked[0].Key, r.gone(asked[0])
	}
	ls, err := r.list()
	if err != nil {
		return asked[0].Key, err
	}
	now := make(map[Listed]bool, len(ls))
	for _, l := range ls {
		now[l] = true
	}
	for _, l := range asked {
		if !now[l] {
			return l.Key, ErrGone
		}
	}
	return "", nil
}

// whole: nil where every store asked is listed as it was when the call
// began, the way to its folder right still (wayTo): the check at the end of each call that could answer empty, none,
// false or a sum, as a store whose folder goes under a walk reads as
// empty, not as an error; else the call's error (failed). Not asked where
// the caller ended the walk itself: it has its answer.
func (r *Router) whole(asked ...Listed) error {
	key, err := r.goneOf(asked)
	if err != nil {
		return r.failed(key, askedList, err)
	}
	for _, l := range asked {
		if err := r.wayTo(l.Key); err != nil {
			return r.failed(l.Key, askedList, err)
		}
	}
	return nil
}

// wayTo: why the store key can't be reached now (Way), never "not there".
func (r *Router) wayTo(key Key) error {
	if r.way == nil {
		return nil
	}
	if err := r.way(key); err != nil {
		return fmt.Errorf("the store of %q couldn't be opened: %w", key, reachable(err))
	}
	return nil
}

// notThere: err, a store's answer for rel; where it says "not there", the
// way to that store asked once more (wayTo), as its folder may have gone
// since the call began: then why, never "not there".
func (r *Router) notThere(rel string, err error) error {
	if !errors.Is(err, storage.ErrNotExist) {
		return err
	}
	if key, _, ok := r.layout(rel); ok {
		if why := r.wayTo(key); why != nil {
			return why
		}
	}
	return err
}

// Store: the store of key, opened now if it wasn't; an error naming key
// where it can't be, or isn't one of the wiki's, or where the way to its
// folder is refused (Way, asked each call without r.mu, before an opened
// store answers, which stays opened: the way may be put right again);
// ErrClosed after Close.
func (r *Router) Store(key Key) (Entry, error) {
	l, err := r.listed(key)
	if err != nil {
		return Entry{}, err
	}
	return r.entry(l)
}

// listed: the store key as listed now; an error naming key
// (storage.ErrNotExist) where it isn't, the list's where it can't be told.
func (r *Router) listed(key Key) (Listed, error) {
	ls, err := r.list()
	if err != nil {
		return Listed{}, err
	}
	l, ok := listedAs(ls, key)
	if !ok {
		return Listed{}, fmt.Errorf("%q is none of the wiki's stores: %w", key, storage.ErrNotExist)
	}
	return l, nil
}

// entry: the store l, from a call's list, as Store gives it; ErrGone
// where it isn't listed so any more.
func (r *Router) entry(l Listed) (Entry, error) {
	if err := r.gone(l); err != nil {
		return Entry{}, err
	}
	key := l.Key
	if err := r.wayTo(key); err != nil {
		return Entry{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Entry{}, ErrClosed
	}
	if e, ok := r.opened[key]; ok && e.mark == l.Mark {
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
	e := Entry{Key: key, Prefix: prefix, Raw: raw, Store: under(prefix, raw), Rels: RelsOf(key), mark: l.Mark}
	r.opened[key] = e
	return e, nil
}

// Close: every store opened closed where it holds something open
// (io.Closer), and forgotten; the first error. The router is closed for
// good: a later call opens no store but fails (ErrClosed), over the list
// as it was now, whatever becomes of the wiki's (so whoever empties that
// closes the router first).
func (r *Router) Close() error {
	ls, err := r.stores.All()
	r.frozen.CompareAndSwap(nil, &frozenList{ls, err})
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

// keyOf: the store of ls rel is kept in; false where it is no one's.
func (r *Router) keyOf(ls []Listed, rel string) (Listed, bool) {
	key, _, ok := r.layout(rel)
	if !ok {
		return Listed{}, false
	}
	return listedAs(ls, key)
}

// storeOf: the store rel is kept in, with the wiki's names; false where
// rel is no one's or its store not made yet (ErrNotMade: nothing was ever
// there); an error where its store can't be opened, or whether it is there
// can't be told (absentErr). The list is read again once that is told,
// whatever it was: a store made meanwhile answers itself.
func (r *Router) storeOf(ctx context.Context, rel string) (storage.Store, bool, error) {
	l, ok, err := r.keyNow(rel)
	if err == nil && !ok {
		why := r.absentErr(ctx, rel)
		if l, ok, err = r.keyNow(rel); err == nil && !ok {
			if errors.Is(why, ErrNotMade) {
				why = nil
			}
			return nil, false, why
		}
	}
	if err != nil {
		return nil, false, err
	}
	e, err := r.entry(l)
	return e.Store, true, err
}

// keyNow: keyOf in the list as it is now; the list's error.
func (r *Router) keyNow(rel string) (Listed, bool, error) {
	ls, err := r.list()
	if err != nil {
		return Listed{}, false, err
	}
	l, ok := r.keyOf(ls, rel)
	return l, ok, nil
}

// HistoryOf: the history of the store key, its rels the wiki's; an
// error naming key where it is none of the wiki's, and where it can't
// be opened one naming no store (failed: the cause logged, as it can
// hold the store's path), but the one of a wiki kept whole.
func (r *Router) HistoryOf(key Key) (storage.History, error) {
	l, err := r.listed(key)
	if err != nil {
		return nil, err
	}
	return r.historyOf(l)
}

// historyOf: the history of the store l, from a call's list; its error
// names no store (failed).
func (r *Router) historyOf(l Listed) (storage.History, error) {
	e, err := r.entry(l)
	if err != nil {
		return nil, r.failed(l.Key, askedHistory, err)
	}
	return e.Store, nil
}

// HistoryAt: the store rel is kept in and its history; storage.ErrNotExist
// where rel is no one's.
func (r *Router) HistoryAt(rel string) (Key, storage.History, error) {
	l, ok, err := r.keyNow(rel)
	switch {
	case err != nil:
		return "", nil, err
	case !ok:
		return "", nil, storage.ErrNotExist
	}
	h, err := r.historyOf(l)
	return l.Key, h, err
}

// EachHistory: ask of the history of each store ask.In reaches (in
// keys' order, its rels the wiki's), its folders compared in any case
// where ask.Fold (as a store's Log reads them), each to answer its part
// of ask; the first error ends it, the whole call's (failed: naming no
// store but ""), and so does a store asked that went meanwhile (whole).
// Asked of the whole wiki it leaves out a closed store that never had a
// history (ErrNotOurs); asked of its folder it fails there.
func (r *Router) EachHistory(ask storage.LogAsk, each func(key Key, h storage.History) error) error {
	ls, err := r.list()
	if err != nil {
		return err
	}
	ls = reachedOf(ls, ask.In, ask.Fold)
	if slices.Contains(ask.In.Prefixes(), "") {
		ls = slices.DeleteFunc(ls, func(l Listed) bool { return l.Closed && errors.Is(r.wayTo(l.Key), ErrNotOurs) })
	}
	for _, l := range ls {
		e, err := r.entry(l)
		if err == nil {
			err = each(l.Key, e.Store)
		}
		if err != nil {
			return r.failed(l.Key, askedHistory, err)
		}
		r.said.Answered(string(l.Key), askedHistory)
	}
	return r.whole(ls...)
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
	if !ok {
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
// store, or a landing that names none; Absent's why for a store that isn't
// simply not there, the list read again once that is told, as storeOf's: a
// store made meanwhile is no "none". It writes nothing.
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
	ls, err := r.list()
	if err != nil {
		return "", err
	}
	var key Key
	var keyRel string
	for _, rel := range rels {
		l, ok := r.keyOf(ls, rel)
		if !ok {
			why := cmp.Or(r.absentErr(context.Background(), rel), storage.ErrBadName)
			if l, ok, err = r.keyNow(rel); err != nil {
				return "", err
			} else if !ok {
				return "", fmt.Errorf("%q is in none of the wiki's stores: %w", rel, why)
			}
		}
		k := l.Key
		switch {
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
	text, stamp, err := st.Read(ctx, slug)
	return text, stamp, r.notThere(slug, err)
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
	pi, err := st.Stat(ctx, slug)
	return pi, r.notThere(slug, err)
}

// PagePath: the file of the page slug in its store (the store's own
// PagePath, of slug's name there); storage.ErrNotExist where slug is no
// one's, absentErr's why where its store isn't made yet or can't be told,
// storage.ErrNoFile where its store keeps no page as a file.
func (r *Router) PagePath(ctx context.Context, slug string) (string, error) {
	_, inner, ok := r.layout(slug)
	if !ok {
		return "", storage.ErrNotExist
	}
	l, ok, err := r.keyNow(slug)
	if err == nil && !ok {
		why := cmp.Or(r.absentErr(ctx, slug), storage.ErrNotExist)
		if l, ok, err = r.keyNow(slug); err == nil && !ok { // read again, as storeOf's
			return "", why
		}
	}
	if err != nil {
		return "", err
	}
	e, err := r.entry(l)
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

// absentErr: absent's why for the store of rel, which isn't listed; nil
// without absent and for a rel of no store; ctx's error; ErrClosed after Close, whose
// list is of that moment and mustn't say "not there" of a store made since.
// absent is asked without r.mu.
func (r *Router) absentErr(ctx context.Context, rel string) error {
	key, _, ok := r.layout(rel)
	switch {
	case !ok || r.absent == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case r.isClosed():
		return ErrClosed
	}
	return r.absent(key)
}

// isClosed: Close was called (read under r.mu).
func (r *Router) isClosed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}

// Names: the page names within in of every store it reaches.
func (r *Router) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	return r.fanOut(askedPages, in, func(e Entry, more *bool) error {
		return e.Store.Names(ctx, in, func(slug string) bool { *more = see(slug); return *more })
	})
}

// List: the pages within in of every store it reaches.
func (r *Router) List(ctx context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	return r.fanOut(askedPages, in, func(e Entry, more *bool) error {
		return e.Store.List(ctx, in, func(p storage.PageInfo) bool { *more = see(p); return *more })
	})
}

// Texts: the pages and their texts within in of every store it reaches.
func (r *Router) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	return r.fanOut(askedTexts, in, func(e Entry, more *bool) error {
		return e.Store.Texts(ctx, in, func(p storage.PageInfo, text string) bool { *more = see(p, text); return *more })
	})
}

// Grep: the lines of the pages in ask.In matching ask.Pattern
// (storage.Grepper) of every store ask.In reaches, asked in keys' order
// under one clientregex.Timeout: each store's own grep given its part of
// the scope, its hits in the wiki's names (renamed's Grep), all of them
// by slug, then line, as Grepper's (keys' order isn't: main-x/a comes
// before main/a). A store whose
// Raw has no grep of its own fails the whole (errNoGrep), never Go's
// regexp beside another store's grep in one answer: the wiki hands a
// router of such stores out without its grep. Any store's error is the
// whole's (fanOut's failed), no hits; their skips joined, with the hits
// of what could be read.
func (r *Router) Grep(ctx context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	ctx, cancel := context.WithTimeout(ctx, clientregex.Timeout)
	defer cancel()
	var hits []storage.GrepHit
	err := r.fanOut(askedGrep, ask.In, func(e Entry, more *bool) error {
		found, err := grepOne(ctx, e, ask)
		hits = append(hits, found...)
		*more = err == nil || storage.OnlySkipped(err) // a pattern refused is by every store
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

// grepOne: the hits of the store e's own grep; errNoGrep where it has none.
func grepOne(ctx context.Context, e Entry, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	if _, ok := storage.GrepperOf(e.Raw); !ok {
		return nil, errNoGrep
	}
	// Store: Raw itself (the store "") or renamed over it, a Grepper.
	g, ok := storage.GrepperOf(e.Store)
	if !ok {
		return nil, errNoGrep
	}
	return g.Grep(ctx, ask)
}

// errNoGrep: a store asked to grep that has no grep of its own (Grep).
var errNoGrep = errors.New("the store has no grep of its own")

// fanOut: ask, a question of the kind what (askedPages …), of each store in reaches, in keys' order, until one's
// see answered false (more): their skips joined (storage.Skipped, each
// without the store's name, its entries the wiki's rels; the store ""'s
// error as it is); any other error, a store that can't be opened, or one
// asked that went meanwhile (whole, but where see ended it), the whole
// call's (failed, the first store's), never joined with a skip, which
// would read as "all else was handed out". The stores after one that
// failed are asked all the same, so that who shows a listing cut short
// (access.IterPages) misses that store's pages alone; not once the
// call's context ended or the router closed (endsAll).
func (r *Router) fanOut(what string, in storage.Scope, ask func(e Entry, more *bool) error) error {
	ls, err := r.list()
	if err != nil {
		return err
	}
	ls = reachedOf(ls, in, false)
	more := true
	var skips []error
	var failed error // the first store's that failed
	for _, l := range ls {
		if !more {
			break
		}
		key := l.Key
		e, err := r.entry(l)
		if err == nil {
			err = ask(e, &more)
		}
		skipped, ferr := r.answer(key, what, err, more)
		if skipped != nil {
			skips = append(skips, skipped)
		}
		if ferr != nil && failed == nil {
			failed = ferr
		}
		if ferr != nil && endsAll(err) {
			return failed
		}
	}
	if failed != nil {
		return failed
	}
	if more {
		if err := r.whole(ls...); err != nil {
			return err
		}
	}
	if len(skips) == 1 {
		return skips[0]
	}
	return errors.Join(skips...)
}

// answer: what err, the store key's to a question of the kind what, is to
// the whole call: what it skipped (storage.Skipped, without the store's
// name; the store ""'s error as it is), or why it failed (failed). One that
// answered to its end (more), with a skip too, is told the log (said).
func (r *Router) answer(key Key, what string, err error, more bool) (skipped, failure error) {
	sk, ok := storage.SkippedOf(err)
	if err != nil && !ok {
		return nil, r.failed(key, what, err)
	}
	if more {
		r.said.Answered(string(key), what)
	}
	switch {
	case err == nil:
		return nil, nil
	case key == "":
		return err, nil
	}
	return sk, nil
}

// endsAll: err, one store's, is every store's: the call's context ended,
// or the router was closed.
func endsAll(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrClosed)
}

// The kinds of question over several stores, as the log tells them apart
// (Router.said): one a store answers says nothing of another it can't, as
// its pages may be listed while its history can't be read.
const (
	askedList    = "whether it is listed"
	askedPages   = "pages"
	askedTexts   = "texts"
	askedFiles   = "files"
	askedGrep    = "grep"
	askedFolders = "folders"
	askedTaken   = "taken"
	askedSize    = "size"
	askedHistory = "history"
)

// failed: err, the store key's in a question of the kind what over several
// stores, handed back as ErrStore (storeError) and logged with key: once
// per cause, not at every question, again when the cause changes or the
// store answered what in between (oplog.Said); a call that ended, or lost
// the store (ErrGone), each time, as it is no state of the store's. The
// store ""'s as it is: the one store of a wiki kept whole names no space,
// and its errors stay what they were before the router.
func (r *Router) failed(key Key, what string, err error) error {
	if key == "" {
		return err
	}
	line := fmt.Sprintf("the store of %q couldn't answer: %v", key, err)
	if what == askedList || endsAll(err) {
		oplog.Logf("%s", line)
	} else {
		r.said.Failed(string(key), what, line)
	}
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
// spaces'), a closed one left out. A store that can't say, or went
// meanwhile (whole), fails the whole (failed).
func (r *Router) Folders(ctx context.Context, under string) ([]string, error) {
	ls, err := r.list()
	if err != nil {
		return nil, err
	}
	if l, ok := folderKey(ls, under); ok {
		e, err := r.entry(l)
		if err != nil {
			return nil, err
		}
		folders, err := e.Store.Folders(ctx, under)
		if gone := r.whole(l); gone != nil {
			return nil, gone
		}
		return folders, err
	}
	var out []string
	var asked []Listed
	for _, l := range notClosed(ls) {
		next, ok := nextToward(under, folderOf(l.Key))
		if !ok || slices.Contains(out, next) {
			continue
		}
		asked = append(asked, l)
		holds, err := r.holds(ctx, l)
		if err != nil {
			return nil, r.failed(l.Key, askedFolders, err)
		}
		r.said.Answered(string(l.Key), askedFolders)
		if holds {
			out = append(out, next)
		}
	}
	if err := r.whole(asked...); err != nil {
		return nil, err
	}
	return out, nil
}

// folderKey: the store of ls whose folder is folder or holds it; false
// where folder lies above every store's, or beside them.
func folderKey(ls []Listed, folder string) (Listed, bool) {
	for _, l := range ls {
		k := folderOf(l.Key)
		if k == "" || folder == k || strings.HasPrefix(folder, k+"/") {
			return l, true
		}
	}
	return Listed{}, false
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

// holds: the store l holds a page or a file somewhere (a folder below
// its top that holds one, a file at its top, or a task file, which lies
// in a _tasks folder no page folder's rule takes: a removed private
// space with its tasks alone still holds them), or a link, which it
// doesn't read through; an error where it can't say, never false then. A
// file at its top that the store keeps for itself (WithKeeps: a space's
// store's .gitignore, made with its history) is none.
func (r *Router) holds(ctx context.Context, l Listed) (bool, error) {
	e, err := r.entry(l)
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
	if slices.ContainsFunc(files, func(f storage.FileInfo) bool { return r.keeps == nil || !r.keeps(joinKey(l.Key, f.Rel)) }) {
		return true, nil
	}
	held := false
	err = e.Raw.Files().Entries(ctx, storage.Whole(), func(en storage.Entry) bool {
		held = en.Kind == storage.KindTask || en.Kind == storage.KindLink
		return !held
	})
	return held && err == nil, err
}

// Taken: something lies at rel or below it under a name equal to rel's
// in any case (storage.Store's Taken): where rel is a store's folder or
// above one (each part compared with strings.EqualFold), that store's
// folder; below one, that store's answer. Any store's error is the
// error (failed), never false, a store's asked that went meanwhile too
// (whole); a rel no store's folder is like, nothing.
// The store "" holds every rel: its answer as it is.
func (r *Router) Taken(ctx context.Context, rel string) (bool, error) {
	ls, err := r.list()
	if err != nil {
		return false, err
	}
	if l, ok := listedAs(ls, ""); ok {
		return r.takenWhole(ctx, l, rel)
	}
	if !storage.CleanRel(rel) {
		return false, fmt.Errorf("%q: %w", rel, storage.ErrBadName)
	}
	parts := strings.Split(rel, "/")
	var first error
	var asked []Listed
	for _, l := range ls {
		kp := strings.Split(folderOf(l.Key), "/")
		switch {
		case len(parts) <= len(kp) && foldedLead(parts, kp):
			return true, nil // the store's folder lies at rel or below it
		case len(parts) <= len(kp) || !foldedLead(kp, parts):
			continue
		}
		asked = append(asked, l)
		e, err := r.entry(l)
		taken := false
		if err == nil {
			inner := strings.Join(parts[len(kp):], "/")
			taken, err = e.Raw.Taken(ctx, inner)
		}
		switch {
		case err != nil && first == nil:
			first = r.failed(l.Key, askedTaken, err)
		case taken:
			return true, nil
		case err == nil:
			r.said.Answered(string(l.Key), askedTaken)
		}
	}
	if first == nil {
		first = r.whole(asked...)
	}
	return false, first
}

// takenWhole: Taken of rel in l, the store "" of a wiki kept whole.
func (r *Router) takenWhole(ctx context.Context, l Listed, rel string) (bool, error) {
	e, err := r.entry(l)
	if err != nil {
		return false, err
	}
	if taken, err := e.Raw.Taken(ctx, rel); err != nil || taken {
		return taken, err
	}
	return false, r.whole(l)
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

// Size: the bytes every store's content holds now, summed, the closed ones
// left out (their folders are none of the stores'); any store's
// error is the error (failed), one gone meanwhile too (whole), never a
// smaller figure.
func (r *Router) Size(ctx context.Context) (int64, error) {
	ls, err := r.list()
	if err != nil {
		return 0, err
	}
	ls = notClosed(ls)
	var sum int64
	for _, l := range ls {
		e, err := r.entry(l)
		var n int64
		if err == nil {
			n, err = e.Store.Size(ctx)
		}
		if err != nil {
			return 0, r.failed(l.Key, askedSize, err)
		}
		r.said.Answered(string(l.Key), askedSize)
		sum += n
	}
	if err := r.whole(ls...); err != nil {
		return 0, err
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
	file, err := st.Files().Open(ctx, rel)
	return file, f.r.notThere(rel, err)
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
	fi, err := st.Files().Stat(ctx, rel)
	return fi, f.r.notThere(rel, err)
}

// List: the files directly in folder, its store's; none where folder lies
// above every store's folder, or beside them (no one's file lies there);
// an error where the store went meanwhile (whole).
func (f routerFiles) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	ls, err := f.r.list()
	if err != nil {
		return nil, err
	}
	l, ok := folderKey(ls, folder)
	if !ok {
		return nil, nil
	}
	e, err := f.r.entry(l)
	if err != nil {
		return nil, err
	}
	files, err := e.Store.Files().List(ctx, folder)
	if gone := f.r.whole(l); gone != nil {
		return nil, gone
	}
	return files, err
}

// Entries: the entries within in of every store it reaches.
func (f routerFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	return f.r.fanOut(askedFiles, in, func(at Entry, more *bool) error {
		return at.Store.Files().Entries(ctx, in, func(e storage.Entry) bool { *more = see(e); return *more })
	})
}
