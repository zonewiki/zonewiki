package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// landLookBefore: the files of these tests, each as long as a hand's edit
// (keepsTimes).
func landLookBefore() map[string]string {
	return map[string]string{"main/a.md": "# Alfa!\n", "main/b.md": "# Beta!\n", "main/c.md": "# Coda!\n", "main/sub/r.md": "# Room!\n"}
}

// landLookLand: writes landed in st, each path expected as it is now; hand
// called once, as step comes ("write b.md": that write is being placed,
// "sync": the barrier's).
func landLookLand(t *testing.T, st *Store, step string, hand func(), writes ...storage.Write) (storage.Landed, error) {
	t.Helper()
	l := storage.Landing{User: "alice", Message: "Land", Writes: writes}
	seen := map[string]bool{"": true}
	for _, w := range writes {
		for _, rel := range []string{w.Rel, w.From} {
			if !seen[rel] {
				seen[rel] = true
				l.Expect = append(l.Expect, storage.Expect{Rel: rel, At: landLookStamp(t, st, rel)})
			}
		}
	}
	came := false
	st.failAt = func(what, path string) error {
		if what == "write" {
			what += " " + filepath.Base(path)
		}
		if what == step && !came {
			came = true
			hand()
		}
		return nil
	}
	d, err := st.Land(context.Background(), l)
	if step != "" && !came {
		t.Errorf("the step %q never came", step)
	}
	return d, err
}

// landLookStamp: rel's stamp, zero where it isn't there.
func landLookStamp(t *testing.T, st *Store, rel string) storage.Stamp {
	t.Helper()
	info, err := os.Lstat(filepath.Join(st.root, rel))
	if notThere(err) {
		return storage.Stamp{}
	}
	if err != nil {
		t.Fatal(err)
	}
	return storage.FileStamp(info)
}

// linked: a link in the place of the file at path, to one with the edit.
func (h disturbedHand) linked(path string) {
	h.must(os.WriteFile(path+".hand", []byte("# Hand!\n"), 0o644))
	h.must(errors.Join(os.Remove(path), os.Symlink(filepath.Base(path)+".hand", path)))
}

// folder: a folder in the place of the file at path.
func (h disturbedHand) folder(path string) {
	h.must(errors.Join(os.Remove(path), os.Mkdir(path, 0o755)))
}

// landLookHolds: st's files are before's, but for those of changed ("-":
// none).
func landLookHolds(t *testing.T, st *Store, changed map[string]string) {
	t.Helper()
	before := landLookBefore()
	for _, rel := range []string{"main/a.md", "main/b.md", "main/c.md", "main/sub/r.md", "main/m.md", "main/n.md", "main/o.md"} {
		want, ok := changed[rel]
		if !ok {
			want, ok = before[rel]
		}
		if !ok {
			want = "-"
		}
		got := "-"
		if b, err := os.ReadFile(filepath.Join(st.root, rel)); err == nil {
			got = string(b)
		}
		if got != want {
			t.Errorf("%s holds %q, want %q", rel, got, want)
		}
	}
}

// A file edited by hand while a landing places those before it isn't
// written over: the landing is refused as changed and taken back whole,
// nothing committed, noted or kept. One that can't be looked at refuses it
// with that error, never as changed.
func TestGitstoreALandingLooksAtEachFileBeforeItPlacesIt(t *testing.T) {
	text := storagetest.Text("new\n")
	a, b := storage.Write{Rel: "main/a.md", Text: text}, storage.Write{Rel: "main/b.md", Text: text}
	durable, mayFail := a, b
	durable.Durable, mayFail.MayFail = true, true
	am, bn := storage.Write{Rel: "main/m.md", From: "main/a.md"}, storage.Write{Rel: "main/n.md", From: "main/b.md"}
	const hand = "# Hand!\n"
	type hands = func(disturbedHand, string)
	for name, c := range map[string]struct {
		writes []storage.Write
		step   string
		hand   hands
		rel    string // whose file is edited
		holds  string // what it holds then
	}{
		"replaced":                       {[]storage.Write{a, b}, "write a.md", disturbedHand.replaces, "main/b.md", hand},
		"written into, its times kept":   {[]storage.Write{a, b}, "write a.md", disturbedHand.keepsTimes, "main/b.md", hand},
		"deleted":                        {[]storage.Write{a, b}, "write a.md", disturbedHand.deletes, "main/b.md", "-"},
		"a link in its place":            {[]storage.Write{a, b}, "write a.md", disturbedHand.linked, "main/b.md", "# Hand!\n"},
		"a folder in its place":          {[]storage.Write{a, b}, "write a.md", disturbedHand.folder, "main/b.md", "-"},
		"made where none was":            {[]storage.Write{a, {Rel: "main/n.md", Text: text}}, "write a.md", disturbedHand.replaces, "main/n.md", hand},
		"a removal's":                    {[]storage.Write{a, {Rel: "main/sub/r.md"}}, "write a.md", disturbedHand.replaces, "main/sub/r.md", hand},
		"a move's":                       {[]storage.Write{am, bn}, "write m.md", disturbedHand.replaces, "main/b.md", hand},
		"at a move's place":              {[]storage.Write{am, bn}, "write m.md", disturbedHand.replaces, "main/n.md", hand},
		"one that may fail":              {[]storage.Write{a, mayFail}, "write a.md", disturbedHand.replaces, "main/b.md", hand},
		"while a barrier syncs":          {[]storage.Write{durable, b}, "sync", disturbedHand.replaces, "main/b.md", hand},
		"one that can't be looked at":    {[]storage.Write{a, {Rel: "main/sub/r.md"}}, "write a.md", disturbedHand.loops, "main/sub/r.md", "-"},
		"placed, then deleted, as named": {[]storage.Write{durable, a}, "sync", disturbedHand.deletes, "main/a.md", "# Alfa!\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, landLookBefore())
			d, err := landLookLand(t, st, c.step, func() { c.hand(disturbedHand{t}, filepath.Join(st.root, c.rel)) }, c.writes...)
			looks := c.holds == "-" && c.rel == "main/sub/r.md"
			if err == nil || errors.Is(err, storage.ErrChanged) == looks || errors.Is(err, storage.ErrNotCommitted) || looks && !strings.Contains(err.Error(), "can't be told") {
				t.Errorf("%v; want it refused, as changed: %v", err, !looks)
			}
			if len(d.Written) != 0 || d.Version != "" || len(drafts.by) != 0 {
				t.Errorf("%+v, drafts %v; want nothing written", d, drafts.by)
			}
			landLookHolds(t, st, map[string]string{c.rel: c.holds})
			if left := gitAsideLeft(t, st); len(left) != 0 {
				t.Errorf(".zone/aside holds %q", left)
			}
		})
	}
}

// An edit of a file already placed and one of a file still to come both
// stay: the take-back leaves the first (ErrTakeBack, its old text kept),
// and names it alone, as the landing wrote nothing into the other.
// With a barrier it stops there, so what was placed before stays new. A file
// named twice and edited between its writes is such a one, also where the
// caller expects nothing of it.
func TestGitstoreALandingKeepsTheEditsOfPlacedAndLateFiles(t *testing.T) {
	text := storagetest.Text("new\n")
	a, b, late := storage.Write{Rel: "main/a.md", Text: text}, storage.Write{Rel: "main/b.md", Text: text}, storage.Write{Rel: "main/c.md", Text: text}
	aDurable, bDurable := a, b
	aDurable.Durable, bDurable.Durable = true, true
	const hand = "# Hand!\n"
	for name, c := range map[string]struct {
		writes  []storage.Write
		step    string
		edited  []string
		holds   map[string]string
		written []string
		kept    []string
	}{
		"placed and late":    {[]storage.Write{a, b, late}, "write b.md", []string{"main/a.md", "main/c.md"}, map[string]string{"main/a.md": hand, "main/c.md": hand}, []string{"main/a.md"}, []string{"# Alfa!\n"}},
		"with a barrier":     {[]storage.Write{a, bDurable, late}, "sync", []string{"main/b.md", "main/c.md"}, map[string]string{"main/a.md": "new\n", "main/b.md": hand, "main/c.md": hand}, []string{"main/a.md", "main/b.md"}, []string{"# Alfa!\n", "# Beta!\n"}},
		"between two writes": {[]storage.Write{aDurable, a}, "sync", []string{"main/a.md"}, map[string]string{"main/a.md": hand}, []string{"main/a.md"}, []string{"# Alfa!\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, landLookBefore())
			d, err := landLookLand(t, st, c.step, func() {
				for _, rel := range c.edited {
					disturbedHand{t}.replaces(filepath.Join(st.root, rel))
				}
			}, c.writes...)
			if !errors.Is(err, storage.ErrTakeBack) || errors.Is(err, storage.ErrChanged) || !slices.Equal(d.Written, c.written) || len(drafts.by) != len(c.written) {
				t.Errorf("%+v, %v, drafts %v; want %q left", d, err, drafts.by, c.written)
			}
			landLookHolds(t, st, c.holds)
			if kept := takeBackKept(t, st); !slices.Equal(kept, c.kept) {
				t.Errorf("kept %q, want %q", kept, c.kept)
			}
		})
	}
}

// A file the landing placed that can't be looked at as it is named again
// refuses it, and never as changed; without an Expect too.
func TestGitstoreALandingLooksAtWhatItPlacedItself(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, landLookBefore())
	path := filepath.Join(st.root, "main/sub/r.md")
	st.failAt = func(what, _ string) error {
		if what == "sync" {
			disturbedHand{t}.loops(path)
		}
		return nil
	}
	w := storage.Write{Rel: "main/sub/r.md", Text: storagetest.Text("one\n"), Durable: true}
	_, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land", Writes: []storage.Write{w, {Rel: w.Rel, Text: storagetest.Text("two\n")}}})
	if !errors.Is(err, storage.ErrTakeBack) || errors.Is(err, storage.ErrChanged) || !strings.Contains(err.Error(), "what the landing put there can't be looked at") {
		t.Errorf("%v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "main/sub.was/r.md")); string(b) != "one\n" {
		t.Errorf("r.md holds %q", b)
	}
}

// Setting a file aside or moving it changes the change time all its hard
// links share: the landing's own doing, no edit, or it would be refused at
// every try. An edit through one of the names is still seen.
func TestGitstoreALandingOfHardLinkedFiles(t *testing.T) {
	text := storagetest.Text("new\n")
	a, b := storage.Write{Rel: "main/a.md", Text: text}, storage.Write{Rel: "main/b.md", Text: text}
	am, bn := storage.Write{Rel: "main/m.md", From: "main/a.md"}, storage.Write{Rel: "main/n.md", From: "main/b.md"}
	for name, c := range map[string]struct {
		writes []storage.Write
		step   string
		hand   func(disturbedHand, string)
		holds  map[string]string
	}{
		"both written":             {[]storage.Write{a, b}, "", nil, map[string]string{"main/a.md": "new\n", "main/b.md": "new\n"}},
		"one moved, one written":   {[]storage.Write{am, b}, "", nil, map[string]string{"main/a.md": "-", "main/m.md": "# Alfa!\n", "main/b.md": "new\n"}},
		"both moved":               {[]storage.Write{am, bn}, "", nil, map[string]string{"main/a.md": "-", "main/b.md": "-", "main/m.md": "# Alfa!\n", "main/n.md": "# Alfa!\n"}},
		"both written, one edited": {[]storage.Write{a, b}, "write a.md", disturbedHand.appends, map[string]string{"main/a.md": "# Alfa!\nby hand\n", "main/b.md": "# Alfa!\nby hand\n"}},
		"one edited, as long": {[]storage.Write{a, b}, "write a.md", func(h disturbedHand, path string) {
			time.Sleep(20 * time.Millisecond) // past a coarse clock's tick
			h.must(os.WriteFile(path, []byte("# Hand!\n"), 0o644))
		}, map[string]string{"main/a.md": "# Hand!\n", "main/b.md": "# Hand!\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, landLookBefore())
			pa, pb := filepath.Join(st.root, "main/a.md"), filepath.Join(st.root, "main/b.md")
			if err := errors.Join(os.Remove(pb), os.Link(pa, pb)); err != nil {
				t.Skip("no hard links here:", err)
			}
			_, err := landLookLand(t, st, c.step, func() { c.hand(disturbedHand{t}, pb) }, c.writes...)
			if errors.Is(err, storage.ErrChanged) != (c.step != "") || c.step == "" && err != nil {
				t.Errorf("%v", err)
			}
			landLookHolds(t, st, c.holds)
		})
	}
}

// A write that may fail and did, once its old file was set aside, has
// changed only that file's change time: a later write of it isn't refused.
func TestGitstoreALandingWritesAgainWhatFailedOnceSetAside(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, landLookBefore())
	d, err := landLookLand(t, st, "write a.md", func() { // the first text's temp taken away: its placing fails
		es, err := os.ReadDir(filepath.Join(st.root, "main"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			path := filepath.Join(st.root, "main", e.Name())
			if b, _ := os.ReadFile(path); string(b) == "one\n" {
				disturbedHand{t}.deletes(path)
			}
		}
	}, storage.Write{Rel: "main/a.md", Text: storagetest.Text("one\n"), MayFail: true}, storage.Write{Rel: "main/b.md", Text: storagetest.Text("new\n"), Durable: true},
		storage.Write{Rel: "main/a.md", Text: storagetest.Text("two\n")})
	if err != nil || len(d.Failed) != 1 {
		t.Errorf("%+v, %v; want the first write failed alone", d, err)
	}
	landLookHolds(t, st, map[string]string{"main/a.md": "two\n", "main/b.md": "new\n"})
}

// The landing's own change of a change time excuses no edit made before it
// first looked at the file: what it found must be what was expected.
func TestGitstoreALandingsOwnChangeTimeExcusesNoEarlierEdit(t *testing.T) {
	t.Parallel()
	for _, edited := range []bool{false, true} {
		st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, landLookBefore())
		path := filepath.Join(st.root, "main/a.md")
		p, err := st.plan(storage.Landing{Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("new\n")}},
			Expect: []storage.Expect{{Rel: "main/a.md", At: landLookStamp(t, st, "main/a.md")}}})
		if err != nil {
			t.Fatal(err)
		}
		if edited {
			disturbedHand{t}.keepsTimes(path)
		}
		if err := p.lookBefore(); err != nil {
			t.Fatal(err)
		}
		if _, err := p.setAside(0, false); err != nil {
			t.Fatal(err)
		}
		if err := p.look(0); errors.Is(err, storage.ErrChanged) != edited || !edited && err != nil {
			t.Errorf("edited %v: %v", edited, err)
		}
		p.drop()
	}
}
