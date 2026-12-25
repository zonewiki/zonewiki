package taskfiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// A file that loses a task and can't be read when the write comes to it
// (changed on the host since the write read it) refuses the write whole:
// it is neither overwritten nor taken for empty, and the task's new file
// isn't written either (all or none).
func TestAFileThatLosesATaskAndCantBeReadRefuses(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("shop", task("o1", taskmodel.SharedOwner(), "")), in("shop", task("o2", taskmodel.SharedOwner(), ""))}, nil, "Make")
	f.Lock()
	active, closed, err := f.ReadForWriteLocked(asker.User("alice"))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range active {
		if x.ID == "o1" {
			x.List = "garden"
		}
	}
	f.put(t, "main/_tasks/lists/shop/tasks.json", "{")
	err = f.WriteBothLocked(asker.User("alice"), active, closed, "Move")
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) {
		t.Errorf("the write: %v", err)
	}
	if got := f.text(t, "main/_tasks/lists/shop/tasks.json"); got != "{" {
		t.Errorf("the unreadable file was overwritten: %q", got)
	}
	if got := f.text(t, "main/_tasks/lists/garden/tasks.json"); got != "" {
		t.Errorf("the task's new file was written: %q", got)
	}
}

// An ordinary change of one task (it moves nowhere) reads no archive and
// no closed file it doesn't hold, and writes its own file alone.
func TestAnOrdinaryChangeReadsAndWritesItsFileAlone(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("shop", task("o1", taskmodel.SharedOwner(), "")), in("home", task("o2", taskmodel.SharedOwner(), ""))},
		[]*Task{in("shop", task("c1", taskmodel.SharedOwner(), "2026-06-01T09:00:00")), in("shop", task("c2", taskmodel.SharedOwner(), "2025-02-01T09:00:00"))}, "Make")
	f.ForgetParsed()
	f.commits = nil
	f.one(t, "alice", "o1", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
		for _, x := range active {
			if x.ID == "o1" {
				x.Title = "Another"
			}
		}
		return active, closed
	})
	if want := "alice|Retitle|main/_tasks/lists/shop/tasks.json"; len(f.commits) != 1 || f.commits[0] != want {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	if f.KeepsParsed(filepath.Join(f.root, "main/_tasks/lists/shop/closed-2025-02.json")) {
		t.Error("an archive was read")
	}
}

// benchWiki: a store with 30 groups beside the shared tasks, each with 10
// lists of 40 open tasks and 24 months of archives of 20 tasks each.
func benchWiki(b *testing.B) (*fixture, string) {
	f := newStore(b, "alice")
	var groups []string
	for g := range 30 {
		groups = append(groups, fmt.Sprintf("g%02d", g))
	}
	f.Groups = func(asker.Asker) []string { return groups }
	f.Folder = keptIn
	var first string
	for _, o := range append([]Owner{taskmodel.SharedOwner()}, func() (out []Owner) {
		for _, g := range groups {
			out = append(out, taskmodel.SpaceOwner(g))
		}
		return
	}()...) {
		for l := range 10 {
			list := fmt.Sprintf("list%d", l)
			var open []*Task
			for i := range 40 {
				x := in(list, task(fmt.Sprintf("%s-%s-o%d", o, list, i), o, ""))
				x.Description = "A description of some length, as tasks have one."
				open = append(open, x)
				if first == "" {
					first = x.ID
				}
			}
			if err := Write(openIn(f.dirOf(o, list)), open, false); err != nil {
				b.Fatal(err)
			}
			for m := range 24 {
				month := fmt.Sprintf("%04d-%02d", 2024+m/12, m%12+1)
				var shut []*Task
				for i := range 20 {
					shut = append(shut, in(list, task(fmt.Sprintf("%s-%s-%s-%d", o, list, month, i), o, month+"-05T10:00:00")))
				}
				if err := Write(archiveIn(f.dirOf(o, list), month), shut, false); err != nil {
					b.Fatal(err)
				}
			}
		}
	}
	return f, first
}

// BenchmarkAnOrdinaryChange: one task's title changed, as UpdateTask
// writes it, in a wiki of many spaces and months: the files parsed, the
// files written, the time.
func BenchmarkAnOrdinaryChange(b *testing.B) {
	f, id := benchWiki(b)
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		b.ReportMetric(float64(len(l.Writes)), "files-written")
		return f.lander.Land(context.Background(), l)
	}
	n := 0
	change := func() {
		f.Lock()
		defer f.Unlock()
		active, closed, err := f.ReadTaskForWriteLocked(asker.User("alice"), id)
		if err != nil {
			b.Fatal(err)
		}
		for _, x := range active {
			if x.ID == id {
				n++
				x.Title = fmt.Sprintf("Title %d", n)
			}
		}
		if err := f.WriteBothLocked(asker.User("alice"), active, closed, "Retitle"); err != nil {
			b.Fatal(err)
		}
	}
	change()
	parsedBefore := Parsed()
	b.ResetTimer()
	for range b.N {
		change()
	}
	b.ReportMetric(float64(Parsed()-parsedBefore)/float64(b.N), "parses/op")
}

// BenchmarkTheTaskFoldersListed: what a view's Stamp and a write's Files
// cost in folder listings, in benchWiki with 3000 pages at the wiki's top
// beside it (the listings walk from the task folders, never the top).
func BenchmarkTheTaskFoldersListed(b *testing.B) {
	f, _ := benchWiki(b)
	for i := range 3000 {
		if err := os.WriteFile(filepath.Join(f.root, fmt.Sprintf("page-%d.md", i)), []byte("# Page\n"), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	alice := asker.User("alice")
	owners := f.Owners(alice)
	b.Run("Stamp", func(b *testing.B) {
		for range b.N {
			_ = f.Stamp(alice)
		}
	})
	b.Run("Files", func(b *testing.B) {
		for range b.N {
			if _, err := f.Files(owners); err != nil {
				b.Fatal(err)
			}
		}
	})
}
