package taskfiles

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// archiveStoresFixture: a store whose owners' task files lie in stores
// of their own (StoreOf): the shared tasks in main, alice's in
// ~/alice/home, bob's in none (an error); each owner with a task closed
// in an earlier month (2026-02) and one of this one in closed.json. The
// open moves each write reads are counted in asked.
func archiveStoresFixture(t *testing.T) (f *fixture, asked *int) {
	t.Helper()
	f = newStore(t, "alice", "bob")
	f.StoreOf = func(o Owner) (storage.StoreKey, error) {
		switch {
		case o.Shared():
			return "main", nil
		case o == taskmodel.UserOwner("alice"):
			return "~/alice/home", nil
		}
		return "", errors.New("no store: " + o.String())
	}
	asked = new(int)
	f.OpenMoves = func() ([]OpenMove, error) {
		*asked++
		return nil, nil
	}
	for owner, id := range map[Owner]string{taskmodel.SharedOwner(): "s", taskmodel.UserOwner("alice"): "a", taskmodel.UserOwner("bob"): "b"} {
		f.putTasks(t, f.ClosedPath(owner), []*Task{task(id+"-spring", owner, "2026-02-03T10:00:00"), task(id+"-new", owner, "2026-06-01T08:00:00")})
	}
	return f, asked
}

// archiveStoresOf: the owners shared and alice, as EveryOwner gives
// them (bob left out: he is no store's).
func archiveStoresOf(f *fixture) []Owner {
	return slices.DeleteFunc(f.EveryOwner(), func(o Owner) bool { return o == taskmodel.UserOwner("bob") })
}

// Owners of two stores in one call: two landings, main's then
// ~/alice/home's (the keys' order), each a whole write of its own: the
// second names none of the first's files or tasks, and reads the open
// moves anew (what the first kept is forgotten at its end).
func TestArchiveStoresOneLandingPerStore(t *testing.T) {
	f, asked := archiveStoresFixture(t)
	if err := f.ArchiveOldClosed(archiveStoresOf(f), rewrittenWords, archivedWords); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"|Archive closed tasks|_tasks/closed-2026-02.json _tasks/closed.json",
		"|Archive closed tasks|spaces/~/alice/_tasks/closed-2026-02.json spaces/~/alice/_tasks/closed.json",
	}
	if !slices.Equal(f.commits, want) {
		t.Fatalf("landings %q, want %q", f.commits, want)
	}
	if len(f.touched) != 2 || slices.ContainsFunc(f.touched[1], func(id string) bool { return !strings.HasPrefix(id, "a-") }) {
		t.Errorf("the tasks each landing names: %q", f.touched)
	}
	if *asked != 2 {
		t.Errorf("the open moves read %d times, want once per landing", *asked)
	}
	for rel, want := range map[string][]string{"_tasks/closed-2026-02.json": {"s-spring"}, "spaces/~/alice/_tasks/closed-2026-02.json": {"a-spring"}} {
		if got := f.ids(t, rel); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
}

// The second store's files unreadable: the first store is archived, the
// second left as it was, and the call's error says so (the start then
// doesn't take the files for filed).
func TestArchiveStoresSecondUnreadable(t *testing.T) {
	f, _ := archiveStoresFixture(t)
	f.put(t, "spaces/~/alice/_tasks/closed.json", "[{not json")
	err := f.ArchiveOldClosed(archiveStoresOf(f), rewrittenWords, archivedWords)
	if err == nil {
		t.Error("no error for the unreadable store")
	}
	if want := []string{"|Archive closed tasks|_tasks/closed-2026-02.json _tasks/closed.json"}; !slices.Equal(f.commits, want) {
		t.Errorf("landings %q, want %q", f.commits, want)
	}
	if got := f.ids(t, "_tasks/closed-2026-02.json"); !slices.Equal(got, []string{"s-spring"}) {
		t.Errorf("main's archive: %v", got)
	}
	if got, _ := f.read("spaces/~/alice/_tasks/closed.json"); got != "[{not json" {
		t.Errorf("alice's file: %q", got)
	}
}

// An owner of no store is an error, nothing of theirs written; the
// others' stores still land.
func TestArchiveStoresOwnerOfNoStore(t *testing.T) {
	f, _ := archiveStoresFixture(t)
	before, err := f.read("spaces/~/bob/_tasks/closed.json")
	if err != nil {
		t.Fatal(err)
	}
	err = f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	if err == nil || !strings.Contains(err.Error(), "no store") {
		t.Errorf("the error: %v", err)
	}
	if len(f.commits) != 2 || strings.Contains(strings.Join(f.commits, "\n"), "bob") {
		t.Errorf("landings %q, want main's and alice's, none of bob's", f.commits)
	}
	if after, _ := f.read("spaces/~/bob/_tasks/closed.json"); after != before {
		t.Errorf("bob's file rewritten:\n%s", after)
	}
	if slices.Contains(f.names(t), "spaces/~/bob/_tasks/closed-2026-02.json") {
		t.Error("bob's archive written")
	}
}
