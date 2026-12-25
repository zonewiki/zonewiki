package taskfiles

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// partWordsSay: a write's PartWords as a list's delete has them: the
// list's words in its own store ("own"), neutral ones in every other.
func partWordsSay(key storage.StoreKey) commitwords.Subject {
	if key == "own" {
		return "Delete list #secret"
	}
	return "Change tasks"
}

// partWordsHeard: the PartWords each landing of f is handed, by its rels
// joined with "|"; landing (nil: none) called on each before it lands.
func partWordsHeard(f *fixture, landing func(l storage.Landing)) map[string]PartWords {
	heard := map[string]PartWords{}
	land := f.Land
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		heard[strings.Join(landedRels(l), "|")] = in
		if landing != nil {
			landing(l)
		}
		return land(user, message, in, tasks, l)
	}
	return heard
}

// A task landing the store refuses before it places anything commits
// the registry alone (landAlso) with the write's PartWords, so a part
// of it in another store says that store's words, never the list's.
func TestARefusedSaidTaskLandingCommitsTheRegistryWithItsPartWords(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.put(t, "main/_tasks/lists.json", "[]\n")
	heard := partWordsHeard(f, func(l storage.Landing) {
		if len(l.Writes) > 0 {
			time.Sleep(10 * time.Millisecond) // a stamp of another tick
			f.put(t, "main/_tasks/tasks.json", `[{"id": "o1", "title": "by hand"}]`+"\n")
		}
	})
	alice := asker.User("alice")
	f.Lock()
	active, closed, err := f.ReadForWriteLocked(alice)
	if err == nil {
		active[0].Title = "Changed"
		err = f.WriteBothSaidLocked(alice, active, closed, "Delete list #secret", partWordsSay, filepath.Join(f.root, "main", "_tasks", "lists.json"))
	}
	f.Unlock()
	in := heard["main/_tasks/lists.json"]
	if !errors.Is(err, storage.ErrChanged) || in == nil || in("elsewhere") != "Change tasks" {
		t.Errorf("refused: %v; the registry's landing told %v", err, in != nil)
	}
}

// A landing across stores made in part whose rest was refused as
// changed commits the registry alone (madeInPartAnswer) with the
// write's PartWords.
func TestAMadeInPartAnswerCommitsTheRegistryWithItsPartWords(t *testing.T) {
	f, moves, _ := madeInPartStore(t)
	*moves = madeInPartMove("x")
	heard := partWordsHeard(f, nil)
	f.Lock()
	defer f.Unlock()
	paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}})
	if err != nil {
		t.Fatal(err)
	}
	tl := &taskLanding{writes: []storage.Write{{Rel: madeInPartAlice}, {Rel: madeInPartShared}}, gains: 1, in: partWordsSay}
	d := storage.Landed{Written: []string{madeInPartAlice}, Version: "v1"}
	if _, err := f.madeInPartAnswer(asker.User("alice"), "Delete list #secret", tl, []string{f.relIn(paths[0])}, d, madeInPartErr{storage.ErrChanged}); err != nil {
		t.Fatal(err)
	}
	if in := heard["main/_tasks/lists.json"]; in == nil || in("elsewhere") != "Change tasks" {
		t.Errorf("the registry's landing told %v", in != nil)
	}
}

// A move whose carry is refused before anything moves commits the
// registry alone (landTasks) with the write's PartWords.
func TestACarryRefusedBeforeAnythingMovedCommitsTheRegistryWithItsPartWords(t *testing.T) {
	f := newStore(t, "alice")
	f.Groups = func(asker.Asker) []string { return []string{"garden", "yard"} }
	open, closed := partSeed()
	f.write(t, "alice", open, closed, "Make")
	f.put(t, "main/_tasks/lists.json", "[]\n")
	unlisted := errors.New("the folder can't all be listed")
	f.Carry = func([]Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, unlisted }
	heard := partWordsHeard(f, nil)
	alice := asker.User("alice")
	f.Lock()
	active, closedNow, err := f.ReadForWriteLocked(alice)
	if err == nil {
		for _, x := range active {
			if x.ID == "o1" {
				x.Owner = garden
				x.List = "beds"
			}
		}
		err = f.WriteBothSaidLocked(alice, active, closedNow, "Delete list #secret", partWordsSay, filepath.Join(f.root, "main", "_tasks", "lists.json"))
	}
	f.Unlock()
	in := heard["main/_tasks/lists.json"]
	if !errors.Is(err, unlisted) || in == nil || in("elsewhere") != "Change tasks" {
		t.Errorf("refused: %v; the registry's landing told %v", err, in != nil)
	}
}
