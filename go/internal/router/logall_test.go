package router

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// logAllStore: a store whose history is changes, newest first, its Log
// taking Before, After, Since and Max; each ask noted in asks; failing
// with err, or with oneErr where asked for one version, batchErr where
// for more.
type logAllStore struct {
	storage.Store
	changes  []storage.Change
	asks     *[]storage.LogAsk
	err      error
	oneErr   error
	batchErr error
}

func (s logAllStore) Log(_ context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	*s.asks = append(*s.asks, ask)
	if s.err != nil {
		return s.err
	}
	if s.oneErr != nil && ask.Max == 1 {
		return s.oneErr
	}
	if s.batchErr != nil && ask.Max != 1 {
		return s.batchErr
	}
	from, to := 0, len(s.changes)
	for i, c := range s.changes {
		if c.ID == ask.Before {
			from = i + 1
		}
		if c.ID == ask.After {
			to = i
		}
	}
	n := 0
	for _, c := range s.changes[from:to] {
		if c.At.Before(ask.Since) {
			continue
		}
		if ask.Max > 0 && n == ask.Max {
			return nil
		}
		n++
		if !see(c) {
			return nil
		}
	}
	return nil
}

// logAllChanges: versions named ids, newest first, at the minutes given.
func logAllChanges(ids string, minutes ...int) []storage.Change {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var out []storage.Change
	for i, m := range minutes {
		out = append(out, storage.Change{ID: storage.Version(ids[i : i+1]), At: base.Add(time.Duration(m) * time.Minute)})
	}
	return out
}

// logAllRouter: a router over the stores of logs by key (keys in order),
// the asks of each noted, a store failing with broken's error.
func logAllRouter(keys []Key, logs map[Key][]storage.Change, broken map[Key]error) (*Router, map[Key]*[]storage.LogAsk) {
	asks := map[Key]*[]storage.LogAsk{}
	for _, k := range keys {
		asks[k] = &[]storage.LogAsk{}
	}
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return logAllStore{changes: logs[key], asks: asks[key], err: broken[key]}, nil
	}
	return New(routerLayoutOf(keys), Fixed(keys...), open, routerRules), asks
}

// logAllRead: the merged log of r for ask, as "id@key" each, and its error.
func logAllRead(r *Router, ask storage.LogAll) ([]string, error) {
	var got []string
	err := r.LogAll(context.Background(), ask, func(v storage.VersionAt, c storage.Change) bool {
		if v.ID != c.ID {
			got = append(got, "mismatch")
		}
		got = append(got, v.String())
		return true
	})
	return got, err
}

// LogAll on two stores merges by time, ties by key then id, each store's
// own order kept even where its times run backwards; Max and Since hold
// across both; a cursor goes on without a gap or a repeat, a tie across
// stores too.
func TestRouterLogAllMergesTheStores(t *testing.T) {
	t.Parallel()
	// dev's c is older than its child d by the clock: still after it.
	logs := map[Key][]storage.Change{
		"main": logAllChanges("xyz", 50, 30, 1),
		"dev":  logAllChanges("abdc", 50, 40, 5, 20),
	}
	r, _ := logAllRouter([]Key{"main", "dev"}, logs, nil)
	all, err := logAllRead(r, storage.LogAll{In: storage.Whole()})
	want := []string{"a@dev", "x@main", "b@dev", "y@main", "d@dev", "c@dev", "z@main"}
	if err != nil || !slices.Equal(all, want) {
		t.Fatalf("LogAll: %q, %v; want %q", all, err, want)
	}
	if got, _ := logAllRead(r, storage.LogAll{In: storage.Whole(), Max: 3}); !slices.Equal(got, want[:3]) {
		t.Errorf("Max 3: %q", got)
	}
	since := logs["main"][1].At
	if got, _ := logAllRead(r, storage.LogAll{In: storage.Whole(), Since: since}); !slices.Equal(got, want[:4]) {
		t.Errorf("Since: %q; want %q", got, want[:4])
	}
	for i := range want {
		c := logs[Key(want[i][2:])]
		var at time.Time
		for _, ch := range c {
			if string(ch.ID) == want[i][:1] {
				at = ch.At
			}
		}
		v, _ := storage.ParseVersionAt(want[i])
		got, err := logAllRead(r, storage.LogAll{In: storage.Whole(), Cursor: storage.Cursor{At: at, Version: v}})
		if err != nil || !slices.Equal(got, want[i+1:]) {
			t.Errorf("after %s: %q, %v; want %q", want[i], got, err, want[i+1:])
		}
	}
}

// logAllLong: n versions, newest first, a minute apart, the last at
// minute 2.
func logAllLong(n int) []storage.Change {
	out := make([]storage.Change, n)
	for i := range out {
		out[i] = logAllChanges("x", n+1-i)[0]
		out[i].ID = storage.Version(fmt.Sprintf("v%06d", i))
	}
	return out
}

// LogAll reads each store's bound (a Log of one version, no files), then
// pulls its log in batches, the next asked before the last one pulled
// and twice as large, and stops asking where see stops.
func TestRouterLogAllPullsInBatches(t *testing.T) {
	t.Parallel()
	long := logAllLong(3 * logAllBatch)
	r, asks := logAllRouter([]Key{"main", "dev"}, map[Key][]storage.Change{"main": long, "dev": logAllChanges("q", 1)}, nil)
	got, err := logAllRead(r, storage.LogAll{In: storage.Whole()})
	if err != nil || len(got) != 3*logAllBatch+1 || got[len(got)-1] != "q@dev" {
		t.Fatalf("LogAll over batches: %d rows, %v", len(got), err)
	}
	m := *asks["main"]
	if len(m) != 4 || m[0].Max != 1 || m[0].Files || m[1].Max != logAllBatch || m[2].Before != long[logAllBatch-1].ID || m[2].Max != 2*logAllBatch || m[3].Before != long[3*logAllBatch-1].ID {
		t.Errorf("main asked %+v; want its bound, then three batches, each before the last", m)
	}
	*asks["main"] = nil
	n := 0
	_ = r.LogAll(context.Background(), storage.LogAll{In: storage.Whole()}, func(storage.VersionAt, storage.Change) bool { n++; return n < 2 })
	if len(*asks["main"]) != 2 || n != 2 {
		t.Errorf("stopped after 2: main asked %d times, seen %d; want its bound and one batch", len(*asks["main"]), n)
	}
}

// A caller that keeps none of many versions (a filter that matches
// nothing) reads a long store in few asks, each batch twice the last, at
// most logAllBatchMost: 20 times the first in 5 batches. The rows are
// every version of the stores, in the order of one merge.
func TestRouterLogAllReadsALongStoreInFewAsks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		n    int
		want []int
	}{
		{20 * logAllBatch, []int{1, 64, 128, 256, 512, 1024}},
		{16_000, []int{1, 64, 128, 256, 512, 1024, 2048, 4096, 4096, 4096}},
	} {
		long := logAllLong(c.n)
		short := logAllChanges("abc", c.n+5, c.n/2, 1) // the newest, one among long's, the oldest
		r, asks := logAllRouter([]Key{"main", "dev"}, map[Key][]storage.Change{"main": long, "dev": short}, nil)
		got, err := logAllRead(r, storage.LogAll{In: storage.Whole(), Files: true})
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, l := range long {
			if len(want) > 0 && l.At.Equal(short[1].At) { // as new: dev sorts first
				want = append(want, "b@dev")
			}
			if len(want) == 0 {
				want = append(want, "a@dev")
			}
			want = append(want, string(l.ID)+"@main")
		}
		if want = append(want, "c@dev"); !slices.Equal(got, want) {
			t.Errorf("%d versions: %d rows, want the %d in order", c.n, len(got), len(want))
		}
		var most []int
		for _, a := range *asks["main"] {
			most = append(most, a.Max)
		}
		if !slices.Equal(most, c.want) {
			t.Errorf("%d versions asked by %d, want %d", c.n, most, c.want)
		}
	}
}

// With one store LogAll is that store's one Log, the ask handed on as
// it is (Max, Since, the cursor as Before); a scope that reaches
// one store of several asks it alone, the same way.
func TestRouterLogAllOfOneStoreIsOneLog(t *testing.T) {
	t.Parallel()
	r, asks := logAllRouter([]Key{""}, map[Key][]storage.Change{"": logAllChanges("abc", 3, 2, 1)}, nil)
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ask := storage.LogAll{In: storage.Whole(), Fold: true, Author: "alice", Since: since, Files: true, Moves: true, Max: 2,
		Cursor: storage.Cursor{Version: storage.VersionAt{ID: "a"}}}
	got, err := logAllRead(r, ask)
	if err != nil || !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("LogAll on one store: %q, %v", got, err)
	}
	wantAsk := storage.LogAsk{In: storage.Whole(), Fold: true, Author: "alice", Since: since, Files: true, Moves: true, Max: 2, Before: "a"}
	if a := *asks[""]; len(a) != 1 || !reflect.DeepEqual(a[0], wantAsk) {
		t.Errorf("the store was asked %+v; want once, %+v", a, wantAsk)
	}
	r, asks = logAllRouter([]Key{"main", "dev"}, map[Key][]storage.Change{"dev": logAllChanges("ab", 2, 1)}, nil)
	if got, err := logAllRead(r, storage.LogAll{In: storage.Under("dev"), Max: 1}); err != nil || !slices.Equal(got, []string{"a@dev"}) {
		t.Errorf("LogAll under dev: %q, %v", got, err)
	}
	if len(*asks["main"]) != 0 || len(*asks["dev"]) != 1 || (*asks["dev"])[0].Max != 1 {
		t.Errorf("under dev asked main %d, dev %+v; want dev once", len(*asks["main"]), *asks["dev"])
	}
}

// A store that can't be opened, or can't give its log (or gives its
// bound but not its batch), fails the whole merged log, naming no store:
// never a log without it.
func TestRouterLogAllFailsClosed(t *testing.T) {
	t.Parallel()
	cause := errors.New("the disk under dev is gone")
	logs := map[Key][]storage.Change{"main": logAllChanges("x", 1)}
	r, _ := logAllRouter([]Key{"main", "dev"}, logs, map[Key]error{"dev": cause})
	got, err := logAllRead(r, storage.LogAll{In: storage.Whole()})
	if !errors.Is(err, ErrStore) || !errors.Is(err, cause) || len(got) != 0 {
		t.Errorf("LogAll, dev's log failing: %q, %v; want ErrStore and no row", got, err)
	} else if leak := routerLeaks(err, "dev"); leak != "" {
		t.Errorf("LogAll's error %q names %q", err, leak)
	}
	unopened := New(routerSpaces, Fixed("main", "dev"), func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		if key == "dev" {
			return nil, cause
		}
		return logAllStore{changes: logs[key], asks: &[]storage.LogAsk{}}, nil
	}, routerRules)
	if got, err := logAllRead(unopened, storage.LogAll{In: storage.Whole()}); !errors.Is(err, ErrStore) || len(got) != 0 {
		t.Errorf("LogAll, dev unopened: %q, %v; want ErrStore and no row", got, err)
	}
	noBatch := New(routerSpaces, Fixed("main", "dev"), func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		s := logAllStore{changes: logs[key], asks: &[]storage.LogAsk{}}
		if key == "dev" {
			s.changes, s.batchErr = logAllChanges("a", 2), cause
		}
		return s, nil
	}, routerRules)
	if got, err := logAllRead(noBatch, storage.LogAll{In: storage.Whole()}); !errors.Is(err, ErrStore) || !errors.Is(err, cause) || len(got) != 0 {
		t.Errorf("LogAll, dev's batch failing after its bound: %q, %v; want ErrStore and no row", got, err)
	}
}

// Over many stores, Max stopping early, a store whose bound (its newest
// version) is older than every row handed out is asked for that one
// version alone, never for a batch; a store with a version newer than
// the others' (a clock ahead) is still listed in its place, and one
// with nothing asks nothing more.
func TestRouterLogAllSkipsStoresWithNothingNewer(t *testing.T) {
	t.Parallel()
	keys := []Key{"main"}
	logs := map[Key][]storage.Change{"main": logAllChanges("abcde", 100, 99, 98, 97, 96), "empty": nil}
	for i := range 20 {
		k := Key(fmt.Sprintf("s%02d", i))
		keys = append(keys, k)
		logs[k] = logAllChanges("q", i)
	}
	logs["s07"] = logAllChanges("pq", 975, 2) // dated ahead of the others
	keys = append(keys, "empty")
	r, asks := logAllRouter(keys, logs, nil)
	got, err := logAllRead(r, storage.LogAll{In: storage.Whole(), Files: true, Max: 3})
	if want := []string{"p@s07", "a@main", "b@main"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("LogAll Max 3: %q, %v; want %q", got, err, want)
	}
	for _, k := range keys {
		a := *asks[k]
		batches := 0
		for _, x := range a {
			if x.Max == logAllBatch && x.Files {
				batches++
			}
		}
		if len(a) == 0 || a[0].Max != 1 || a[0].Files {
			t.Errorf("%s first asked %+v; want its bound, one version without files", k, a)
		}
		if read := k == "main" || k == "s07"; (batches == 1) != read || len(a) != 1+batches {
			t.Errorf("%s asked %d batches of %d asks; want one batch: %v", k, batches, len(a), read)
		}
	}
	all, err := logAllRead(r, storage.LogAll{In: storage.Whole()})
	if err != nil || len(all) != 26 || all[0] != "p@s07" || all[25] != "q@s00" {
		t.Errorf("LogAll whole: %q, %v", all, err)
	}
}

// A store whose bound can't be read is asked as without one, never
// skipped as "nothing there": its versions listed in their place.
func TestRouterLogAllAsksAStoreWithoutABound(t *testing.T) {
	t.Parallel()
	asks := map[Key]*[]storage.LogAsk{"main": {}, "dev": {}}
	logs := map[Key][]storage.Change{"main": logAllChanges("xy", 50, 30), "dev": logAllChanges("a", 1)}
	r := New(routerSpaces, Fixed("main", "dev"), func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		s := logAllStore{changes: logs[key], asks: asks[key]}
		if key == "dev" {
			s.oneErr = errors.New("dev's bound unreadable")
		}
		return s, nil
	}, routerRules)
	got, err := logAllRead(r, storage.LogAll{In: storage.Whole()})
	if want := []string{"x@main", "y@main", "a@dev"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("LogAll, dev's bound unreadable: %q, %v; want %q", got, err, want)
	}
	if d := *asks["dev"]; len(d) != 2 || d[1].Max != logAllBatch {
		t.Errorf("dev asked %+v; want its bound, then a batch", d)
	}
}
