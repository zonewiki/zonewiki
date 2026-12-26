package store

// A move's pairing (moves.go) on two repositories, main and dev
// (routedStore): written once after the last part, read back for the
// versions it names alone; a forged, mismatched or unreadable one is
// no pair.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// movePairingHead: r's head commit.
func movePairingHead(r *repo) storage.Version {
	return storage.Version(strings.TrimSpace(r.RunGit("rev-parse", "HEAD").Stdout))
}

// movePairingLand: main/index.md moved to dev/moved.md with its pairing
// (sequenceIntentMove); the sequence's id.
func movePairingLand(t *testing.T, st *Store) string {
	t.Helper()
	s, err := st.LandSequence(t.Context(), sequenceIntentMove(t, st), sequenceIntentMoveSays())
	if err != nil || s.ID == "" {
		t.Fatalf("%+v, %v", s, err)
	}
	return s.ID
}

// The move's pairing is .zone/moves/<id>.json (0600, its folder 0700),
// written after the last part, the intent gone: the id, user, when, the
// pairs, main's version that took the old name away and dev's that made
// the new one, each commit marked with the id. It is read back for
// either version; the same pairing written again is done, another for
// the id refused, the file as it was; a sequence without pairs writes
// none.
func TestMovePairingWrittenOnceAndRead(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	id := movePairingLand(t, st)
	path := st.StatePath(movesFolder, id+".json")
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pairing %v, %v, want 0600", fi, err)
	}
	if fi, err := os.Stat(filepath.Dir(path)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("moves folder %v, %v, want 0700", fi, err)
	}
	b, err := os.ReadFile(path)
	var p MovePairing
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	from, to := MoveSide{Store: "main", Version: movePairingHead(main)}, MoveSide{Store: "dev", Version: movePairingHead(dev)}
	if err != nil || p.ID != id || p.User != "alice" || p.At == "" || p.From != from || p.To != to ||
		!slices.Equal(p.Pairs, [][2]string{{"main/index.md", "dev/moved.md"}}) {
		t.Errorf("pairing %+v, %v; want from %+v, to %+v", p, err, from, to)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
	for _, r := range []*repo{main, dev} {
		if m := history.CommitMarkOfMessage(sequenceLastMessage(r)); m.Move != id || m.Step != "" {
			t.Errorf("%s's commit marked %+v, want move %s", r.key, m, id)
		}
	}
	for _, side := range []MoveSide{from, to} {
		if got, ok := st.MovePairingOf(side.Store, side.Version, id); !ok || got.ID != id || got.From != from || got.To != to {
			t.Errorf("MovePairingOf(%+v) = %+v, %v", side, got, ok)
		}
	}
	if err := st.writeMovePairing(p); err != nil {
		t.Errorf("the same pairing written again (the start's): %v, want done", err)
	}
	again := p
	again.User = "mallory"
	if err := st.writeMovePairing(again); !errors.Is(err, fs.ErrExist) {
		t.Errorf("another pairing for the id: %v, want refused as there", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(b) {
		t.Errorf("pairing after a second write:\n%s\nwas\n%s", after, b)
	}
	if _, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/n.md", "n"), routedText("dev/n.md", "n"),
	}}, sequenceSays(SequenceMove)); err != nil {
		t.Fatal(err)
	}
	if es, err := os.ReadDir(filepath.Dir(path)); err != nil || len(es) != 1 {
		t.Errorf("pairings %v, %v, want the move's alone", es, err)
	}
}

// A pairing is found only for the commit it names: an id with no file,
// one that isn't an id (a path, upper case, empty), a store or version
// not the pairing's, a file of another id's pairing, a file that
// doesn't parse or can't be read: no pair. A pairing missing when asked
// is found once written (a miss is not kept).
func TestMovePairingForgedIDNoPair(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	before := movePairingHead(main)
	id := movePairingLand(t, st)
	mainV, devV := movePairingHead(main), movePairingHead(dev)
	path := st.StatePath(movesFolder, id+".json")
	for _, c := range []struct {
		key     storage.StoreKey
		version storage.Version
		id      string
	}{
		{"main", mainV, "00000000000000aa"},
		{"main", mainV, "../moves/" + id},
		{"main", mainV, "A" + id[1:]}, // upper case: never id, whatever its digits
		{"main", mainV, ""},
		{"main", before, id},
		{"main", devV, id},
		{"dev", mainV, id},
		{"main", "", id},
	} {
		if p, ok := st.MovePairingOf(c.key, c.version, c.id); ok {
			t.Errorf("MovePairingOf(%s, %s, %q) = %+v, want no pair", c.key, c.version, c.id, p)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const other = "00000000000000bb"
	if err := os.WriteFile(st.StatePath(movesFolder, other+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if p, ok := st.MovePairingOf("main", mainV, other); ok {
		t.Errorf("another id's pairing copied: %+v, want no pair", p)
	}
	for name, text := range map[string]string{"00000000000000cc": "{not json", "00000000000000dd": ""} {
		if err := os.WriteFile(st.StatePath(movesFolder, name+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if p, ok := st.MovePairingOf("main", mainV, name); ok {
			t.Errorf("a pairing %q: %+v, want no pair", text, p)
		}
	}
	const folder = "00000000000000ee"
	if err := os.Mkdir(st.StatePath(movesFolder, folder+".json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if p, ok := st.MovePairingOf("main", mainV, folder); ok {
		t.Errorf("an unreadable pairing: %+v, want no pair", p)
	}
	const late = "00000000000000ff"
	if _, ok := st.MovePairingOf("main", mainV, late); ok {
		t.Fatal("a pairing not yet written found")
	}
	if err := st.writeMovePairing(MovePairing{ID: late, From: MoveSide{Store: "main", Version: mainV}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.MovePairingOf("main", mainV, late); !ok {
		t.Error("a pairing written after a miss not found")
	}
	if err := st.writeMovePairing(MovePairing{ID: "../x"}); err == nil {
		t.Error("a pairing with a path for its id written")
	}
}

// Where the pairing can't be written (a file where its folder goes),
// the move stands and its intent is kept, all landed, for the start to
// write the pairing.
func TestMovePairingNotWrittenKeepsIntent(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	if err := os.MkdirAll(st.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath(movesFolder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	id := movePairingLand(t, st)
	dir, f := sequenceIntentOf(t, st)
	if filepath.Base(dir) != id || !slices.Equal(sequenceIntentStates(f), []string{partLanded, partLanded}) {
		t.Errorf("intent %s %+v, want %s all landed", dir, f.Parts, id)
	}
}

// The pairing's write: refused for an id that isn't one, where its
// folder can't be made, or a folder or a pairing that can't be read
// stands at its name; nothing is left beside it.
func TestMovePairingWriteRefusals(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	const id = "00000000000000aa"
	p := MovePairing{ID: id, From: MoveSide{Store: "main", Version: "v"}}
	if err := st.writeMovePairing(MovePairing{ID: "0123"}); err == nil {
		t.Error("a pairing with a short id written")
	}
	if err := os.MkdirAll(st.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath(movesFolder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.writeMovePairing(p); err == nil {
		t.Error("written with a file where the moves' folder goes")
	}
	if err := os.Remove(st.StatePath(movesFolder)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(st.StatePath(movesFolder, id+".json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := st.writeMovePairing(p); err == nil {
		t.Error("written over a folder at its name")
	}
	const torn = "00000000000000bb"
	if err := os.WriteFile(st.StatePath(movesFolder, torn+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.ID = torn
	if err := st.writeMovePairing(p); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over a pairing that doesn't parse: %v, want refused as there", err)
	}
	es, err := os.ReadDir(st.StatePath(movesFolder))
	if err != nil || len(es) != 2 {
		t.Errorf("moves' folder %v, %v, want the two placed there alone", es, err)
	}
}

// A pairing already there with the same bytes but readable by others
// (a write whose chmod failed before) is made 0600 when written again.
func TestMovePairingAgainMadePrivate(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	p := MovePairing{ID: "00000000000000cc", From: MoveSide{Store: "main", Version: "v"}}
	if err := st.writeMovePairing(p); err != nil {
		t.Fatal(err)
	}
	path := st.StatePath(movesFolder, p.ID+".json")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.writeMovePairing(p); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pairing %v, %v, want 0600", fi, err)
	}
}

// A move whose pairs' old rels, or new ones, lie in different stores
// names no two sides: no pairing is written, and the intent goes as
// for any sequence landed.
func TestMovePairingPairsInTwoStoresNone(t *testing.T) {
	st, _, _, _ := routedStore(t)
	seq := sequenceIntentMoveSays()
	seq.Pairs = append(seq.Pairs, [2]string{"dev/other.md", "dev/moved.md"})
	var s SequenceLanded
	var err error
	logged := openStoreStderr(t, func() { s, err = st.LandSequence(t.Context(), sequenceIntentMove(t, st), seq) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logged, "a move "+s.ID+" landed, no pairing written: ") || !strings.Contains(logged, errPairsApart.Error()) {
		t.Errorf("logged %q, want the move %s and its pairs apart", logged, s.ID)
	}
	if _, err := os.Stat(st.StatePath(movesFolder)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("moves' folder: %v, want none", err)
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}

// A move whose loss was refused as changed (Left) or failed otherwise
// (Pending) writes no pairing: the old copy is still there.
func TestMovePairingNoneWithALossLeftOrPending(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(*testing.T, *Store, *repo) context.Context{
		"left": func(t *testing.T, st *Store, main *repo) context.Context {
			st.Steps = func(step Step, _ Landing) error {
				if step == StepPart && sequenceFile(main, "main/index.md") == "# main\n" {
					return os.WriteFile(filepath.Join(main.dir(), "index.md"), []byte("# edited\n"), 0o644)
				}
				return nil
			}
			return t.Context()
		},
		"pending": func(t *testing.T, st *Store, _ *repo) context.Context {
			return sequenceIntentCancelAt(t, st, StepPart, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, _, _ := routedStore(t)
			s, _ := st.LandSequence(stop(t, st, main), sequenceIntentMove(t, st), sequenceIntentMoveSays())
			if len(s.Left)+len(s.Pending) != 1 {
				t.Fatalf("%+v, want main's loss left or pending", s)
			}
			if _, err := os.Stat(st.StatePath(movesFolder)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("moves' folder: %v, want none", err)
			}
		})
	}
}

// The cache holds at most movePairingsMost pairings: the one read past
// that starts it again, and every pairing is still found.
func TestMovePairingCacheStartsAgainWhenFull(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	ids := make([]string, movePairingsMost+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("%016x", i+1)
		if err := st.writeMovePairing(MovePairing{ID: ids[i], To: MoveSide{Store: "dev", Version: "v"}}); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range ids {
		if _, ok := st.MovePairingOf("dev", "v", id); !ok {
			t.Fatalf("pairing %s not found", id)
		}
		if n := len(st.moves.by); n != min(i+1, movePairingsMost) && !(i == movePairingsMost && n == 1) {
			t.Fatalf("after %d read, %d cached", i+1, n)
		}
	}
	if n := len(st.moves.by); n != 1 {
		t.Errorf("%d cached after the one past the most, want 1", n)
	}
}

// A side noted without a version (its part in place before its commit
// was known) is found for a version of its store all the same, from
// either side: the commit there carries the id, and history pairs it
// both ways; the other side is found by its own version alone, and no
// version of a third store nor an empty one finds either.
func TestMovePairingOfASideWithoutVersion(t *testing.T) {
	t.Parallel()
	st, main, _, _ := routedStore(t)
	const id = "0123456789abcdef"
	mainV := movePairingHead(main)
	p := MovePairing{ID: id, User: "alice", From: MoveSide{Store: "main", Version: mainV}, To: MoveSide{Store: "dev"},
		Pairs: [][2]string{{"main/a.md", "dev/a.md"}}}
	if err := st.writeMovePairing(p); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key     storage.StoreKey
		version storage.Version
		found   bool
	}{
		{"main", mainV, true},
		{"dev", "1111111111111111111111111111111111111111", true},
		{"main", "1111111111111111111111111111111111111111", false},
		{"dev", "", false},
		{"~/alice/home", mainV, false},
	} {
		if got, ok := st.MovePairingOf(c.key, c.version, id); ok != c.found || ok && got.To != p.To {
			t.Errorf("MovePairingOf(%s, %s) = %+v, %v; want found %v", c.key, c.version, got, ok, c.found)
		}
	}
}
