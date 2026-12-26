package router

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// liveList: a list of stores a test changes while the router lives, as
// the wiki's table does: a mark for each key as it enters.
type liveList struct {
	ls   []Listed
	last uint64
	err  error
	made int // how often the whole list was asked for
}

func liveOf(keys ...Key) *liveList {
	l := &liveList{}
	for _, key := range keys {
		l.add(key)
	}
	return l
}

func (l *liveList) add(key Key) {
	l.last++
	l.ls = append(slices.Clone(l.ls), Listed{Key: key, Mark: l.last})
}

func (l *liveList) drop(key Key) {
	l.ls = slices.DeleteFunc(slices.Clone(l.ls), func(o Listed) bool { return o.Key == key })
}

func (l *liveList) stores() Stores {
	stores := storesOf(func() ([]Listed, error) { return l.ls, l.err })
	return Stores{One: stores.One, All: func() ([]Listed, error) { l.made++; return stores.All() }}
}

// storesOf: the stores list gives, one asked for by itself found in it.
func storesOf(list func() ([]Listed, error)) Stores {
	return Stores{All: list, One: func(key Key) (Listed, bool, error) {
		ls, err := list()
		if err != nil {
			return Listed{}, false, err
		}
		l, ok := listedAs(ls, key)
		return l, ok, nil
	}}
}

// liveStore: a store of one page p and nothing else to say, at called
// with its key as each question to it begins; its walks end in skip.
type liveStore struct {
	storage.Store
	key  Key
	at   func(Key)
	skip error
}

func (s liveStore) Names(_ context.Context, _ storage.Scope, see func(string) bool) error {
	s.at(s.key)
	see("p")
	return s.skip
}

func (s liveStore) List(_ context.Context, _ storage.Scope, see func(storage.PageInfo) bool) error {
	s.at(s.key)
	see(storage.PageInfo{Slug: "p"})
	return s.skip
}

func (s liveStore) Texts(_ context.Context, _ storage.Scope, see func(storage.PageInfo, string) bool) error {
	s.at(s.key)
	see(storage.PageInfo{Slug: "p"}, "")
	return s.skip
}

func (s liveStore) Grep(context.Context, storage.GrepAsk) ([]storage.GrepHit, error) {
	s.at(s.key)
	return nil, s.skip
}

func (s liveStore) Log(_ context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	s.at(s.key)
	if ask.Before == "" {
		see(storage.Change{ID: "a", At: time.Unix(1, 0)})
	}
	return nil
}

func (s liveStore) Read(context.Context, string) (string, storage.Stamp, error) {
	return string(s.key), storage.Stamp{}, nil
}
func (s liveStore) PagePath(_ context.Context, slug string) (string, error) {
	return "made/" + slug, nil
}
func (s liveStore) Folders(context.Context, string) ([]string, error) { s.at(s.key); return nil, nil }
func (s liveStore) Taken(context.Context, string) (bool, error)       { s.at(s.key); return false, nil }
func (s liveStore) Size(context.Context) (int64, error)               { s.at(s.key); return 1, nil }
func (s liveStore) VersionForm(string) bool                           { return true }
func (s liveStore) Files() storage.Files                              { return liveFiles{s: s} }

// liveFiles: liveStore's files: none.
type liveFiles struct {
	storage.Files
	s liveStore
}

func (f liveFiles) List(context.Context, string) ([]storage.FileInfo, error) {
	f.s.at(f.s.key)
	return nil, nil // no walk: nothing skipped
}

func (f liveFiles) Entries(context.Context, storage.Scope, func(storage.Entry) bool) error {
	f.s.at(f.s.key)
	return f.s.skip
}

// liveRouter: a router over l's stores (liveStore), at told of each
// question to one.
func liveRouter(l *liveList, at func(Key), skip error) *Router {
	keys := make([]Key, 0, len(l.ls))
	for _, o := range l.ls {
		keys = append(keys, o.Key)
	}
	return New(routerLayoutOf(keys), l.stores(), func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return liveStore{key: key, at: at, skip: skip}, nil
	}, routerRules)
}

// liveCalls: the calls that could answer empty, none, false or a sum,
// over main and dev; those of one, which ask dev alone, in liveOne.
var liveCalls = map[string]func(r *Router) error{
	"Names": func(r *Router) error {
		return r.Names(context.Background(), storage.Whole(), func(string) bool { return true })
	},
	"List": func(r *Router) error {
		return r.List(context.Background(), storage.Whole(), func(storage.PageInfo) bool { return true })
	},
	"Texts": func(r *Router) error {
		return r.Texts(context.Background(), storage.Whole(), func(storage.PageInfo, string) bool { return true })
	},
	"Grep": func(r *Router) error {
		_, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "x", In: storage.Whole()})
		return err
	},
	"Files.Entries": func(r *Router) error {
		return r.Files().Entries(context.Background(), storage.Whole(), func(storage.Entry) bool { return true })
	},
	"EachHistory": func(r *Router) error {
		return r.EachHistory(storage.LogAsk{In: storage.Whole()}, func(_ Key, h storage.History) error {
			return h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { return true })
		})
	},
	"LogAll":         func(r *Router) error { return liveLog(r, storage.LogAll{In: storage.Whole()}) },
	"LogAll's Max":   func(r *Router) error { return liveLog(r, storage.LogAll{In: storage.Whole(), Max: 1}) },
	"Size":           func(r *Router) error { _, err := r.Size(context.Background()); return err },
	"Folders of top": func(r *Router) error { _, err := r.Folders(context.Background(), ""); return err },
}

// liveOne: liveCalls' calls that one store, dev, answers.
var liveOne = map[string]func(r *Router) error{
	"LogAll of one": func(r *Router) error { return liveLog(r, storage.LogAll{In: storage.Under("dev")}) },
	"LogAll of one, Max": func(r *Router) error {
		return liveLog(r, storage.LogAll{In: storage.Under("dev"), Max: 1})
	},
	"Folders":    func(r *Router) error { _, err := r.Folders(context.Background(), "dev"); return err },
	"Files.List": func(r *Router) error { _, err := r.Files().List(context.Background(), "dev"); return err },
	"Taken":      func(r *Router) error { _, err := r.Taken(context.Background(), "dev/x"); return err },
	"Names of one": func(r *Router) error {
		return r.Names(context.Background(), storage.Under("dev"), func(string) bool { return true })
	},
}

func liveLog(r *Router, ask storage.LogAll) error {
	return r.LogAll(context.Background(), ask, func(storage.VersionAt, storage.Change) bool { return true })
}

// liveGone: err says a store went, to no reader as "nothing there" or as
// "only skipped", and names no store.
func liveGone(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ErrGone) || errors.Is(err, storage.ErrNotExist) || storage.OnlySkipped(err) {
		t.Errorf("%s: %v; want ErrGone, neither ErrNotExist nor a skip", what, err)
		return
	}
	if strings.Contains(err.Error(), "dev") || strings.Contains(err.Error(), "main") || strings.Contains(ErrGone.Error(), "%") {
		t.Errorf("%s: the error names a store: %q", what, err)
	}
}

// A store that goes while a call over several asks, one asked already
// or one still to come, or that goes and comes back meanwhile, fails the
// call: never a part of the answer without an error. One still to come is
// never asked, back again or not: what it holds now isn't the call's.
func TestRouterStoreGoneInAWalkIsAnError(t *testing.T) {
	t.Parallel()
	changes := map[string]func(l *liveList){
		"asked gone":             func(l *liveList) { l.drop("main") },
		"to come gone":           func(l *liveList) { l.drop("dev") },
		"asked, away and back":   func(l *liveList) { l.drop("main"); l.add("main") },
		"to come, away and back": func(l *liveList) { l.drop("dev"); l.add("dev") },
	}
	for name, call := range liveCalls {
		for how, change := range changes {
			for skipping, skip := range map[string]error{"": nil, ", skipping": &storage.Skipped{Entries: []string{"s"}, Pages: []string{"s"}}} {
				if skip != nil && name == "Folders of top" {
					continue // whether a store holds something: a skip there is the call's failure itself
				}
				l := liveOf("main", "dev")
				var asked []Key
				r := liveRouter(l, func(key Key) {
					if asked = append(asked, key); len(asked) == 1 {
						change(l)
					}
				}, skip)
				liveGone(t, name+", "+how+skipping, call(r))
				if strings.HasPrefix(how, "to come") && slices.Contains(asked, "dev") {
					t.Errorf("%s, %s%s: dev asked after it went", name, how, skipping)
				}
			}
		}
	}
}

// The same of the calls one store answers, of the last store a walk asks
// going as it is asked, and of Taken through the store "": a store gone is
// no folder, no file, no version, not taken.
func TestRouterOneStoreGoneIsAnError(t *testing.T) {
	t.Parallel()
	calls := maps.Clone(liveOne)
	maps.Copy(calls, liveCalls)
	for name, call := range calls {
		for how, back := range map[string]bool{"gone": false, "away and back": true} {
			l := liveOf("main", "dev")
			r := liveRouter(l, func(key Key) {
				if key != "dev" {
					return
				}
				l.drop("dev")
				if back {
					l.add("dev")
				}
			}, nil)
			liveGone(t, name+", "+how, call(r))
		}
	}
	l := liveOf("")
	r := liveRouter(l, func(Key) { l.drop(""); l.add("") }, nil)
	_, err := r.Taken(context.Background(), "dev/x")
	liveGone(t, "Taken through the store \"\"", err)
}

// A caller that ended the walk itself has its answer: a store gone
// meanwhile is no error of it.
func TestRouterWalkEndedByItsCallerStands(t *testing.T) {
	t.Parallel()
	l := liveOf("main", "dev")
	r := liveRouter(l, func(Key) {}, nil)
	err := r.Names(context.Background(), storage.Whole(), func(string) bool { l.drop("main"); return false })
	if err != nil {
		t.Errorf("Names ended by its caller: %v", err)
	}
	err = r.LogAll(context.Background(), storage.LogAll{In: storage.Whole()}, func(storage.VersionAt, storage.Change) bool { l.drop("dev"); return false })
	if err != nil {
		t.Errorf("LogAll ended by its caller: %v", err)
	}
}

// A store added while a walk runs isn't in it, and breaks nothing; the
// router's next call has it.
func TestRouterWalkGoesOnWhenAStoreIsAdded(t *testing.T) {
	t.Parallel()
	for name, call := range liveCalls {
		l := liveOf("main", "dev")
		var asked []Key
		r := liveRouter(l, func(key Key) {
			if len(asked) == 0 {
				l.add("ops")
			}
			asked = append(asked, key)
		}, nil)
		if err := call(r); err != nil || slices.Contains(asked, "ops") {
			t.Errorf("%s while ops is added: %v, asked %q", name, err, asked)
		}
		asked = []Key{"next"}
		if err := call(r); err != nil || name != "LogAll's Max" && !slices.Contains(asked, "ops") {
			t.Errorf("%s after ops was added: %v, asked %q", name, err, asked)
		}
	}
}

// A store made while Absent is asked of it answers a read and a page's path
// itself, and is a landing's store, whatever Absent said.
func TestRouterStoreMadeWhileAbsentIsAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for what, said := range map[string]error{"no one's": nil, "not made": ErrNotMade, "something there": errors.New("something is there")} {
		made := func() *Router {
			l := liveOf("main")
			return liveRouter(l, func(Key) {}, nil).WithAbsent(func(key Key) error {
				l.add(key)
				return said
			})
		}
		if text, _, err := made().Read(ctx, "ops/p"); err != nil || text != "ops" {
			t.Errorf("Read, Absent saying %s: %q, %v; want the made store's", what, text, err)
		}
		if p, err := made().PagePath(ctx, "ops/p"); err != nil || filepath.ToSlash(p) != "made/p" {
			t.Errorf("PagePath, Absent saying %s: %q, %v; want the made store's", what, p, err)
		}
		if key, err := made().For(storage.Landing{Also: []string{"ops/p.md"}}); err != nil || key != "ops" {
			t.Errorf("For, Absent saying %s: %q, %v; want the made store", what, key, err)
		}
	}
}

// A closed router keeps the list Close found: a list emptied, or
// refusing, after it reads as closed, never as an empty wiki.
func TestRouterClosedKeepsItsKeys(t *testing.T) {
	t.Parallel()
	for name, call := range liveCalls {
		l := liveOf("main", "dev")
		r := liveRouter(l, func(Key) {}, nil)
		r.Close()
		l.ls = nil
		if err := call(r); !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close, the list emptied: %v, want ErrClosed", name, err)
		}
		if keys := r.Keys(); !slices.Equal(keys, []Key{"main", "dev"}) {
			t.Errorf("Keys after Close: %q", keys)
		}
	}
}

// A call over many stores makes the whole list as often as one over two:
// what it asks before each store is that store alone.
func TestRouterListsMadeDontGrowWithTheStores(t *testing.T) {
	t.Parallel()
	made := func(call func(r *Router) error, more int) int {
		l := liveOf("main", "dev")
		for i := range more {
			l.add(Key(fmt.Sprintf("s%d", i)))
		}
		if err := call(liveRouter(l, func(Key) {}, nil)); err != nil {
			t.Error(err)
		}
		return l.made
	}
	for name, call := range liveCalls {
		if few, many := made(call, 0), made(call, 40); few != 2 || many != few {
			t.Errorf("%s: the list made %d times over 2 stores, %d over 42; want 2, as it begins and as it ends", name, few, many)
		}
	}
}

// A list that can't be told fails every call with why, never as a wiki
// without stores, and never as "not there"; nor, refused while a walk runs,
// as a store that went.
func TestRouterListRefusedFailsEveryCall(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	calls := map[string]func(r *Router) error{
		"Read":        func(r *Router) error { _, _, err := r.Read(ctx, "dev/p"); return err },
		"Stat":        func(r *Router) error { _, err := r.Stat(ctx, "dev/p"); return err },
		"PagePath":    func(r *Router) error { _, err := r.PagePath(ctx, "dev/p"); return err },
		"Files.Open":  func(r *Router) error { _, err := r.Files().Open(ctx, "dev/p.md"); return err },
		"Files.Stat":  func(r *Router) error { _, err := r.Files().Stat(ctx, "dev/p.md"); return err },
		"Store":       func(r *Router) error { _, err := r.Store("dev"); return err },
		"HistoryOf":   func(r *Router) error { _, err := r.HistoryOf("dev"); return err },
		"HistoryAt":   func(r *Router) error { _, _, err := r.HistoryAt("dev/p.md"); return err },
		"For":         func(r *Router) error { _, err := r.For(storage.Landing{Also: []string{"dev/p.md"}}); return err },
		"Keys' calls": func(r *Router) error { _, err := r.HistoryOf(r.Keys()[0]); return err },
	}
	for _, more := range []map[string]func(r *Router) error{liveCalls, liveOne} {
		for name, call := range more {
			calls[name] = call
		}
	}
	for _, why := range []error{errors.New("the table refuses"), storage.ErrNotExist} {
		l := liveOf("main", "dev")
		l.err = why
		r := liveRouter(l, func(Key) {}, nil)
		for name, call := range calls {
			if err := call(r); err == nil || err.Error() != why.Error() || errors.Is(err, storage.ErrNotExist) {
				t.Errorf("%s, the list refused with %q: %v", name, why, err)
			}
		}
		if _, _, ok := r.Version("a@dev"); ok {
			t.Error("Version, the list refused: taken")
		}
		for name, call := range liveCalls {
			for _, as := range []Key{"main", "dev"} { // before a store's turn, and as the last is asked
				l := liveOf("main", "dev")
				err := call(liveRouter(l, func(key Key) {
					if key == as {
						l.err = why
					}
				}, nil))
				if err == nil || errors.Is(err, ErrGone) || errors.Is(err, storage.ErrNotExist) {
					t.Errorf("%s, the list refused with %q as %s is asked: %v", name, why, as, err)
				}
			}
		}
		r = liveRouter(liveOf("main", "dev"), func(Key) {}, nil)
		r.stores.One = func(Key) (Listed, bool, error) { return Listed{}, false, why }
		for name, call := range calls {
			if err := call(r); name != "For" && (err == nil || errors.Is(err, storage.ErrNotExist)) { // For asks no store
				t.Errorf("%s, its store refused with %q after the list was told: %v", name, why, err)
			}
		}
	}
}

// A store that left the list and came back is opened anew: what the one
// before was opened on is no longer the wiki's.
func TestRouterStoreBackIsOpenedAnew(t *testing.T) {
	t.Parallel()
	l, opens := liveOf("main", "dev"), 0
	r := New(routerSpaces, l.stores(), func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		opens++
		return liveStore{key: key}, nil
	}, routerRules)
	open := func(want int) {
		t.Helper()
		if _, err := r.Store("dev"); err != nil || opens != want {
			t.Errorf("Store(dev): %v, opened %d times; want %d", err, opens, want)
		}
	}
	open(1)
	l.add("ops")
	open(1)
	l.drop("dev")
	if _, err := r.Store("dev"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Store of a key that left: %v, want ErrNotExist", err)
	}
	l.add("dev")
	open(2)
	open(2)
}

// Marks says each store as the list has it: one that stays keeps its mark
// when the list is read again, one that left and came back has another. A
// list that can't be told gives an error and no store.
func TestRouterMarksTellAStoreMadeAnew(t *testing.T) {
	t.Parallel()
	l := liveOf("main", "dev")
	r := liveRouter(l, func(Key) {}, nil)
	marks := func(want ...Key) map[Key]uint64 {
		t.Helper()
		got, err := r.Marks()
		if keys := slices.Sorted(maps.Keys(got)); err != nil || !slices.Equal(keys, want) {
			t.Fatalf("Marks: %v, %v; want those of %q", got, err, want)
		}
		return got
	}
	before := marks("dev", "main")
	l.add("ops")
	if got := marks("dev", "main", "ops"); got["dev"] != before["dev"] || got["main"] != before["main"] || got["ops"] == got["dev"] {
		t.Errorf("ops made: %v, before %v; want dev and main as before", got, before)
	}
	l.drop("dev")
	marks("main", "ops")
	l.add("dev")
	if got := marks("dev", "main", "ops"); got["dev"] == before["dev"] || got["main"] != before["main"] {
		t.Errorf("dev made anew: %v, before %v; want another of dev alone", got, before)
	}
	l.err = errors.New("the table refuses")
	if got, err := r.Marks(); err == nil || got != nil {
		t.Errorf("the list refused: %v, %v", got, err)
	}
}
