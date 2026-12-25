package taskfiles

import (
	"errors"
	"path"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// registryOrderCases: x goes from the list board to another, the registry
// holding the lists was and then now; lands: the writes in their order.
var registryOrderCases = []struct {
	name, was, to, now string
	lands              []string
}{
	{"the list made", "board", "next", "board next", []string{"lists: board next", "next", "board gone"}},
	{"board deleted", "board next", "next", "next", []string{"next", "lists: next", "board gone"}},
	{"board deleted, general made", "board", "general", "general", []string{"lists: board general", "general", "lists: general", "board gone"}},
}

func registryOrderOf(names string) *Registry {
	r := &Registry{}
	for _, name := range strings.Fields(names) {
		r.Lists = append(r.Lists, &List{Name: name})
	}
	return r
}

// registryOrderSaid: each of ws: a registry's lists, or the list of a task
// file and whether it is taken away.
func registryOrderSaid(ws []storage.Write) []string {
	var out []string
	for _, w := range ws {
		said := path.Base(path.Dir(w.Rel))
		if path.Base(w.Rel) == "lists.json" {
			said = "lists:"
			r, _ := ParseRegistry([]byte(*w.Text))
			for _, l := range r.Lists {
				said += " " + l.Name
			}
		} else if w.Removes() {
			said += " gone"
		}
		out = append(out, said)
	}
	return out
}

// registryOrderMove: x moved from board to the list to with the registry
// now, in one write; pending: whether the registry is after it.
func registryOrderMove(t *testing.T, f *fixture, to, now string) (pending bool, err error) {
	t.Helper()
	f.Lock()
	defer f.Unlock()
	regs, err := f.WriteListsOf(taskmodel.SharedOwner(), registryOrderOf(now))
	if err != nil {
		t.Fatal(err)
	}
	active, closed, err := f.ReadForWriteLocked(asker.User("alice"))
	if err != nil {
		t.Fatal(err)
	}
	pick(active, closed, "x").List = to
	err = f.WriteBothLocked(asker.User("alice"), active, closed, "Move", regs...)
	return f.Pending(regs...), err
}

func registryOrderStore(t *testing.T, was string) *fixture {
	t.Helper()
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("board", task("x", taskmodel.SharedOwner(), ""))}, nil, "Make")
	f.Lock()
	defer f.Unlock()
	if _, err := pendingListsLanded(f.Store, taskmodel.SharedOwner(), registryOrderOf(was)); err != nil {
		t.Fatal(err)
	}
	return f
}

// A registry lands so that a kill between any two files leaves each task on
// a list there is: a list made before the tasks that go to it, one deleted
// after they left it, and one that does both twice, once at each place.
func TestARegistryLandsSoThatEveryTaskKeepsAList(t *testing.T) {
	for _, c := range registryOrderCases {
		f := registryOrderStore(t, c.was)
		var got []string
		land := f.Land
		f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
			got = registryOrderSaid(l.Writes)
			return land(user, message, in, tasks, l)
		}
		if pending, err := registryOrderMove(t, f, c.to, c.now); err != nil || pending || !slices.Equal(got, c.lands) {
			t.Errorf("%s: landed %q (%v, pending %v), want %q", c.name, got, err, pending, c.lands)
		}
		if got, want := registryOrderNames(f), strings.Fields(c.now); !slices.Equal(got, want) {
			t.Errorf("%s: the lists are %q, want %q", c.name, got, want)
		}
	}
}

func registryOrderNames(f *fixture) []string {
	var names []string
	for _, l := range f.ReadLists(taskmodel.SharedOwner()).Lists {
		names = append(names, l.Name)
	}
	return names
}

// A list's delete across stores whose tasks are in their new file while the
// registry's loss failed, whatever the error, isn't said to be made: the
// list is there still, and the answer says so.
func TestADeleteWhoseRegistryFailedSaysTheListIsStillThere(t *testing.T) {
	for _, c := range registryOrderCases[1:] {
		for _, failed := range []error{errors.New("no space left on device"), storage.ErrChanged} {
			f := registryOrderStore(t, c.was)
			var moves []OpenMove
			f.OpenMoves = func() ([]OpenMove, error) { return moves, nil }
			land := f.Land
			f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
				if len(moves) > 0 {
					return storage.Landed{}, failed // the registry alone
				}
				left := landedRels(l)
				l.Writes = l.Writes[:slices.Index(c.lands, c.to)+1]
				d, err := land(user, message, in, tasks, l)
				if err != nil {
					return d, err
				}
				moves = []OpenMove{{ID: "s1", Placed: []string{"main/_tasks/lists/" + c.to + "/tasks.json"}, Open: slices.DeleteFunc(left, func(rel string) bool { return !strings.Contains(rel, "/board/") }), Moved: []string{"x"}}}
				return d, madeInPartErr{failed}
			}
			pending, err := registryOrderMove(t, f, c.to, c.now)
			if want := refusal.RefuseAs(refusal.RefusedConflict, msgListStays); err == nil || err.Error() != want.Error() || !pending {
				t.Errorf("%s, %v: answered %v (pending %v), want %v", c.name, failed, err, pending, want)
			}
			if !slices.Contains(registryOrderNames(f), "board") {
				t.Errorf("%s, %v: board is gone", c.name, failed)
			}
		}
	}
}
