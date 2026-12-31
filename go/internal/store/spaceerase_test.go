package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// spaceEraseWiki: a format-4 wiki whose dev and main are made by a first
// write, with a last-change table for dev and one for main, and in dev a
// link to a folder outside the wiki, which holds kept.txt.
func spaceEraseWiki(t *testing.T) (st *Store, outside string) {
	t.Helper()
	st = scannedStore(t, true)
	for _, rel := range []string{"dev/p.md", "main/m.md"} {
		if _, err := madeLand(t, st, rel, "# p\n"); err != nil {
			t.Fatal(err)
		}
	}
	outside = t.TempDir()
	if err := errors.Join(os.MkdirAll(st.StatePath("last-change"), 0o700),
		os.WriteFile(st.StatePath("last-change", "dev.json"), []byte(`{"root":"x","pages":{}}`), 0o600),
		os.WriteFile(st.StatePath("last-change", "main.json"), []byte(`{"root":"x","pages":{}}`), 0o600),
		os.WriteFile(filepath.Join(outside, "kept.txt"), []byte("kept"), 0o600),
		os.Symlink(outside, filepath.Join(st.Cfg.Data, "dev", "out"))); err != nil {
		t.Fatal(err)
	}
	return st, outside
}

// spaceEraseJournal: alice's private space's key, which the tests'
// wiki lists (takeFolderStore) and holds no folder of.
const spaceEraseJournal storage.StoreKey = "~/alice/journal"

// spaceErasePrivate: key is a user's (~/<user>/…).
func spaceErasePrivate(key storage.StoreKey) bool { return strings.HasPrefix(string(key), "~/") }

// spaceEraseOf: a deletion of key by dana, not written.
func spaceEraseOf(key storage.StoreKey) SpaceIntent {
	e := &SpaceErased{}
	if spaceErasePrivate(key) {
		e.Owner = "alice"
	}
	return SpaceIntent{User: "dana", Key: key, Direction: SpaceErase, Erase: e}
}

// spaceEraseWritten: the deletion of key written.
func spaceEraseWritten(t *testing.T, st *Store, key storage.StoreKey) SpaceIntent {
	t.Helper()
	si, err := st.WriteSpaceIntent(spaceEraseOf(key))
	if err != nil {
		t.Fatal(err)
	}
	return si
}

// spaceEraseCalls: the store's calls of the deletion id in their order,
// as the operation makes them, each by a name.
func spaceEraseCalls(st *Store, id string) (names []string, calls map[string]func() error) {
	return []string{"store", "drop", "gone", "clean", "bytes", "remove"}, map[string]func() error{
		"store":  func() error { return st.EraseSpaceStore(id) },
		"drop":   func() error { return st.DropSpaceRepo(id) },
		"gone":   func() error { return st.StageSpaceIntent(id, SpaceStageGone) },
		"clean":  func() error { return st.StageSpaceIntent(id, SpaceStageClean) },
		"bytes":  func() error { return st.EraseSpaceBytes(id) },
		"remove": func() error { return st.RemoveSpaceIntent(id) },
	}
}

// spaceEraseFinish: the deletion id finished from the stage it is at, as
// a start does: the calls before the stage noted run again too.
func spaceEraseFinish(t *testing.T, st *Store, id string) {
	t.Helper()
	si, err := st.SpaceIntentNow(id)
	if err != nil {
		t.Fatal(err)
	}
	names, calls := spaceEraseCalls(st, id)
	for _, name := range names {
		if name == "gone" && si.Stage == SpaceStageClean {
			continue
		}
		if err := calls[name](); err != nil {
			t.Fatalf("%s from the stage %q: %v", name, si.Stage, err)
		}
	}
}

// spaceEraseThere: whether something is at path (a link itself).
func spaceEraseThere(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// spaceEraseAllGone: nothing of dev is left in the wiki but its space's
// file, and main and what dev's link led to are whole.
func spaceEraseAllGone(t *testing.T, st *Store, outside string) {
	t.Helper()
	for _, p := range []string{filepath.Join(st.Cfg.Data, "dev"), st.StatePath("last-change", "dev.json")} {
		if spaceEraseThere(p) {
			t.Errorf("%s is left", p)
		}
	}
	if es, err := os.ReadDir(st.StatePath(sequencesFolder)); err != nil || len(es) != 0 {
		t.Errorf("the sequences hold %v, %v", es, err)
	}
	list := reposListOf(t, st)
	if _, on := list["dev"]; on || list["main"].Key != "main" {
		t.Errorf("the list %v, want main alone", list)
	}
	for _, p := range []string{filepath.Join(st.Cfg.Data, "main", "m.md"), st.StatePath("last-change", "main.json"), filepath.Join(outside, "kept.txt")} {
		if !spaceEraseThere(p) {
			t.Errorf("%s went with it", p)
		}
	}
	if keys := takeFolderKeys(st); slices.Contains(keys, "dev") || !slices.Contains(keys, "main") {
		t.Errorf("keys %v", keys)
	}
}

// A deletion stopped after any step or call is finished from there by
// running it again, its writes refused until then; what dev's link leads
// to and main stay. A stop never leaves part of the space at its key.
func TestSpaceEraseFinishedFromEachStop(t *testing.T) {
	t.Parallel()
	for _, stop := range []string{"", string(stepEraseFolder), string(stepEraseList), "store", "drop", "gone", "clean", string(stepEraseBytes), "bytes"} {
		t.Run("after "+stop, func(t *testing.T) {
			st, outside := spaceEraseWiki(t)
			si := spaceEraseWritten(t, st, "dev")
			killed := errors.New("killed")
			st.Steps = func(step Step, _ Landing) error {
				if string(step) == stop {
					return killed
				}
				return nil
			}
			names, calls := spaceEraseCalls(st, si.ID)
			for i := 0; stop != ""; i++ {
				if err := calls[names[i]](); errors.Is(err, killed) || err == nil && names[i] == stop {
					break
				} else if err != nil {
					t.Fatalf("%s: %v", names[i], err)
				}
			}
			st.Steps = nil
			whole := filepath.Join(st.StatePath(sequencesFolder, si.ID), erasedSpaceDir)
			if at, taken := spaceEraseThere(filepath.Join(st.Cfg.Data, "dev")), spaceEraseThere(whole); at != (stop == "") || taken && !spaceEraseThere(filepath.Join(whole, ".git")) {
				t.Errorf("stopped with the folder at its key %v, taken %v", at, taken)
			}
			if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceErasing) {
				t.Errorf("a write in it answers %v", err)
			}
			spaceEraseFinish(t, st, si.ID)
			spaceEraseAllGone(t, st, outside)
		})
	}
}

// Each of the store's calls may run twice at its stage.
func TestSpaceEraseEachCallTwice(t *testing.T) {
	t.Parallel()
	st, outside := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	names, calls := spaceEraseCalls(st, si.ID)
	for _, name := range names[:len(names)-1] {
		for range 2 {
			if err := calls[name](); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
	if err := calls["remove"](); err != nil {
		t.Fatal(err)
	}
	spaceEraseAllGone(t, st, outside)
}

// A new space of the name starts on an entry, a mark and a history of
// its own: no draft's writer of the one deleted.
func TestSpaceEraseNameStartsFresh(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	p := filepath.Join(st.Cfg.Data, "dev", "p.md")
	must(0, os.WriteFile(p, []byte("# p, edited\n"), 0o600))
	st.NoteDraft(p, "carol")
	old, was := st.repoOf("dev"), reposListOf(t, st)["dev"]
	st.repos.Lock()
	mark := st.repos.marks["dev"]
	st.repos.Unlock()
	spaceEraseFinish(t, st, spaceEraseWritten(t, st, "dev").ID)
	if _, err := madeLand(t, st, "dev/p.md", "# new\n"); err != nil {
		t.Fatal(err)
	}
	st.repos.Lock()
	again := st.repos.marks["dev"]
	st.repos.Unlock()
	if st.repoOf("dev") == old || again == mark || again == 0 {
		t.Errorf("the entry is the old one's: %v, its mark %d after %d", st.repoOf("dev") == old, again, mark)
	}
	if d := must(st.Drafts()); len(d) != 0 {
		t.Errorf("drafts %v", d)
	}
	if now := reposListOf(t, st)["dev"]; now.Sha == "" || now.How != repoByWrite {
		t.Errorf("listed as %+v after %+v", now, was)
	}
	if log := storeGit(t, st, "dev", "log", "--format=%s"); strings.Count(log, "Write dev/p.md") != 1 {
		t.Errorf("its history: %s", log)
	}
}

// Its folder's entry in the table stays while the folder is at its key.
func TestSpaceEraseDropsNoRepoInPlace(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	if err := st.DropSpaceRepo(si.ID); err == nil || !slices.Contains(takeFolderKeys(st), "dev") {
		t.Errorf("dropped in place: %v, keys %v", err, takeFolderKeys(st))
	}
	if err := st.StageSpaceIntent(si.ID, SpaceStageGone); err == nil {
		t.Error("said to be gone while its folder is at its key")
	}
}

// Its rename and both parents are synced though the wiki doesn't sync:
// the stage noted after it is durable.
func TestSpaceEraseSyncsTheRename(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	st.Cfg.Sync = false
	synced := storeSyncs(t)
	st.Steps = func(Step, Landing) error { return errors.New("killed") } // after the folder alone
	if err := st.EraseSpaceStore(si.ID); err == nil {
		t.Fatal("not stopped")
	}
	for _, dir := range []string{st.Cfg.Data, st.StatePath(sequencesFolder, si.ID)} {
		if !slices.Contains(synced(), dir) {
			t.Errorf("%s isn't among what was synced: %v", dir, synced())
		}
	}
}

// A rename that fails with nothing else done takes the intent back: the
// space is as it was and takes writes (EXDEV: another file system).
func TestSpaceEraseTakenBackWhereTheRenameFails(t *testing.T) {
	t.Parallel()
	for name, bend := range map[string]func(t *testing.T, st *Store){
		"another file system": func(t *testing.T, st *Store) {
			other, err := os.MkdirTemp("/dev/shm", "spaceerase")
			if err != nil {
				t.Skip("no /dev/shm")
			}
			t.Cleanup(func() { _ = os.RemoveAll(other) })
			if same, err := SameMount(other, st.Cfg.Data); err != nil || same {
				t.Skipf("no other file system: %v", err)
			}
			if err := os.Symlink(other, st.StatePath(sequencesFolder)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := spaceEraseWiki(t)
			was := reposListOf(t, st)
			bend(t, st)
			si := spaceEraseWritten(t, st, "dev")
			if err := st.EraseSpaceStore(si.ID); !errors.Is(err, ErrEraseTakenBack) {
				t.Fatalf("answers %v, want taken back", err)
			}
			if open, err := st.OpenSpaceIntents(); err != nil || len(open) != 0 {
				t.Errorf("open %v, %v", open, err)
			}
			if !reflect.DeepEqual(reposListOf(t, st), was) || !spaceEraseThere(st.StatePath("last-change", "dev.json")) {
				t.Errorf("the list %v, want %v, and dev's last-change table kept", reposListOf(t, st), was)
			}
			if err := spaceIntentLand(t, st, "dev/p.md"); err != nil {
				t.Errorf("a write in it: %v", err)
			}
		})
	}
}

// A folder at the key beside or after the one taken (a backup put back):
// at every stage each call refuses, both folders and the intent stay, and
// the open sequences say it.
func TestSpaceEraseBothFoldersThere(t *testing.T) {
	t.Parallel()
	for _, stage := range eraseStages {
		t.Run("at "+stage, func(t *testing.T) {
			st, _ := spaceEraseWiki(t)
			si := spaceEraseWritten(t, st, "dev")
			must(0, st.EraseSpaceStore(si.ID))
			for _, s := range eraseStages[:slices.Index(eraseStages, stage)+1] {
				must(0, st.StageSpaceIntent(si.ID, s))
			}
			back := filepath.Join(st.Cfg.Data, "dev", "back.md")
			must(0, os.Mkdir(filepath.Dir(back), 0o700))
			must(0, os.WriteFile(back, nil, 0o600))
			names, calls := spaceEraseCalls(st, si.ID)
			for _, name := range names {
				if err := calls[name](); err == nil && name != stage {
					t.Errorf("%s isn't refused", name)
				}
			}
			if now, err := st.SpaceIntentNow(si.ID); err != nil || now.Stage != stage {
				t.Errorf("the intent %+v, %v", now, err)
			}
			if !spaceEraseThere(back) || !spaceEraseThere(st.StatePath(sequencesFolder, si.ID, erasedSpaceDir, "p.md")) {
				t.Error("one of the folders was touched")
			}
			if open, err := st.OpenSequences(); err != nil || len(open) != 1 || !open[0].KeyTaken || open[0].Erase != "dev" {
				t.Errorf("listed %+v, %v", open, err)
			}
			must(0, os.RemoveAll(filepath.Join(st.Cfg.Data, "dev")))
			spaceEraseFinish(t, st, si.ID)
		})
	}
}

// A space never written in has no folder and no line: nothing is asked
// for, and the rest runs.
func TestSpaceEraseWithoutAFolder(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	for _, key := range []storage.StoreKey{"plans", spaceEraseJournal} {
		spaceEraseFinish(t, st, spaceEraseWritten(t, st, key).ID)
	}
	if es, err := os.ReadDir(st.StatePath(sequencesFolder)); err != nil || len(es) != 0 {
		t.Errorf("the sequences hold %v, %v", es, err)
	}
}

// What can't be told is never deleted, nothing written: a folder the list
// names that isn't there, a repository or a folder the list doesn't
// name, a list that can't be read, a link at the key or above it. Nor a
// repository whose objects its owner forbids to remove, or whose git config
// can't say so.
func TestSpaceEraseRefusesWhatItCantTell(t *testing.T) {
	t.Parallel()
	aside := func(t *testing.T, st *Store, key string) string {
		to := filepath.Join(t.TempDir(), "aside")
		must(0, os.Rename(filepath.Join(st.Cfg.Data, filepath.FromSlash(key)), to))
		return to
	}
	config := func(text string) func(t *testing.T, st *Store) {
		return func(t *testing.T, st *Store) {
			must(0, os.WriteFile(filepath.Join(st.Cfg.Data, "dev", ".git", "config"), []byte(text), 0o600))
		}
	}
	for name, c := range map[string]struct {
		key  storage.StoreKey
		bend func(t *testing.T, st *Store)
	}{
		"precious objects": {"dev", config("[extensions]\n\tpreciousObjects = true\n")},
		"config unread":    {"dev", config("[extensions\n")},
		"folder away":      {"dev", func(t *testing.T, st *Store) { aside(t, st, "dev") }},
		"not listed": {"dev", func(t *testing.T, st *Store) {
			must(0, editReposList(st.Cfg.Data, func(l map[string]RepoMade) (bool, error) { delete(l, "dev"); return true, nil }))
		}},
		"no repository": {"plans", func(t *testing.T, st *Store) { must(0, os.Mkdir(filepath.Join(st.Cfg.Data, "plans"), 0o700)) }},
		"list unread":   {"dev", func(t *testing.T, st *Store) { must(0, os.WriteFile(reposListPath(st.Cfg.Data), []byte("?"), 0o600)) }},
		"link at the key": {"dev", func(t *testing.T, st *Store) {
			must(0, os.Symlink(aside(t, st, "dev"), filepath.Join(st.Cfg.Data, "dev")))
		}},
		"link above it": {spaceEraseJournal, func(t *testing.T, st *Store) {
			must(madeLand(t, st, "~/alice/journal/j.md", "# j\n"))
			must(0, os.Symlink(aside(t, st, "~/alice"), filepath.Join(st.Cfg.Data, "~", "alice")))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := spaceEraseWiki(t)
			c.bend(t, st)
			if si, err := st.WriteSpaceIntent(spaceEraseOf(c.key)); err == nil {
				t.Errorf("written: %+v", si)
			}
			if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
				t.Errorf("the sequences hold %v", es)
			}
		})
	}
	t.Run("precious objects after the intent", func(t *testing.T) { // open by then: what is said mustn't deny it
		st, _ := spaceEraseWiki(t)
		si := spaceEraseWritten(t, st, "dev")
		config("[extensions]\n\tpreciousObjects = true\n")(t, st)
		if err := st.EraseSpaceStore(si.ID); err == nil || !strings.Contains(err.Error(), "take that out first") || strings.Contains(err.Error(), "nothing written") {
			t.Errorf("answers %v; want refused, saying what to take out and not that nothing is written", err)
		}
	})
	t.Run("folder away after the intent", func(t *testing.T) {
		st, _ := spaceEraseWiki(t)
		si := spaceEraseWritten(t, st, "dev")
		aside(t, st, "dev")
		if err := st.EraseSpaceStore(si.ID); err == nil || reposListOf(t, st)["dev"].Key == "" {
			t.Errorf("answers %v, the list %v; want refused and dev kept on it", err, reposListOf(t, st))
		}
	})
}

// The bytes are deleted at the stage "clean" alone, and the intent stays
// while they are there.
func TestSpaceEraseBytesAtTheirStageAlone(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	must(0, st.EraseSpaceStore(si.ID))
	page := st.StatePath(sequencesFolder, si.ID, erasedSpaceDir, "p.md")
	for _, stage := range eraseStages {
		must(0, st.StageSpaceIntent(si.ID, stage))
		if stage != SpaceStageClean {
			if err := st.EraseSpaceBytes(si.ID); err == nil {
				t.Errorf("%q: deleted", stage)
			}
		}
		if err := st.RemoveSpaceIntent(si.ID); err == nil || !spaceEraseThere(page) {
			t.Errorf("%q: the intent removed over its folder: %v", stage, err)
		}
	}
}

// A folder put by hand at the key of a space never written in is no
// space's, where the wiki keeps a history or not: put there after its
// deletion's intent neither taken nor deleted, before it no intent is
// written. A space Zonewiki made without a history is deleted.
func TestSpaceEraseLeavesAFolderPutThere(t *testing.T) {
	t.Parallel()
	for name, history := range map[string]bool{"history": true, "no history": false} {
		t.Run(name, func(t *testing.T) {
			st := scannedStore(t, history)
			must(madeLand(t, st, "dev/p.md", "# p\n"))
			si := spaceEraseWritten(t, st, "plans")
			mine := filepath.Join(st.Cfg.Data, "plans", "mine.md")
			must(0, os.Mkdir(filepath.Dir(mine), 0o700))
			must(0, os.WriteFile(mine, nil, 0o600))
			if err := st.EraseSpaceStore(si.ID); err == nil || !spaceEraseThere(mine) {
				t.Errorf("taken: %v", err)
			}
			if now, err := st.SpaceIntentNow(si.ID); err != nil || now.Stage != SpaceStageStart {
				t.Errorf("the intent %+v, %v", now, err)
			}
			must(0, os.RemoveAll(st.StatePath(sequencesFolder, si.ID)))
			if si, err := st.WriteSpaceIntent(spaceEraseOf("plans")); err == nil {
				t.Errorf("written over it: %+v", si)
			}
			spaceEraseFinish(t, st, spaceEraseWritten(t, st, "dev").ID)
			if spaceEraseThere(filepath.Join(st.Cfg.Data, "dev")) {
				t.Error("dev, made by Zonewiki, is left")
			}
		})
	}
}

// A history kept elsewhere (a .git that is a link, or a file naming it)
// would stay behind: refused, nothing written, and said where it is. So where
// it can't be told, and where the listed folder has none: it may be away.
func TestSpaceEraseRefusesAHistoryElsewhere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		put  func(git, away string) error
		says string // "": where it is
	}{
		"link":                     {func(git, away string) error { return os.Symlink(away, git) }, ""},
		"file":                     {func(git, away string) error { return os.WriteFile(git, []byte("gitdir: "+away+"\n"), 0o600) }, ""},
		"file that names no place": {func(git, _ string) error { return os.WriteFile(git, []byte("gitdir:\n"), 0o600) }, "names no history"},
		"none":                     {func(_, _ string) error { return nil }, "it has none"},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := spaceEraseWiki(t)
			git, away := filepath.Join(st.Cfg.Data, "dev", ".git"), filepath.Join(t.TempDir(), "dev.git")
			must(0, os.Rename(git, away))
			must(0, c.put(git, away))
			says := cmp.Or(c.says, away)
			if si, err := st.WriteSpaceIntent(spaceEraseOf("dev")); err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("answers %+v, %v; want refused, saying %q", si, err, says)
			}
			if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
				t.Errorf("the sequences hold %v", es)
			}
		})
	}
}

// Each removal is synced where a power cut could bring back what is gone:
// the last-change table's, the bytes', the intent's.
func TestSpaceEraseSyncsItsRemovals(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	st.Cfg.Sync = false
	si := spaceEraseWritten(t, st, "dev")
	names, calls := spaceEraseCalls(st, si.ID)
	synced := storeSyncs(t)
	for _, name := range names {
		before := len(synced())
		must(0, calls[name]())
		if dir := map[string]string{"store": st.StatePath("last-change"), "bytes": st.StatePath(sequencesFolder, si.ID), "remove": st.StatePath(sequencesFolder)}[name]; dir != "" && !slices.Contains(synced()[before:], dir) {
			t.Errorf("%s: %s isn't synced: %v", name, dir, synced()[before:])
		}
	}
}

// A space's folder whose intent.json is lost is kept by the start.
func TestSpaceEraseFolderWithoutIntentKept(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	must(0, st.EraseSpaceStore(si.ID))
	must(0, os.Remove(st.StatePath(sequencesFolder, si.ID, "intent.json")))
	must(0, st.DropSequences())
	if !spaceEraseThere(st.StatePath(sequencesFolder, si.ID, erasedSpaceDir, "p.md")) {
		t.Error("the start deleted it")
	}
}

// A deletion reads back as written at each stage, forward only, and its file
// never holds the field archives, which is only read.
func TestSpaceEraseRoundTripPerStage(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, spaceEraseJournal)
	for i, stage := range eraseStages {
		if i+2 < len(eraseStages) {
			if err := st.StageSpaceIntent(si.ID, eraseStages[i+2]); err == nil {
				t.Errorf("staged past %q", eraseStages[i+1])
			}
		}
		must(0, st.StageSpaceIntent(si.ID, stage))
		want := si
		want.Stage = stage
		if got, err := st.SpaceIntentNow(si.ID); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: read %+v, %v, want %+v", stage, got, err, want)
		}
		if b := must(os.ReadFile(st.StatePath(sequencesFolder, si.ID, "intent.json"))); strings.Contains(string(b), "archives") {
			t.Errorf("%q: written with archives: %s", stage, b)
		}
		open, err := st.OpenSequences()
		if err != nil || !reflect.DeepEqual(open, []OpenSequence{{ID: si.ID, At: si.At, Stage: stage, Erase: string(spaceEraseJournal)}}) {
			t.Errorf("%q: listed %+v, %v", stage, open, err)
		}
		if err := st.RemoveSpaceIntent(si.ID); stage != SpaceStageClean && err == nil {
			t.Fatalf("%q: removed", stage)
		}
	}
}

// A deletion not whole, of a key repoKeyOK refuses or of the main space,
// is neither written nor, written by hand, read or acted on.
func TestSpaceEraseNotWholeRefused(t *testing.T) {
	t.Parallel()
	edit := func(key storage.StoreKey, f func(si *SpaceIntent)) SpaceIntent {
		si := spaceEraseOf(key)
		if f != nil {
			f(&si)
		}
		return si
	}
	for name, si := range map[string]SpaceIntent{
		"climbs":            edit("../dev", nil),
		"climbs inside":     edit("dev/../main", nil),
		"below a space":     edit("dev/sub", nil),
		"the state folder":  edit(".zone", nil),
		"a user's folder":   edit("~/alice", nil),
		"no key":            edit("", nil),
		"main":              edit("main", nil),
		"another direction": edit("dev", func(si *SpaceIntent) { si.Direction = "burn" }),
		"nothing erased":    edit("dev", func(si *SpaceIntent) { si.Erase = nil }),
		"owned, made":       edit("dev", func(si *SpaceIntent) { si.Erase.Owner = "alice" }),
		"another's":         edit("~/bob/journal", nil),
		"an archive":        edit("dev", func(si *SpaceIntent) { si.Erase.Archives = []string{"dev-1790000000"} }),
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := spaceEraseWiki(t)
			if got, err := st.WriteSpaceIntent(si); err == nil {
				t.Errorf("written: %+v", got)
			}
			if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
				t.Errorf("the sequences hold %v", es)
			}
			const id = "00000000000000bb"
			f := spaceIntentFile{Format: spaceIntentFormat, ID: id, Kind: SequenceSpace, User: "dana", Key: si.Key, Direction: si.Direction, Erase: si.Erase}
			spaceIntentFileAt(t, st, id, string(must(json.Marshal(f))))
			if err := st.EraseSpaceStore(id); err == nil {
				t.Error("acted on")
			}
			if err := spaceIntentLand(t, st, "main/m.md"); !errors.Is(err, storage.ErrSequenceUnread) {
				t.Errorf("a write in main answers %v, want unread", err)
			}
			for _, rel := range []string{"dev/p.md", "main/m.md"} {
				if !spaceEraseThere(filepath.Join(st.Cfg.Data, rel)) {
					t.Errorf("%s went", rel)
				}
			}
		})
	}
}

// While a deletion is open whatever writes in the space, or would
// make a store there, is refused in words of its own, at every stage; it
// isn't written again; main lands, and so does a made space of the same
// name.
func TestSpaceEraseHoldsItsKeys(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	must(0, os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("journal"))), []byte("title = Journal\n"), 0o600))
	s := st.Settings().WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), st.Settings().Spaces()))
	st.PutInEffect(s)()
	for _, rel := range []string{"~/alice/journal/j.md", "journal/x.md"} {
		if _, err := madeLand(t, st, rel, "# j\n"); err != nil {
			t.Fatal(err)
		}
	}
	si := spaceEraseWritten(t, st, spaceEraseJournal)
	for _, stage := range eraseStages {
		if stage == SpaceStageGone {
			must(0, st.EraseSpaceStore(si.ID))
			must(0, st.DropSpaceRepo(si.ID))
		}
		must(0, st.StageSpaceIntent(si.ID, stage))
		for _, rel := range []string{"~/alice/journal/j.md", "nowhere.md"} { // the last in no store: whether it lies in the space can't be told
			err := spaceIntentLand(t, st, rel)
			re, ok := refusal.RefusalOf(err)
			if !errors.Is(err, storage.ErrSpaceErasing) || !ok || re.Kind != refusal.RefusedConflict ||
				err.Error() != "A space this change writes in is being deleted for good: nothing was written." {
				t.Errorf("%q: a write of %s answers %v", stage, rel, err)
			}
			if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Draft: true, AsksNoRoom: true, Writes: []storage.Write{routedText(rel, "# x\n")}}); !errors.Is(err, storage.ErrSpaceErasing) {
				t.Errorf("%q: a draft of %s answers %v", stage, rel, err)
			}
		}
		if _, err := st.WriteSpaceIntent(spaceEraseOf(spaceEraseJournal)); !errors.Is(err, storage.ErrSpaceErasing) {
			t.Errorf("%q: it again answers %v", stage, err)
		}
		for _, rel := range []string{"main/m.md", "journal/x.md"} {
			if err := spaceIntentLand(t, st, rel); err != nil {
				t.Errorf("%q: a write of %s: %v", stage, rel, err)
			}
		}
	}
	spaceEraseFinish(t, st, si.ID)
	if _, err := madeLand(t, st, "~/alice/journal/j.md", "# x\n"); err != nil {
		t.Errorf("after its end: %v", err)
	}
	if _, err := os.Stat(filepath.Join(st.Cfg.Data, "dev", "p.md")); errors.Is(err, fs.ErrNotExist) {
		t.Error("dev went")
	}
}

// A .git that borrows from another repository (alternates, a linked
// worktree's commondir, a link in its objects) leaves history there when
// it goes: refused as a clone of it is, before the intent, nothing
// written, and before the rename, nothing taken.
func TestSpaceEraseRefusesABorrowingHistory(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(git, away string) error{
		"alternates": func(git, away string) error {
			return os.WriteFile(filepath.Join(git, "objects", "info", "alternates"), []byte(filepath.Join(away, "objects")+"\n"), 0o600)
		},
		"commondir": func(git, away string) error {
			return os.WriteFile(filepath.Join(git, "commondir"), []byte(away+"\n"), 0o600)
		},
		"linked objects": func(git, away string) error {
			at := filepath.Join(git, "objects", "ff")
			if err := os.RemoveAll(at); err != nil { // git's own, where an object's name begins so
				return err
			}
			return os.Symlink(away, at)
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := spaceEraseWiki(t)
			si := spaceEraseWritten(t, st, "dev")
			git := filepath.Join(st.Cfg.Data, "dev", ".git")
			must(0, os.MkdirAll(filepath.Join(git, "objects", "info"), 0o700))
			must(0, put(git, t.TempDir()))
			if err := st.EraseSpaceStore(si.ID); err == nil || !spaceEraseThere(git) {
				t.Errorf("taken: %v", err)
			}
			must(0, os.RemoveAll(st.StatePath(sequencesFolder, si.ID)))
			if si, err := st.WriteSpaceIntent(spaceEraseOf("dev")); err == nil {
				t.Errorf("written: %+v", si)
			}
			if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
				t.Errorf("the sequences hold %v", es)
			}
		})
	}
}

// Another space whose repository borrows this one's objects would lose
// its history with them: refused, naming it, whether the path is said
// whole or from its objects; one that borrows elsewhere is no hindrance.
func TestSpaceEraseRefusesWhatAnotherSpaceBorrows(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		from    func(st *Store) string
		refused bool
	}{
		"whole":        {func(st *Store) string { return filepath.Join(st.Cfg.Data, "dev", ".git", "objects") }, true},
		"relative":     {func(*Store) string { return "../../../dev/.git/objects" }, true},
		"quoted":       {func(st *Store) string { return `"` + filepath.Join(st.Cfg.Data, "dev", ".git", "objects") + `"` }, true},
		"elsewhere":    {func(*Store) string { return t.TempDir() }, false},
		"what is gone": {func(*Store) string { return "/nowhere/objects" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			st, outside := spaceEraseWiki(t)
			info := filepath.Join(st.Cfg.Data, "main", ".git", "objects", "info")
			must(0, os.MkdirAll(info, 0o700))
			must(0, os.WriteFile(filepath.Join(info, "alternates"), []byte("# borrowed\n"+c.from(st)+"\n"), 0o600))
			si, err := st.WriteSpaceIntent(spaceEraseOf("dev"))
			if !c.refused {
				must(0, err)
				spaceEraseFinish(t, st, si.ID)
				spaceEraseAllGone(t, st, outside)
				return
			}
			if err == nil || !strings.Contains(err.Error(), `"main"`) {
				t.Errorf("answers %+v, %v; want refused, naming main", si, err)
			}
			if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
				t.Errorf("the sequences hold %v", es)
			}
		})
	}
}

// Another space that is a worktree of this one's repository has its whole
// history in this one's folder: refused, naming it, nothing written; so where
// its .git leads nowhere (a disk not mounted), as that could be in here too.
func TestSpaceEraseRefusesAWorktreesHistory(t *testing.T) {
	t.Parallel()
	st, _ := spaceEraseWiki(t)
	git := filepath.Join(st.Cfg.Data, "main", ".git")
	at := filepath.Join(st.Cfg.Data, "dev", ".git", "worktrees", "main")
	must(0, os.MkdirAll(filepath.Dir(at), 0o700))
	must(0, os.Rename(git, at))
	for _, to := range []string{at, filepath.Join(t.TempDir(), "unmounted")} {
		must(0, os.WriteFile(git, []byte("gitdir: "+to+"\n"), 0o600))
		if si, err := st.WriteSpaceIntent(spaceEraseOf("dev")); err == nil || !strings.Contains(err.Error(), `"main"`) {
			t.Errorf(".git at %s: answers %+v, %v; want refused, naming main", to, si, err)
		}
	}
	if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != 0 {
		t.Errorf("the sequences hold %v", es)
	}
}

// The claim waits, holding no lock, while a pack runs, and refuses
// once it ran too long (each claim given 5 s before the test fails, not
// left to hang); where a pack began while the locks were taken,
// it lets them go and claims after; its release unmarks the pack and
// lets the locks go.
func TestSpacePackClaim(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	dev.packing.Lock()
	dev.packing.Running = true
	dev.packing.Unlock()
	var takes, lets atomic.Int32
	take := func() (func(), error) {
		takes.Add(1)
		st.CommitMu.Lock()
		return func() { lets.Add(1); st.CommitMu.Unlock() }, nil
	}
	done := make(chan error)
	go func() {
		_, err := st.ClaimSpacePack("dev", 150*time.Millisecond, take)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if !st.CommitMu.TryLock() {
		t.Error("CommitMu held while the pack runs")
	} else {
		st.CommitMu.Unlock()
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrSpacePacking) || takes.Load() != 0 {
			t.Fatalf("claimed beside a running pack: %v, %d takes", err, takes.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the claim beside a running pack didn't refuse once it ran too long (%d takes)", takes.Load())
	}
	dev.packing.Lock()
	dev.packing.Running = false
	dev.packing.Unlock()
	began := func() (func(), error) {
		let, err := take()
		if takes.Load() == 1 { // a pack begins while the locks are taken
			dev.packing.Lock()
			dev.packing.Running = true
			dev.packing.Unlock()
			time.AfterFunc(30*time.Millisecond, func() {
				dev.packing.Lock()
				dev.packing.Running = false
				dev.packing.Unlock()
			})
		}
		return let, err
	}
	type claimed struct {
		release func()
		err     error
	}
	got := make(chan claimed, 1)
	go func() {
		release, err := st.ClaimSpacePack("dev", time.Second, began)
		got <- claimed{release, err}
	}()
	var release func()
	var err error
	select {
	case c := <-got:
		release, err = c.release, c.err
	case <-time.After(5 * time.Second):
		t.Fatal("the claim didn't come back after the pack that began ended")
	}
	if err != nil || takes.Load() != 2 || lets.Load() != 1 || !dev.packing.Runs() {
		t.Fatalf("claim: %v, %d takes, %d lets, running %v", err, takes.Load(), lets.Load(), dev.packing.Runs())
	}
	release()
	if dev.packing.Runs() || lets.Load() != 2 || !st.CommitMu.TryLock() {
		t.Errorf("after the release: running %v, %d lets", dev.packing.Runs(), lets.Load())
	}
}
