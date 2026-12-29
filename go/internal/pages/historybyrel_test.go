package pages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// historyByRelPages: test pages on two roots, the stores main and dev
// (Data/main, Data/dev in a store per space, each its own repository
// holding its first commit), with a page in each and a file at the top,
// in no store; then b's second version landed in dev. Skipped without
// git, or where the wiki is kept in another store (one store whole).
func historyByRelPages(t *testing.T) (pg *Pages, mainHead, devHead string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	pg = testPages(t, map[string]string{"main/a": "# A\n", "dev/b": "- [ ] b\n"})
	if err := os.WriteFile(filepath.Join(pg.Cfg.Data, "top.md"), []byte("# Top\n"), 0o666); err != nil { // in no store
		t.Fatal(err)
	}
	pg.SplitStores([]storage.StoreKey{"main", "dev"})
	storetest.GitOn(t, pg.Store)
	if keys := pg.HistoryKeys(); !slices.Equal(keys, []storage.StoreKey{"main", "dev"}) { // the pages opened: a landing asks them
		t.Fatalf("HistoryKeys: %q", keys)
	}
	text := "- [ ] b\nmore\n"
	if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit b",
		Writes: []storage.Write{{Rel: "dev/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	return pg, historyByRelHead(t, pg, "main"), historyByRelHead(t, pg, "dev")
}

// historyByRelHead: the newest version of the store key.
func historyByRelHead(t *testing.T, pg *Pages, key storage.StoreKey) string {
	t.Helper()
	h, err := pg.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil || v == "" {
		t.Fatalf("the head of %q: %q, %v", key, v, err)
	}
	return string(v)
}

// On two roots each reader by a rel or a version asks the store that
// holds it: a page's log, a version's text and diff, the text before,
// an undo's files, lookups, parents and last versions, whether a page
// is as its newest version, which files no store took in, a draft that
// only ticks.
func TestHistoryByRelAsksTheRelsStore(t *testing.T) {
	pg, mainHead, devHead := historyByRelPages(t)
	ctx := context.Background()
	b := filepath.Join(pg.Cfg.Data, "dev", "b.md")
	log, err := pg.GitLog(b, 0)
	if err != nil || len(log) != 2 || string(log[0].Sha.ID) != devHead || log[0].Path != "dev/b.md" {
		t.Fatalf("GitLog of dev/b.md: %+v, %v; want dev's two versions, %s first", log, err, devHead)
	}
	if mainLog, err := pg.GitLog(filepath.Join(pg.Cfg.Data, "main", "a.md"), 0); err != nil || len(mainLog) != 1 || string(mainLog[0].Sha.ID) != mainHead {
		t.Errorf("GitLog of main/a.md: %+v, %v; want main's one version %s", mainLog, err, mainHead)
	}
	if text, deleted, ok, err := pg.VersionText(ctx, b, log, string(log[1].Sha.ID)); text != "- [ ] b\n" || deleted || !ok || err != nil {
		t.Errorf("VersionText: %q %v %v %v; want b's first text", text, deleted, ok, err)
	}
	if d, err := pg.VersionDiff(ctx, b, log, devHead); err != nil || !strings.Contains(d, "+more") {
		t.Errorf("VersionDiff: %q, %v; want the line added", d, err)
	}
	if text, err := pg.TextBefore(string(log[1].Sha.ID), "dev/b.md"); text != "- [ ] b\n" || err != nil {
		t.Errorf("TextBefore: %q, %v", text, err)
	}
	if files, _ := pg.undoFilesOf("dev", devHead); len(files) != 1 || files[0].Path != "dev/b.md" {
		t.Errorf("undoFilesOf(dev's head): %+v; want dev/b.md", files)
	}
	if since, _, err := pg.UndoLookups("dev", []string{devHead}, slices.Repeat([]string{"dev/b.md"}, UndoBatch+1)); err != nil || !slices.Contains(since["dev/b.md"], devHead) {
		t.Errorf("UndoLookups of dev's head: %v, %v", since, err)
	}
	aText := "# A\nmore\n"
	if _, err := pg.LandWrites(ctx, store.Landing{User: "alice", Message: "Edit a", Writes: []storage.Write{{Rel: "main/a.md", Text: &aText}}}); err != nil {
		t.Fatal(err)
	}
	mainEdit := historyByRelHead(t, pg, "main")
	across := []storage.VersionAt{{Store: "dev", ID: storage.Version(devHead)}, {Store: "main", ID: storage.Version(mainEdit)}}
	recent := history.RecentCommits{Tasks: map[storage.VersionAt]history.TaskMark{across[0]: {}, across[1]: {}}}
	// alice in dev and main: since R7b a space the settings lack is no one's.
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main")
	for i, file := range []string{"dev/b.md", "main/a.md"} {
		if a, err := pg.undoAskedOf(access.AsUser("alice"), across[i:i+1], func(storage.StoreKey) history.RecentCommits { return recent }); err != nil ||
			!slices.Equal(a.Files, []string{file}) || len(a.Commits) != 1 || a.Commits[0].Sha != across[i] {
			t.Errorf("UndoAsked of %v: %+v, %v; want it, and its file %s", across[i], a, err, file)
		}
	}
	if _, _, err := pg.UndoLookups("ops", []string{devHead}, slices.Repeat([]string{"dev/b.md"}, UndoBatch+1)); err == nil {
		t.Error("UndoLookups in a store none of the wiki's: no error")
	}
	if last, err := pg.undoLastOf(nil, "dev/b.md", 5); err != nil || !slices.Equal(last, []string{string(log[0].Sha.ID), string(log[1].Sha.ID)}) {
		t.Errorf("undoLastOf: %v, %v", last, err)
	}
	if _, _, err := pg.UndoLookups("", nil, slices.Repeat([]string{"dev/b.md"}, UndoBatch+1)); err != nil {
		t.Errorf("UndoLookups of no change: %v; want file by file, no error", err)
	}
	planIn := func(key storage.StoreKey) *UndoPlan {
		return &UndoPlan{Commits: []undoCommit{{Sha: storage.VersionAt{Store: key, ID: storage.Version(devHead)}}}}
	}
	plan := planIn("dev")
	if h, parent, err := plan.parentIn(pg, devHead); err != nil || parent != log[1].Sha.ID {
		t.Errorf("parentIn(dev's head): %q, %v; want %s", parent, err, log[1].Sha)
	} else if text, err := h.TextAt(ctx, parent, "dev/b.md"); text != "- [ ] b\n" || err != nil {
		t.Errorf("dev/b.md before dev's head: %q, %v", text, err)
	}
	// Read together, the text before dev's head is kept under its name; before
	// a change with none before it, and in no store, nothing is, and the page
	// asked by itself says why.
	first := string(log[1].Sha.ID)
	for _, c := range []struct {
		key  storage.StoreKey
		sha  string
		read int
	}{{"dev", devHead, 1}, {"dev", first, 0}, {"ops", devHead, 0}} {
		plan := planIn(c.key)
		plan.readTexts(pg, &UndoAsk{Files: []string{"dev/b.md"}, How: map[string]map[string]byte{"dev/b.md": {c.sha: 'M'}}}, history.FileHistory{"dev/b.md": {c.sha}})
		text, err := plan.before(pg, c.sha, "dev/b.md")
		if len(plan.texts) != c.read || (err == nil) != (c.read == 1) || err == nil && text != "- [ ] b\n" {
			t.Errorf("the text before %s of %q: %q %v, %d read together; want %d", c.sha, c.key, text, err, len(plan.texts), c.read)
		}
	}
	// An upload is not among the texts read, nor a page the history has fewer
	// changes of than the undo (file refuses it).
	upload := &UndoAsk{Files: []string{"dev/b.md"}, How: map[string]map[string]byte{"dev/b.md": {devHead: 'M'}}, Uploads: map[string]place.Place{"dev/b.md": {}}}
	lost := &UndoAsk{Files: []string{"dev/b.md"}, How: map[string]map[string]byte{"dev/b.md": {devHead: 'M', first: 'M'}}}
	for name, a := range map[string]*UndoAsk{"an upload": upload, "a page with a change lost": lost} {
		for _, since := range [][]string{nil, {devHead}} {
			if name == "an upload" && since == nil {
				continue
			}
			plan := planIn("dev")
			if plan.readTexts(pg, a, history.FileHistory{"dev/b.md": since}); len(plan.texts) != 0 {
				t.Errorf("%s: %d texts read", name, len(plan.texts))
			}
		}
	}
	if current, err := pg.IsCurrent(ctx, "dev/b", log); !current || err != nil {
		t.Errorf("IsCurrent of dev/b at its newest version: %v, %v", current, err)
	}
	for rel, text := range map[string]string{"dev/new.tmp": "x", "main/new.tmp": "y"} {
		if err := os.WriteFile(filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if got := pg.untrackedOf([]string{"dev/b.md", "dev/new.tmp", "main/a.md", "main/new.tmp", "top.md"}); !slices.Equal(got, []string{"main/new.tmp", "dev/new.tmp"}) {
		t.Errorf("untrackedOf: %q; want each store's new file, and not the one in no store", got)
	}
	if err := os.WriteFile(b, []byte("- [x] b <!--d:2026-12-17T09:00:00-->\nmore\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if ticks, err := pg.DraftOnlyTicks("dev/b.md"); !ticks || err != nil {
		t.Errorf("DraftOnlyTicks: %v, %v; want a tick", ticks, err)
	}
	if current, err := pg.IsCurrent(ctx, "dev/b", log); current || err != nil {
		t.Errorf("IsCurrent of dev/b edited on disk: %v, %v", current, err)
	}
}

// A file in no store (at the top, in a store per space) answers as a page
// that isn't there: no log, no tick, no text before; never an error as
// of a history that couldn't say.
func TestHistoryByRelAnswersNoOnesRelAsNoPage(t *testing.T) {
	pg, _, devHead := historyByRelPages(t)
	top := filepath.Join(pg.Cfg.Data, "top.md")
	if log, err := pg.GitLog(top, 0); len(log) != 0 || err != nil {
		t.Errorf("GitLog: %+v, %v", log, err)
	}
	if ticks, err := pg.DraftOnlyTicks("top.md"); ticks || err != nil {
		t.Errorf("DraftOnlyTicks: %v, %v", ticks, err)
	}
	if text, err := pg.TextBefore(devHead, "top.md"); text != "" || err != nil {
		t.Errorf("TextBefore: %q, %v", text, err)
	}
	if last, err := pg.undoLastOf(nil, "top.md", 3); last != nil || err != nil {
		t.Errorf("undoLastOf: %v, %v", last, err)
	}
}

// An undo asked reads a store's window only for a change the asker sees:
// bob's ask of dev's change, which he doesn't see, reads none (its time
// would tell him dev is there); alice's reads dev's, once for the change
// named twice.
func TestHistoryByRelUndoReadsAWindowOnlyOfAChangeSeen(t *testing.T) {
	pg, _, devHead := historyByRelPages(t)
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main", "bob:main")
	dev := storage.VersionAt{Store: "dev", ID: storage.Version(devHead)}
	var read []storage.StoreKey
	recentOf := func(key storage.StoreKey) history.RecentCommits {
		read = append(read, key)
		return pg.RecentCommits([]storage.StoreKey{key})
	}
	if _, err := pg.undoAskedOf(access.AsUser("bob"), []storage.VersionAt{dev}, recentOf); err == nil || len(read) != 0 {
		t.Errorf("bob's undo of dev's change: %v, windows read %q; want refused, none read", err, read)
	}
	if _, err := pg.undoAskedOf(access.AsUser("alice"), []storage.VersionAt{dev}, recentOf); err != nil || !slices.Equal(read, []storage.StoreKey{"dev"}) {
		t.Errorf("alice's undo of dev's change: %v, windows read %q; want dev's", err, read)
	}
	if _, err := pg.UndoAsked(access.AsUser("alice"), []storage.VersionAt{dev, dev}); err != nil {
		t.Errorf("alice's undo of dev's change named twice: %v", err)
	}
}

// An undo asked of several versions of one store reads that store's
// window once (undoWindowsOnce), not once for each version named.
func TestHistoryByRelUndoReadsAStoresWindowOnce(t *testing.T) {
	pg, _, devHead := historyByRelPages(t)
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main")
	text := "- [ ] b\nmore\nagain\n"
	if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit b again",
		Writes: []storage.Write{{Rel: "dev/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	first := storage.VersionAt{Store: "dev", ID: storage.Version(devHead)}
	second := storage.VersionAt{Store: "dev", ID: storage.Version(historyByRelHead(t, pg, "dev"))}
	var read []storage.StoreKey
	recentOf := undoWindowsOnce(func(key storage.StoreKey) history.RecentCommits {
		read = append(read, key)
		return pg.RecentCommits([]storage.StoreKey{key})
	})
	if _, err := pg.undoAskedOf(access.AsUser("alice"), []storage.VersionAt{first, second, first}, recentOf); err != nil || !slices.Equal(read, []storage.StoreKey{"dev"}) {
		t.Errorf("alice's undo of two of dev's changes: %v, windows read %q; want dev's once", err, read)
	}
}

// A change past its store's window is refused as too old, in words that
// name whose window it is: a space's for a space's store, the wiki's for
// the wiki kept whole (windowOf).
func TestHistoryByRelUndoTooOldNamesItsWindow(t *testing.T) {
	pg, _, devHead := historyByRelPages(t)
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main")
	dev := storage.VersionAt{Store: "dev", ID: storage.Version(devHead)}
	full, subject, ok := pg.CommitOf(dev)
	if !ok {
		t.Fatalf("CommitOf %s: none", dev)
	}
	changes, mark := pg.undoFilesOf("dev", devHead)
	want := MsgUndoTooOld.With(full.Short(), "its space's", history.UndoWindow).String()
	if err := pg.UndoRefusal(access.AsUser("alice"), dev.String(), full, subject, mark, changes, func() bool { return false }); err == nil || err.Error() != want {
		t.Errorf("dev's change past its window: %v; want %q", err, want)
	}
	if err := pg.UndoRefusal(access.AsUser("alice"), dev.String(), full, subject, mark, changes, func() bool { return true }); err != nil {
		t.Errorf("dev's change within its window: %v", err)
	}
	for key, want := range map[storage.StoreKey]string{"": "the wiki's", "dev": "its space's"} {
		if got := windowOf(key); got != want {
			t.Errorf("windowOf(%q) = %q, want %q", key, got, want)
		}
	}
}
